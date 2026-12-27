package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func launched(t *testing.T, m Model, when time.Time) *Controller {
	t.Helper()
	c := m.Start()
	t.Cleanup(c.Drain)
	c.now = func() time.Time { return when }
	if err := c.OnLaunch(t.Context()); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStartupModeAndManualConsent(t *testing.T) {
	var catalog, packages atomic.Int32
	m := fixture(t, "portable", func(r *http.Request) {
		if r.URL.Host == "github.com" {
			packages.Add(1)
		} else {
			catalog.Add(1)
		}
	})
	now := time.Now()
	first := launched(t, m, now)
	if s := first.Snapshot(); !s.CanAutoStage || s.CanDefer || s.Updates.StartupMode() != ManualOnly {
		t.Fatal(s)
	}
	dispatch(t, first, Preview)
	dispatch(t, first, CheckAtStart)
	if err := first.OnLaunch(t.Context()); err != nil {
		t.Fatal(err)
	}
	first.Drain()
	if catalog.Load() != 0 || packages.Load() != 0 {
		t.Fatal("enabling a preference caused traffic")
	}
	next := m.Start()
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := next.OnLaunch(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if s := next.Snapshot(); s.Updates.StartupMode() != CheckAtStart || !s.Preview || s.CanCancel || catalog.Load() > 0 {
		t.Fatal(s)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := next.OnLaunch(t.Context()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if s := waitIdle(t, next); !s.CanDownload || !s.CanDefer || catalog.Load() != 1 || packages.Load() != 0 {
		t.Fatal(s)
	}
	dispatch(t, next, StageAtStart)
	dispatch(t, next, Check)
	if s := waitIdle(t, next); !s.CanDownload || catalog.Load() != 2 || packages.Load() != 0 {
		t.Fatal("manual check downloaded a package", s)
	}
	next.Drain()
	staged := launched(t, m, now)
	if s := waitIdle(t, staged); s.Phase != "staged" || !s.CanReveal || s.CanInstall || catalog.Load() != 3 || packages.Load() != 1 {
		t.Fatal(s)
	}
	file, err := staged.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	dispatch(t, staged, ManualOnly)
	staged.Drain()
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("staged package left after shutdown", err)
	}
	last := launched(t, m, now)
	if s := waitIdle(t, last); s.Updates.StartupMode() != ManualOnly || catalog.Load() != 3 || packages.Load() != 1 {
		t.Fatal(s)
	}
}

func TestVersionDeferral(t *testing.T) {
	for _, action := range []Action{SkipVersion, RemindLater} {
		t.Run(string(action), func(t *testing.T) {
			var downloads atomic.Int32
			m := fixture(t, "portable", func(r *http.Request) {
				if r.URL.Host == "github.com" {
					downloads.Add(1)
				}
			})
			now := time.Unix(1800000000, 0)
			c := launched(t, m, now)
			if err := c.Dispatch(t.Context(), action); !errors.Is(err, ErrAction) {
				t.Fatal(err)
			}
			dispatch(t, c, Preview)
			dispatch(t, c, StageAtStart)
			dispatch(t, c, Check)
			offer := waitIdle(t, c).Candidate
			dispatch(t, c, action)
			s := c.Snapshot()
			if offer == "" || s.Deferred.Version != offer || s.CanDownload || s.Candidate != "" || s.Phase != "deferred" || c.ReleaseURL() != "" {
				t.Fatal(s)
			}
			if (action == SkipVersion) != (s.Deferred.Until == 0) {
				t.Fatal(s)
			}
			dispatch(t, c, Stable)
			if c.Snapshot().Deferred.Version != "" {
				t.Fatal("preview decision escaped its channel")
			}
			dispatch(t, c, Preview)
			c.Drain()
			early := launched(t, m, now.Add(24*time.Hour-time.Second))
			if s := waitIdle(t, early); s.Phase != "deferred" || s.CanDownload || s.Candidate != "" || downloads.Load() != 0 {
				t.Fatal(s)
			}
			dispatch(t, early, Check)
			if s := waitIdle(t, early); s.Candidate != offer || !s.CanDownload || downloads.Load() != 0 {
				t.Fatal(s)
			}
			early.Drain()
			later := launched(t, m, now.Add(24*time.Hour))
			s = waitIdle(t, later)
			if action == SkipVersion {
				if s.Phase != "deferred" || downloads.Load() != 0 {
					t.Fatal(s)
				}
				dispatch(t, later, RestoreVersion)
				if s := later.Snapshot(); s.Deferred.Version != "" || s.Phase != "ready" {
					t.Fatal(s)
				}
				later.Drain()
				later = launched(t, m, now)
				s = waitIdle(t, later)
			}
			if !s.CanReveal || s.CanInstall || downloads.Load() != 1 || s.Deferred.Version != "" {
				t.Fatal(s)
			}
			later.Drain()
			prefs := Defaults()
			prefs.Preview = true
			prefs.Updates = UpdateSettings{Product: m.Config.ID, Mode: StageAtStart, Preview: Deferral{Version: "v0.1.1"}}
			if err := saveSettings(m.SettingsPath, prefs, nil); err != nil {
				t.Fatal(err)
			}
			newer := launched(t, m, now)
			if s := waitIdle(t, newer); !s.CanReveal || s.Candidate != offer || downloads.Load() != 2 {
				t.Fatal("different version suppressed", s)
			}
		})
	}
}

func TestStartupIsolation(t *testing.T) {
	for _, kind := range []string{"managed", "mygo", "setup", "portable"} {
		t.Run(kind, func(t *testing.T) {
			m := fixture(t, "portable", func(*http.Request) { t.Error("unexpected network request") })
			m.Config.Kind = kind
			stored := Defaults()
			stored.Updates = UpdateSettings{Product: m.Config.ID, Mode: StageAtStart}
			if err := saveSettings(m.SettingsPath, stored, nil); err != nil {
				t.Fatal(err)
			}
			if kind == "portable" {
				m.Config.PublicKey = ""
			}
			c := launched(t, m, time.Now())
			if s := c.Snapshot(); s.CanAutoStage || s.CanCancel || s.CanInstall {
				t.Fatal(s)
			}
			if err := c.Dispatch(t.Context(), StageAtStart); !errors.Is(err, ErrAction) {
				t.Fatal(err)
			}
			c.Drain()
		})
	}
	m := fixture(t, "portable", func(*http.Request) { t.Error("foreign or invalid settings enabled network") })
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(m.SettingsPath, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	legacy := `{"schema":2,"theme":"dark","language":"en","preview":true}`
	write(legacy)
	c := launched(t, m, time.Now())
	if s := c.Snapshot(); s.Notice != "" || s.Schema != 3 || s.Language != "en" || !s.Preview || s.Theme != "dark" || s.Updates.Mode != "" {
		t.Fatal(s)
	}
	dispatch(t, c, CheckAtStart)
	c.Drain()
	foreign := m
	foreign.Config.ID = "deziroother"
	other := launched(t, foreign, time.Now())
	if s := other.Snapshot(); s.Notice != "foreign" || s.CanChangeUpdates || s.Updates.Mode != "" || s.Preview {
		t.Fatal(s)
	}
	dispatch(t, other, Dark)
	other.Drain()
	if got, err := readSettings(m.SettingsPath); err != nil || got.Updates.Product != m.Config.ID || got.Updates.Mode != CheckAtStart {
		t.Fatal(got, err)
	}
	for _, invalid := range []string{
		`{"product":"deziroexample","mode":"always"}`, `{"mode":"stageAtStart"}`,
		`{"product":"deziroexample","mode":"","mode":"stageAtStart"}`,
		`{"product":"deziroexample","mode":"","m\u006fde":"stageAtStart"}`,
		`{"product":"deziroexample","MODE":"stageAtStart"}`,
		`{"product":"deziroexample","mode":"stageAtStart","stable":null}`,
		`{"product":"deziroexample","mode":"checkAtStart","preview":{"version":"v0.2.0","until":123,"until":1}}`,
		`{"product":"deziroexample","mode":"checkAtStart","stable":{"version":"../bad"}}`,
		`{"product":"deziroexample","mode":"checkAtStart","preview":{"version":"v1.0.0","until":-1}}`,
	} {
		write(strings.TrimSuffix(strings.Replace(legacy, ":2", ":3", 1), "}") + `,"updates":` + invalid + "}")
		c = launched(t, m, time.Now())
		if s := c.Snapshot(); s.Notice != "recovered" || s.Updates.Mode != "" {
			t.Fatal(s)
		}
		c.Drain()
	}
	for _, doc := range []string{
		`{"schema":3,"theme":"dark","language":"en","updates":{"product":"deziroexample","mode":"stageAtStart"}}`,
		`{"schema":3,"theme":"dark","language":"en","preview":false,"updates":{},"updates":{"product":"deziroexample","mode":"checkAtStart"}}`,
	} {
		write(doc)
		c = launched(t, m, time.Now())
		if s := c.Snapshot(); s.Notice != "recovered" || s.Updates.Mode != "" {
			t.Fatal(s)
		}
		c.Drain()
	}
	write(legacy)
	c = m.Start()
	write(`{"schema":999}`)
	if err := c.Dispatch(t.Context(), StageAtStart); verify.CodeOf(err) != verify.StorageError {
		t.Fatal(err)
	}
	if s := c.Snapshot(); s.Notice != "saveFailed" || s.Updates.Mode != "" {
		t.Fatal(s)
	}
	c.Drain()
	if b, err := os.ReadFile(m.SettingsPath); err != nil || string(b) != `{"schema":999}` {
		t.Fatal(err, string(b))
	}
}

func TestStartupRevocation(t *testing.T) {
	var requests atomic.Int32
	var revoke *Controller
	m := fixture(t, "portable", func(r *http.Request) {
		requests.Add(1)
		if r.URL.Host == "github.com" {
			t.Error("revoked preference downloaded a package")
			return
		}
		if err := revoke.Dispatch(t.Context(), ManualOnly); err != nil {
			t.Error(err)
		}
	})
	setup := m.Start()
	dispatch(t, setup, Preview)
	dispatch(t, setup, StageAtStart)
	setup.Drain()
	older, stale := m.Start(), m.Start()
	defer older.Drain()
	defer stale.Drain()
	revoke = m.Start()
	defer revoke.Drain()
	dispatch(t, revoke, ManualOnly)
	dispatch(t, older, Dark)
	if s := older.Snapshot(); s.Notice != "changed" || s.CanChangeUpdates {
		t.Fatal(s)
	}
	if got, err := readSettings(m.SettingsPath); err != nil || got.Updates.Mode != "" || got.Theme == "dark" {
		t.Fatal(got, err)
	}
	if err := stale.OnLaunch(t.Context()); err != nil || requests.Load() != 0 || stale.Snapshot().Notice != "changed" {
		t.Fatal(stale.Snapshot(), err)
	}
	dispatch(t, revoke, StageAtStart)
	active := launched(t, m, time.Now())
	if s := waitIdle(t, active); s.Notice != "changed" || !s.CanDownload || s.CanReveal || requests.Load() != 1 {
		t.Fatal(s)
	}
}

func TestDeferAfterStartupDownload(t *testing.T) {
	var downloads atomic.Int32
	m := fixture(t, "portable", func(r *http.Request) {
		if r.URL.Host == "github.com" {
			downloads.Add(1)
		}
	})
	setup := m.Start()
	dispatch(t, setup, Preview)
	dispatch(t, setup, StageAtStart)
	setup.Drain()
	c := launched(t, m, time.Now())
	if s := waitIdle(t, c); !s.CanReveal || !s.CanDefer {
		t.Fatal(s)
	}
	path, err := c.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	dispatch(t, c, SkipVersion)
	c.Drain()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if s := waitIdle(t, launched(t, m, time.Now())); s.Phase != "deferred" || downloads.Load() != 1 {
		t.Fatal(s)
	}
}

func TestCancelAutomaticDownload(t *testing.T) {
	started := make(chan struct{})
	m := fixture(t, "portable", func(req *http.Request) {
		if req.URL.Host == "github.com" {
			close(started)
			<-req.Context().Done()
		}
	})
	first := m.Start()
	dispatch(t, first, Preview)
	dispatch(t, first, StageAtStart)
	first.Drain()
	c := launched(t, m, time.Now())
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no download")
	}
	if s := c.Snapshot(); !s.CanCancel || s.CanChangeUpdates || s.CanDefer || s.Phase != "downloading" {
		t.Fatal(s)
	}
	if err := c.Dispatch(t.Context(), SkipVersion); !errors.Is(err, ErrAction) {
		t.Fatal(err)
	}
	dispatch(t, c, Stable)
	c.workers.Wait()
	if s := c.Snapshot(); s.CanReveal || s.CanCancel || s.Candidate != "" || s.Preview || s.Phase != "ready" {
		t.Fatal(s)
	}
}
