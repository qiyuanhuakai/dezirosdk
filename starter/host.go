package main

import (
	"context"
	"path/filepath"

	"example.org/deziro-starter/internal/app"
	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/zh-Hans"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
)

// Only features selected by the generator are compiled into an application.
// Factories create local state. Desktop effects begin in prepare or ready and
// never run during a snapshot, diagnostics, or command-line operation.
type feature struct {
	id      string
	prepare func() (bool, error)
	ready   func()
	release func()
	panel   func(*ui.Context, controls.Kit, locale)
	hint    func(locale) string
}
type desktop struct {
	ctx      context.Context
	model    app.Model
	ctrl     *app.Controller
	main     *mygo.Window
	live     bool
	features []feature
}

var factories []func(*desktop) feature

func newDesktop(ctx context.Context, m app.Model) *desktop {
	h := &desktop{ctx: ctx, model: m}
	for _, factory := range factories {
		f := factory(h)
		if f.id == m.Config.Preset {
			h.features = append([]feature{f}, h.features...)
		} else {
			h.features = append(h.features, f)
		}
	}
	return h
}
func (h *desktop) show() {
	if w := h.main; w != nil && !w.IsDestroyed() {
		if w.IsMinimized() {
			w.Restore()
		}
		w.Show()
		w.Focus()
	}
}
func (h *desktop) language() locale {
	if h.ctrl == nil {
		return "zh-CN"
	}
	return locale(h.ctrl.Snapshot().Language)
}

// The saved settings predate MyGo's locale tags. Keep their existing
// representation and use the matching catalog for menus and document prompts.
func nativeLanguage(l locale) string {
	if l == "en" {
		return "en"
	}
	return "zh-Hans"
}

func runDesktop(m app.Model, night bool, page string) error {
	cfg := m.Config
	ctx, cancel := context.WithCancel(context.Background())
	h := newDesktop(ctx, m)
	mygo.App.SetName(cfg.Name)
	mygo.App.SetVersion(cfg.Version)
	if m.SettingsPath != "" {
		dir, err := filepath.Abs(filepath.Dir(m.SettingsPath))
		if err != nil {
			cancel()
			return err
		}
		mygo.App.SetPath(mygo.PathUserData, dir)
	}
	n := 0
	closed := false
	stop := func() {
		if closed {
			return
		}
		closed = true
		cancel()
		for i := n - 1; i >= 0; i-- {
			if fn := h.features[i].release; fn != nil {
				fn()
			}
		}
		if h.ctrl != nil {
			h.ctrl.Close()
		}
	}
	defer stop()
	for _, extension := range h.features {
		if extension.prepare != nil {
			ok, err := extension.prepare()
			if err != nil || !ok {
				return err
			}
		}
		n++
	}
	// Document restoration can run before the main window's ready callback.
	h.ctrl = m.Start()
	mygo.App.SetLanguages("zh-Hans", "en")
	mygo.App.SetLocale(nativeLanguage(h.language()))
	mygo.App.WhenReady(func() {
		h.live = true
		content := desktopView(ctx, cfg, h.ctrl, night || mygo.Theme.IsDark(), page, h)
		h.main = mygo.NewWindow(mygo.WindowOptions{Title: cfg.Name, Width: windowWidth, Height: windowHeight,
			MinWidth: minWidth, MinHeight: minHeight, StateKey: cfg.ID + ".main", Content: ui.View(content)})
		h.main.OnClosed(stop)
		for _, extension := range h.features {
			if extension.ready != nil {
				extension.ready()
			}
		}
		_ = h.ctrl.OnLaunch(ctx)
	})
	mygo.App.OnWindowAllClosed(mygo.App.Quit)
	mygo.App.OnQuit(stop)
	err := mygo.App.Run()
	stop()
	if h.ctrl != nil {
		h.ctrl.Drain()
	}
	return err
}
