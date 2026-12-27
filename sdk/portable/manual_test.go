package portable_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestManualNoticeNeverProvidesDownload(t *testing.T) {
	var calls, notify atomic.Int32
	cfg := portable.ManualConfig{ID: "dezirocanvas", Current: "0.1.0", PublicOnly: true,
		Notify: func() { notify.Add(1) },
		Transport: transport(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(publicRelease))}, nil
		})}
	m, err := portable.NewManual(cfg)
	if err != nil || m.State().Step != portable.Idle || m.Download() || calls.Load() != 0 {
		t.Fatal(err)
	}
	if !m.Check() {
		t.Fatal("check rejected")
	}
	m.Wait()
	if s := m.State(); s.Step != portable.Notice || !s.PublicOnly || m.Download() || calls.Load() != 1 || notify.Load() != 1 {
		t.Fatal(s)
	}
	if path, err := m.DisplayPath(); path != "" || err == nil {
		t.Fatal(path, err)
	}
	if m.Close() != nil || m.Check() || m.State().Step != portable.Closed {
		t.Fatal(m.State())
	}
}

func TestManualCancelAndShutdown(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		entered := make(chan struct{})
		m, err := portable.NewManual(portable.ManualConfig{ID: "dezirocanvas", Current: "0.1.0", PublicOnly: true, Transport: transport(func(r *http.Request) (*http.Response, error) {
			close(entered)
			<-r.Context().Done()
			return nil, r.Context().Err()
		})})
		if err != nil || !m.Check() {
			t.Fatal(err)
		}
		select {
		case <-entered:
		case <-time.After(3 * time.Second):
			t.Fatal("no request")
		}
		if m.Check() || m.Download() || m.State().Step != portable.Checking {
			t.Fatal(m.State())
		}
		if shutdown {
			_ = m.Close()
		} else {
			m.Cancel()
		}
		m.Wait()
		s := m.State()
		if shutdown && s.Step != portable.Closed || !shutdown && (s.Step != portable.Failed || s.Code != v.Cancelled) {
			t.Fatal(s)
		}
		_ = m.Close()
	}
}

func TestManualSignedDoesNotDowngrade(t *testing.T) {
	f := setup(t)
	cfg := portable.ManualConfig{ID: f.config.Policy.ID, Current: "0.1.0", Target: f.target, CacheDir: f.cache, Trust: f.config}
	b := f.next
	objects := map[string][]byte{"timestamp.json": b.Timestamp, "2.snapshot.json": b.Snapshot, "2.targets.json": b.Targets, v.Digest(b.Catalog) + ".catalog.json": b.Catalog}
	origin := "https://deziro.qiyuaner.moe/updates/v2/" + cfg.ID + "/"
	var calls atomic.Int32
	cfg.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if !strings.HasPrefix(r.URL.String(), origin) {
			t.Error("unexpected fallback", r.URL.Host)
			return nil, errors.New("blocked")
		}
		n := strings.TrimPrefix(r.URL.String(), origin)
		calls.Add(1)
		if n == "roots/2.root.json" {
			return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
		}
		data, ok := objects[n]
		if !ok {
			return nil, context.Canceled
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	for _, bad := range []func(*portable.ManualConfig){
		func(c *portable.ManualConfig) { c.PublicOnly = true },
		func(c *portable.ManualConfig) { c.Trust.InitialRoot = nil },
		func(c *portable.ManualConfig) { c.Target = "windows-386-portable" },
		func(c *portable.ManualConfig) { c.CacheDir = c.Trust.StateDir },
		func(c *portable.ManualConfig) { c.ID = "another-app" },
	} {
		cp := cfg
		bad(&cp)
		if _, err := portable.NewManual(cp); v.CodeOf(err) != v.ConfigError {
			t.Fatal(err)
		}
	}
	m, err := portable.NewManual(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	cfg.Trust.InitialRoot[0] ^= 1
	cfg.Trust.Policy.Key[0] ^= 1
	if !m.Check() {
		t.Fatal("check")
	}
	m.Wait()
	if s := m.State(); s.Step != portable.Offered || s.PublicOnly || s.Tag != "v2.0.0" || calls.Load() != 5 {
		t.Fatal(s, calls.Load())
	}
	objects["timestamp.json"] = []byte("{}")
	if !m.Check() {
		t.Fatal("refresh")
	}
	m.Wait()
	if s := m.State(); s.Step != portable.Failed || s.ReleasePage != "" || m.Download() || s.PublicOnly {
		t.Fatal(s)
	}
}
