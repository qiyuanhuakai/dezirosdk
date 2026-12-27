//go:build windows || linux

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"example.org/deziro-starter/internal/app"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// MyGo owns the main goroutine. Run the window probe in its own test binary,
// separate from the headless suite. No shortcut, tray, network, external
// browser, update or persistent user profile is involved.
func TestMain(m *testing.M) {
	if os.Getenv("DZ_TEST_HIDDEN_WINDOW") != "1" {
		os.Exit(m.Run())
	}
	if err := nativeWindowProbe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

type windowCheck struct {
	Platform string `json:"platform"`
	Ready    bool   `json:"ready"`
	Handle   bool   `json:"nativeHandle"`
	Hidden   bool   `json:"hidden"`
	Resized  bool   `json:"resized"`
	Settings bool   `json:"settingsPersisted"`
	Closed   bool   `json:"closed"`
	Quit     bool   `json:"quit"`
}

func nativeWindowProbe() error {
	dir, err := os.MkdirTemp("", "dz-hidden-window-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	timeout := time.AfterFunc(15*time.Second, func() { fmt.Fprintln(os.Stderr, "hidden window timed out"); os.Exit(1) })
	defer timeout.Stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model := app.Model{Config: product, SettingsPath: filepath.Join(dir, "settings.json")}
	host := newDesktop(ctx, model)
	host.ctrl = model.Start()
	defer host.ctrl.Drain()
	defer host.ctrl.Close()
	mygo.App.SetName("Deziro Window Test")
	mygo.App.SetPath(mygo.PathUserData, dir)
	mygo.App.SetPath(mygo.PathLogs, dir)
	probe := windowCheck{Platform: runtime.GOOS}
	mygo.App.OnQuit(func() { probe.Quit = true })
	mygo.App.WhenReady(func() {
		probe.Ready = true
		host.live = true
		content := desktopView(ctx, product, host.ctrl, false, "workspace", host)
		w := mygo.NewWindow(mygo.WindowOptions{Title: "Deziro Window Test", Width: windowWidth, Height: windowHeight,
			Hidden: true, DisableFocus: true, SkipTaskbar: true, Content: ui.View(content)})
		host.main = w
		w.OnClosed(func() { probe.Closed = true; mygo.App.Quit() })
		probe.Handle = w.NativeHandle() != 0 && !w.IsDestroyed()
		probe.Hidden = !w.IsVisible() && !w.IsFocused()
		start := w.Bounds()
		w.SetSize(windowWidth+90, windowHeight+70)
		time.AfterFunc(80*time.Millisecond, func() {
			mygo.RunOnMain(func() {
				size := w.Bounds()
				probe.Resized = size.Width > start.Width && size.Height > start.Height
				probe.Hidden = probe.Hidden && !w.IsVisible() && !w.IsFocused()
				if err := host.ctrl.Dispatch(ctx, app.English); err == nil {
					probe.Settings = host.ctrl.Dispatch(ctx, app.Dark) == nil
				}
				w.Close()
			})
		})
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	host.ctrl.Close()
	restart := model.Start()
	saved := restart.Snapshot()
	restart.Close()
	probe.Settings = probe.Settings && saved.Language == "en" && saved.Theme == "dark" && !saved.CanInstall && !saved.CanCheck
	if !probe.Ready || !probe.Handle || !probe.Hidden || !probe.Resized || !probe.Settings || !probe.Closed || !probe.Quit {
		return fmt.Errorf("hidden-window assertions failed: %+v", probe)
	}
	return json.NewEncoder(os.Stdout).Encode(probe)
}
