package app

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fixture(t *testing.T, kind string, intercept func(*http.Request)) Model {
	t.Helper()
	pub, key, _ := ed25519.GenerateKey(nil)
	target := runtime.GOOS + "-" + runtime.GOARCH + "-" + kind
	body := "test"
	r := update.Release{Schema: 1, ID: "deziroexample", Version: "v0.2.0-beta.2", Expires: time.Now().Add(time.Hour),
		Targets: map[string]update.Asset{target: {Name: "app.zip", Size: 4, SHA256: verify.Digest([]byte(body))}}}
	e, err := update.Sign(r, key)
	if err != nil {
		t.Fatal(err)
	}
	catalog, _ := json.Marshal(update.Catalog{e})
	return Model{Cache: t.TempDir(), SettingsPath: filepath.Join(t.TempDir(), "settings.json"),
		Config: Config{ID: r.ID, Name: "Example", Kind: kind, Version: "0.1.0", PublicKey: base64.StdEncoding.EncodeToString(pub)},
		Client: update.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
			if intercept != nil {
				intercept(req)
			}
			text := string(catalog)
			if req.URL.Host == "github.com" {
				text = body
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(text))}, nil
		})}}
}
func dispatch(t *testing.T, c *Controller, a Action) {
	t.Helper()
	if err := c.Dispatch(context.Background(), a); err != nil {
		t.Fatal(a, err)
	}
}
func waitIdle(t *testing.T, c *Controller) State {
	t.Helper()
	ch := make(chan struct{}, 1)
	off := c.Subscribe(func() {
		select {
		case ch <- struct{}{}:
		default:
		}
	})
	defer off()
	limit := time.After(5 * time.Second)
	for {
		if s := c.Snapshot(); !s.CanCancel {
			return s
		}
		select {
		case <-ch:
		case <-limit:
			t.Fatal("timed out")
		}
	}
}
func TestRejectWrongProductOrPlatform(t *testing.T) {
	for _, id := range []string{"dezirclip", "example"} {
		m := fixture(t, "portable", func(*http.Request) { t.Error("unexpected request") })
		m.Config.ID = id
		if id == "example" {
			m.Config.Targets = []string{"windows-amd64-portable"}
			if runtime.GOOS == "windows" && runtime.GOARCH == "amd64" {
				m.Config.Targets = []string{"linux-arm64-portable"}
			}
		}
		c := m.Start()
		if c.Snapshot().CanCheck || c.Dispatch(t.Context(), Check) == nil {
			t.Error(id, c.Snapshot())
		}
		c.Close()
		c.Drain()
	}
}

func TestWorkflow(t *testing.T) {
	m := fixture(t, "portable", nil)
	c := m.Start()
	defer c.Close()
	dispatch(t, c, Check)
	if s := waitIdle(t, c); s.Code != verify.WaitForStable || s.CanDownload || s.CanInstall {
		t.Fatal(s)
	}
	dispatch(t, c, Preview)
	dispatch(t, c, Check)
	if s := waitIdle(t, c); s.Candidate != "v0.2.0-beta.2" || !s.CanDownload || c.ReleaseURL() == "" {
		t.Fatal(s)
	}
	dispatch(t, c, Download)
	if s := waitIdle(t, c); s.CanDownload || s.CanInstall || !s.CanReveal {
		t.Fatal(s)
	}
	path, err := c.DisplayPath()
	if b, e := os.ReadFile(path); err != nil || e != nil || string(b) != "test" {
		t.Fatal(path, err, e)
	}
	dispatch(t, c, Stable)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("stale cached file")
	}
	if s := c.Snapshot(); s.CanReveal || s.CanDownload || s.Candidate != "" || s.Preview {
		t.Fatal(s)
	}
	c.Close()
	c.Close()
	if err := c.Dispatch(context.Background(), Check); !errors.Is(err, ErrAction) {
		t.Fatal(err)
	}
}
func TestCancellationAndLateCompletion(t *testing.T) {
	for _, action := range []Action{Cancel, Stable, "close"} {
		t.Run(string(action), func(t *testing.T) {
			start, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			m := fixture(t, "portable", func(r *http.Request) { close(start); <-release; close(done) })
			c := m.Start()
			defer c.Close()
			var updates atomic.Int32
			unsubscribe := c.Subscribe(func() { _ = c.Snapshot(); updates.Add(1) })
			dispatch(t, c, Preview)
			dispatch(t, c, Check)
			select {
			case <-start:
			case <-time.After(5 * time.Second):
				close(release)
				t.Fatal("request did not start")
			}
			if err := c.Dispatch(context.Background(), Check); !errors.Is(err, ErrAction) {
				t.Fatal(err)
			}
			if action == "close" {
				c.Close()
			} else {
				dispatch(t, c, action)
			}
			before := c.Snapshot()
			unsubscribe()
			count := updates.Load()
			close(release)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("transport did not return")
			}
			c.workers.Wait()
			if before.CanCancel || before.CanDownload || before != c.Snapshot() || count != updates.Load() {
				t.Fatal(before, c.Snapshot())
			}
		})
	}
}
func TestProgressIgnoresReplacedSession(t *testing.T) {
	c := fixture(t, "portable", nil).Start()
	defer c.Close()
	c.mu.Lock()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	c.cancel = stop
	c.state.Phase = "downloading"
	c.generation++
	gen := c.generation
	c.mu.Unlock()
	send := func(n, total int64) { c.progress(ctx, gen, update.TransferProgress{Written: n, Total: total}) }
	send(30, 100)
	before := c.Snapshot()
	if before.Transfer.Written != 30 {
		t.Fatal(before)
	}
	send(-1, 100)
	send(101, 100)
	send(30, 100)
	send(99, 101)
	send(12, 100)
	if c.Snapshot() != before {
		t.Fatal(c.Snapshot())
	}
	dispatch(t, c, Preview)
	current := c.Snapshot()
	c.progress(t.Context(), gen, update.TransferProgress{Written: 100, Total: 100})
	if c.Snapshot() != current || current.Transfer.Total != 0 || current.CanReveal || current.CanCancel {
		t.Fatal(c.Snapshot())
	}
}

