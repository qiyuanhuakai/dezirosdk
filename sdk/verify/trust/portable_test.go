package trust_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type roundtrip func(*http.Request) (*http.Response, error)

func (r roundtrip) RoundTrip(q *http.Request) (*http.Response, error) { return r(q) }

func TestS03PortableSession(t *testing.T) {
	ctx := context.Background()
	config, first, next := trust.PortableFixture(t)
	current, err := config.Refresh(ctx, first, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	discover := func() *portable.Session {
		t.Helper()
		session, d, err := portable.Discover(ctx, current, "0.1.0", "windows-amd64-portable", false)
		if session == nil || err != nil || d.Code != verify.OK {
			t.Fatal(d, err)
		}
		return session
	}
	cache := t.TempDir()
	checkEmpty := func() {
		t.Helper()
		files, err := os.ReadDir(cache)
		if err != nil || len(files) != 0 {
			t.Fatal("leaked temporary objects", files, err)
		}
	}
	downloads := 0
	callback := func() {}
	client := update.Client{Transport: roundtrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://github.com/qiyuanhuakai/dezirocanvas/releases/download/v1.0.0/demo.zip" {
			t.Fatal(req.URL)
		}
		downloads++
		callback()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("hello")), Header: http.Header{}}, nil
	})}
	s := discover()
	if err := s.Stage(ctx, client, cache); err != nil {
		t.Fatal(err)
	}
	if err := s.Stage(ctx, client, cache); verify.CodeOf(err) != verify.SessionStale || downloads != 1 {
		t.Fatal(err)
	}
	path, err := s.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "hello" {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	checkEmpty()
	s = discover()
	callback = func() { _ = s.Close() }
	if err := s.Stage(ctx, client, cache); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	checkEmpty()
	s = discover()
	callback = func() {
		if _, err := config.Refresh(ctx, next, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Stage(ctx, client, cache); verify.CodeOf(err) != verify.SessionStale {
		t.Fatal(err)
	}
	checkEmpty()
}
