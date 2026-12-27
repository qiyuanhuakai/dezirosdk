package portable_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/demo"
	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fixture struct {
	snapshot *trust.Verified
	config   trust.Config
	next     trust.Bundle
	data     []byte
	target   string
	cache    string
}

func setup(t *testing.T) fixture {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "read only demo")
	report, err := demo.Run(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	c, err := trust.Load(filepath.Join(dir, "root.json"), filepath.Join(dir, "policy.json"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	read := func(name string) trust.Bundle {
		b, err := trust.ReadBundle(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	first, err := c.Refresh(t.Context(), read("first"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	d, err := first.Discover(t.Context(), "0.1.0", report.Target, false, time.Now())
	if err != nil || d.Code != v.OK || d.Subject.Asset == nil {
		t.Fatal(d, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "samples", d.Subject.Asset.Name))
	if err != nil || v.Digest(b) != d.Subject.Asset.SHA256 {
		t.Fatal(err)
	}
	return fixture{first, c, read("second"), b, report.Target, t.TempDir()}
}
func (f fixture) discover(t *testing.T) *portable.Session {
	t.Helper()
	s, d, err := portable.Discover(t.Context(), f.snapshot, "0.1.0", f.target, false)
	if err != nil || s == nil || d.Code != v.OK {
		t.Fatal(d, err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}
func (f fixture) advance(t *testing.T) {
	t.Helper()
	if _, err := f.config.Refresh(t.Context(), f.next, time.Now()); err != nil {
		t.Fatal(err)
	}
}
func (f fixture) empty(t *testing.T) {
	t.Helper()
	if entries, err := os.ReadDir(f.cache); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
func (f fixture) response() (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, ContentLength: int64(len(f.data)), Body: io.NopCloser(bytes.NewReader(f.data))}, nil
}

func TestCloseFromProgress(t *testing.T) {
	f := setup(t)
	s := f.discover(t)
	client := update.Client{Transport: transport(func(*http.Request) (*http.Response, error) { return f.response() })}
	var seen []update.TransferProgress
	err := s.StageWithOptions(t.Context(), client, f.cache, update.StageOptions{Progress: func(p update.TransferProgress) {
		seen = append(seen, p)
		if p.Written != 0 {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		}
	}})
	if !errors.Is(err, context.Canceled) || len(seen) < 2 || seen[len(seen)-1].Written != int64(len(f.data)) {
		t.Fatal(seen, err)
	}
	if err = s.Stage(t.Context(), client, f.cache); v.CodeOf(err) != v.SessionStale {
		t.Fatal(err)
	}
	f.empty(t)
}

func TestSingleAttemptAndRefresh(t *testing.T) {
	f := setup(t)
	if s, d, err := portable.Discover(t.Context(), f.snapshot, "v1.0.0", f.target, false); err != nil || s != nil || d.Code != v.Current {
		t.Fatal(s, d, err)
	}
	s := f.discover(t)
	old := f.discover(t)
	if _, err := s.DisplayPath(); v.CodeOf(err) != v.SessionStale {
		t.Fatal(err)
	}
	var hits atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	client := update.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if hits.Add(1) != 1 {
			return nil, errors.New("duplicate transfer")
		}
		close(entered)
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-release:
			return f.response()
		}
	})}
	done := make(chan error, 1)
	go func() { done <- s.Stage(t.Context(), client, f.cache) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("premature result %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("did not start")
	}
	if err := s.Stage(t.Context(), client, f.cache); v.CodeOf(err) != v.SessionStale {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	path, err := s.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(f.data, b) {
		t.Fatal(err)
	}
	f.advance(t)
	if path, err := s.DisplayPath(); path != "" || v.CodeOf(err) != v.SessionStale {
		t.Fatal(path, err)
	}
	if err := old.Stage(t.Context(), client, f.cache); v.CodeOf(err) != v.SessionStale || hits.Load() != 1 {
		t.Fatal(err, hits.Load())
	}
	if novel, d, err := portable.Discover(t.Context(), f.snapshot, "0.1.0", f.target, false); novel != nil || d.Code != v.SessionStale || v.CodeOf(err) != v.SessionStale {
		t.Fatal(d, err)
	}
	f.empty(t)
}

func TestCloseCancelsConcurrentStage(t *testing.T) {
	f := setup(t)
	s := f.discover(t)
	entered := make(chan struct{})
	client := update.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		close(entered)
		<-req.Context().Done()
		return nil, req.Context().Err()
	})}
	done := make(chan error, 1)
	go func() { done <- s.Stage(t.Context(), client, f.cache) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("premature result %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("did not start")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("close did not cancel the HTTP request")
	}
	if err := s.Stage(t.Context(), client, f.cache); v.CodeOf(err) != v.SessionStale {
		t.Fatal(err)
	}
	f.empty(t)
}

func TestStaleDuringTransfer(t *testing.T) {
	f := setup(t)
	s := f.discover(t)
	client := update.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		f.advance(t)
		return f.response()
	})}
	if err := s.Stage(t.Context(), client, f.cache); v.CodeOf(err) != v.SessionStale {
		t.Fatal(err)
	}
	f.empty(t)
}