func TestSharedCache(t *testing.T) {
	a := fixture(t, "portable", nil)
	b := fixture(t, "portable", nil)
	b.Cache = a.Cache
	first, second := a.Start(), b.Start()
	defer first.Drain()
	defer second.Drain()
	attempt := func(c *Controller) State {
		dispatch(t, c, Preview)
		dispatch(t, c, Check)
		if !waitIdle(t, c).CanDownload {
			t.Fatal(c.Snapshot())
		}
		dispatch(t, c, Download)
		return waitIdle(t, c)
	}
	if s := attempt(first); !s.CanReveal {
		t.Fatal(s)
	}
	if s := attempt(second); s.Code != verify.CacheBusy || s.CanCancel || s.CanReveal {
		t.Fatal(s)
	}
	if _, err := first.DisplayPath(); err != nil {
		t.Fatal(err)
	}
	dispatch(t, first, Stable)
	if s := attempt(second); !s.CanReveal {
		t.Fatal(s)
	}
}

func TestDisabledAndManaged(t *testing.T) {
	c := Model{}.Start()
	if c.Snapshot().CanCheck || c.Dispatch(context.Background(), Check) == nil || c.Dispatch(context.Background(), Download) == nil {
		t.Fatal("unconfigured network enabled")
	}
	m := fixture(t, "managed", nil)
	c = m.Start()
	defer c.Close()
	dispatch(t, c, Preview)
	dispatch(t, c, Check)
	if s := waitIdle(t, c); s.CanDownload || s.CanInstall || s.Candidate == "" {
		t.Fatal(s)
	}
	if c.Dispatch(context.Background(), Download) == nil {
		t.Fatal("managed install allowed")
	}
}
func TestSettingsLifecycle(t *testing.T) {
	m := Model{SettingsPath: filepath.Join(t.TempDir(), "sub", "settings.json")}
	c := m.Start()
	dispatch(t, c, Dark)
	dispatch(t, c, English)
	dispatch(t, c, Preview)
	c.Close()
	if s := m.Start().Snapshot(); s.Theme != "dark" || s.Language != "en" || !s.Preview {
		t.Fatal(s)
	}
	put := func(b string) {
		if err := os.WriteFile(m.SettingsPath, []byte(b), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(`{"schema":1,"dark":true,"preview":true}`)
	c = m.Start()
	if s := c.Snapshot(); s.Theme != "dark" || !s.Preview || s.Language != "zh-CN" {
		t.Fatal(s)
	}
	dispatch(t, c, Light)
	if b, _ := os.ReadFile(m.SettingsPath); !strings.Contains(string(b), `"schema": 3`) {
		t.Fatal(string(b))
	}
	put("bad")
	c = m.Start()
	if s := c.Snapshot(); s.Notice != "recovered" || s.Settings != Defaults() {
		t.Fatal(s)
	}
	if names, _ := filepath.Glob(m.SettingsPath + ".broken-*"); len(names) != 1 {
		t.Fatal(names)
	}
	dispatch(t, c, Preview)
	future := `{"schema":999,"unrecognized":true}`
	put(future)
	c = m.Start()
	dispatch(t, c, Dark)
	if b, err := os.ReadFile(m.SettingsPath); err != nil || string(b) != future || c.Snapshot().Notice != "newer" {
		t.Fatal(err, string(b))
	}
}
