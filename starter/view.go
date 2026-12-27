package main

import (
	"bytes"
	"context"
	"log"
	"runtime"
	"strings"

	"example.org/deziro-starter/internal/app"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/themes"
	update "github.com/qiyuanhuakai/dezirosdk/sdk"
)

const windowWidth = 680
const windowHeight = 474
const minWidth = 540
const minHeight = 448

var mark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="32" height="32" viewBox="0 0 32 32"><path fill="none" stroke="black" stroke-width="3.7" stroke-linecap="round" stroke-linejoin="round" d="M6 7h10a9 9 0 010 18H6l9-9H6"/></svg>`))
var lockMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 20 20"><path fill="none" stroke="black" stroke-width="1.6" stroke-linecap="round" d="M6 8V6a4 4 0 018 0v2M5 8h10a1 1 0 011 1v7a1 1 0 01-1 1H5a1 1 0 01-1-1V9a1 1 0 011-1M10 12v1"/></svg>`))

func platformName() string {
	osName := map[string]string{"windows": "Windows", "linux": "Linux", "darwin": "macOS"}[runtime.GOOS]
	if osName == "" {
		osName = runtime.GOOS
	}
	return osName + "  ·  " + runtime.GOARCH
}

// External projects have an ASCII application ID. Use its initial until
// the owner replaces it with their own icon.
func projectInitial(cfg app.Config) string {
	if !externalProject(cfg) || cfg.ID == "" {
		return ""
	}
	return strings.ToUpper(cfg.ID[:1])
}
func kits() (controls.Kit, controls.Kit) {
	raw, err := themes.Read("cove")
	if err != nil {
		log.Fatal(err)
	}
	recipe, err := controls.ReadCompiledTheme(bytes.NewReader(raw))
	if err != nil {
		log.Fatal(err)
	}
	light, err := recipe.Kit("light")
	if err != nil {
		log.Fatal(err)
	}
	dark, err := recipe.Kit("dark")
	if err != nil {
		log.Fatal(err)
	}
	return light, dark
}

type appearance struct {
	dark bool
	lang locale
}
type dispatch func(app.Action)

// Resize without rebuilding the text editor or losing its selection.
func spacing(c *ui.Context, regular, small float32) func() float32 {
	return func() float32 {
		size := c.Size().Get()
		if size.Width < 600 || size.Height < 470 {
			return small
		}
		return regular
	}
}

func view(ctx context.Context, m app.Model, night, updates bool) func() {
	page := "workspace"
	if updates {
		page = "updates"
	}
	ctrl := m.Start()
	return window(ctx, m.Config, ctrl, night, page)
}

// Long-lived signals belong to the window. All network and settings actions
// are rechecked by the controller before any side effects take place.
func window(ctx context.Context, cfg app.Config, ctrl *app.Controller, night bool, page string) func() {
	return desktopView(ctx, cfg, ctrl, night, page, nil)
}

func desktopView(ctx context.Context, cfg app.Config, ctrl *app.Controller, night bool, page string, h *desktop) func() {
	if externalProject(cfg) && page == "updates" {
		page = "workspace"
	}
	light, dark := kits()
	system := ui.NewSignal(night)
	if page == "tools" && h != nil && len(h.features) > 0 {
		page = h.features[0].id
	}
	active := ui.NewSignal(page)
	home := workspace()
	request := func(a app.Action) {
		if err := ctrl.Dispatch(ctx, a); err == nil && h != nil && h.live && (a == app.English || a == app.Chinese) {
			mygo.App.SetLocale(nativeLanguage(h.language()))
		}
	}
	return func() {
		c := ui.Current()
		if h != nil && h.live {
			ui.OnCleanup(mygo.Theme.OnUpdated(func() {
				c.Post(func() {
					if ctx.Err() == nil {
						system.Set(mygo.Theme.IsDark())
					}
				})
			}))
		}
		// Launch can change the model before the window is mounted.
		// Initialize with that snapshot, then post changes to the UI loop.
		state := ui.NewSignal(ctrl.Snapshot())
		refresh := func() {
			if ctx.Err() == nil {
				c.Post(func() {
					if ctx.Err() == nil {
						state.Set(ctrl.Snapshot())
					}
				})
			}
		}
		off := ctrl.Subscribe(refresh)
		// Cover the gap between reading the snapshot and subscribing.
		// Writing to state during component construction is unsupported.
		if state.Peek() != ctrl.Snapshot() {
			refresh()
		}
		ui.OnCleanup(func() { off(); ctrl.Close() })
		ui.DynamicOn(func() appearance {
			st := state.Get()
			return appearance{st.Theme == "dark" || st.Theme == "system" && system.Get(), locale(st.Language)}
		}, func(a appearance) {
			k, swap := light, app.Dark
			if a.dark {
				k, swap = dark, app.Light
			}
			l := a.lang

			k.WindowSurface(c).Style(s.Width(s.Fill), s.Height(s.Fill),
				s.PaddingX(spacing(c, 26, 20)), s.PaddingTop(spacing(c, 22, 16)),
				s.PaddingBottom(spacing(c, 18, 14)), s.Gap(spacing(c, 16, 11))).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					ui.ZStack().Style(s.Width(43), s.Height(43), s.Radius(13), s.Background(func() s.Color { return k.Theme(c).Accent })).Children(func() {
						ink := s.TextColor(func() s.Color { return k.Theme(c).AccentText })
						if initial := projectInitial(cfg); initial != "" {
							ui.Text(initial).Style(s.FontSize(23), s.FontWeight(700), ink)
						} else {
							ui.Icon(mark).Style(s.Width(32), s.Height(32), ink)
						}
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
						ui.Text(cfg.Name).Style(s.FontSize(22), s.FontWeight(700), s.MaxLines(1))
						ui.Text("v"+cfg.Version+"    /    "+platformName()).Style(s.FontSize(13), s.TextColor(func() s.Color { return k.Theme(c).TextMuted }))
					})
					language, next := "English", app.English
					if l == "en" {
						language, next = "中文", app.Chinese
					}
					k.Button(c, controls.ButtonOptions{Label: language}).OnClick(func() { request(next) })
					k.Button(c, controls.ButtonOptions{Label: l.text(string(swap))}).OnClick(func() { request(swap) })
				})
				ws := l.text("workspace")
				if h != nil && len(h.features) >= 3 {
					ws = l.pick("工作区", "Home")
				}
				options := []controls.TabOption{
					{ID: "workspace", Label: ws, Content: func() { home(c, k, l) }},
				}
				if h != nil {
					for _, feature := range h.features {
						options = append(options, controls.TabOption{ID: feature.id, Label: l.text(feature.id), Content: func() {
							k.Card(c).Style(s.Width(s.Fill), s.Padding(18), s.Gap(11)).Children(func() { feature.panel(c, k, l) })
						}})
					}
				}
				if !externalProject(cfg) {
					options = append(options, controls.TabOption{ID: "updates", Label: l.text("updates"), Content: func() { updatesView(c, k, l, state, ctrl, request) }})
				}
				options = append(options, controls.TabOption{ID: "about", Label: l.text("about"), Content: func() { aboutView(c, k, l, state, cfg, request) }})
				tabs := k.TabStrip(c, controls.TabsOptions{Label: l.text("navigation"), Value: active, OnChange: func(id string) { active.Set(id) }, Tabs: options}, true)
				ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(10)).Children(func() { controls.TabPanel(tabs) })
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.TextColor(func() s.Color { return k.Theme(c).TextMuted })).Children(func() {
					ui.Icon(lockMark).Style(s.Width(16), s.Height(16))
					ui.Text(func() string {
						st := state.Get()
						if st.Notice != "" {
							return l.text(st.Notice)
						}
						if active.Get() == "workspace" {
							return l.text("private")
						}
						if active.Get() != "about" && active.Get() != "updates" {
							if h != nil {
								for _, f := range h.features {
									if f.id == active.Get() && f.hint != nil {
										return f.hint(l)
									}
								}
							}
							return l.pick("桌面功能", "Desktop tools")
						}
						if st.Phase == "development" {
							return l.text("offline")
						}
						return l.checkMode(st)
					}).Style(s.FontSize(13), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Wrap(true))
					ui.DynamicOn(func() bool {
						st := state.Get()
						return active.Get() != "updates" && (st.CanCancel || st.Phase == "available" || st.CanReveal)
					}, func(show bool) {
						if show {
							k.Button(c, controls.ButtonOptions{Label: l.pick("查看更新", "View update"), Primary: true}).OnClick(func() { active.Set("updates") })
						}
					})
					k.Button(c, controls.ButtonOptions{Label: l.text("site")}).OnClick(func() { _ = mygo.Shell.OpenExternal(projectWebsite(cfg)) })
				})
			})
		})
	}
}

func updatesView(c *ui.Context, k controls.Kit, l locale, state *ui.Signal[app.State], ctrl *app.Controller, request dispatch) {

	padding := func() float32 {
		if state.Get().CanChangeUpdates {
			return 16
		}
		return 21
	}
	gap := func() float32 {
		if state.Get().CanChangeUpdates {
			return 9
		}
		return 16
	}
	k.Card(c).Style(s.Width(s.Fill), s.Padding(padding), s.Gap(gap)).Children(func() {
		// Progress changes the value of the indicator, never the identity or
		// keyboard focus of the cancel button.
		ui.DynamicOn(func() app.State {
			st := state.Get()
			st.Revision = 0
			st.Transfer = update.TransferProgress{}
			return st
		}, func(st app.State) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text(l.text("channel")).Style(s.FontWeight(650), s.FontSize(19), s.Grow(1))
				for _, choice := range []app.Action{app.Stable, app.Preview} {
					selected := (choice == app.Preview) == st.Preview
					k.Button(c, controls.ButtonOptions{Label: l.text(string(choice)), Primary: selected}).AccessSelected(selected).OnClick(func() { request(choice) })
				}
			})
			hint := "stableHint"
			if st.Preview {
				hint = "previewHint"
			}
			ui.Text(l.text(hint)).Style(s.FontSize(14), s.TextColor(func() s.Color { return k.Theme(c).TextMuted }), s.Wrap(true))
			if st.CanChangeUpdates {
				ui.Row().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
					ui.Text(l.text("startup")).Style(s.Grow(1), s.FontSize(14), s.FontWeight(600))
					for _, mode := range []app.Action{app.ManualOnly, app.CheckAtStart, app.StageAtStart} {
						if mode == app.StageAtStart && !st.CanAutoStage {
							continue
						}
						selected := st.Updates.StartupMode() == mode
						k.Button(c, controls.ButtonOptions{Label: l.text(string(mode)), Primary: selected}).AccessSelected(selected).OnClick(func() { request(mode) })
					}
				})
			}
			ui.Divider().Style(s.Background(func() s.Color { return k.Theme(c).Border }))
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				if st.Phase == "development" {
					ui.Text(l.text("development")).Style(s.FontSize(16), s.FontWeight(650))
				}
				if st.Phase == "downloading" {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
						ui.Text(func() string { return l.status(state.Get()) }).Role(ui.RoleStatus).Style(s.FontSize(14), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Wrap(true))
						ui.Text(func() string { return progressText(state.Get().Transfer) }).Style(s.FontSize(13), s.TextColor(func() s.Color { return k.Theme(c).TextMuted }))
					})
					ui.ProgressBar(func() float64 {
						p := state.Get().Transfer
						if p.Total <= 0 {
							return 0
						}
						return float64(p.Written) / float64(p.Total)
					}).Label(l.pick("文件下载进度", "Download progress")).Style(s.Width(s.Fill), s.Background(func() s.Color { return k.Theme(c).Border }), s.TextColor(func() s.Color { return k.Theme(c).Accent }))
				} else {
					ui.Text(l.status(st)).Role(ui.RoleStatus).Style(s.FontSize(14), s.Wrap(true))
				}
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				if st.CanCancel {
					k.Button(c, controls.ButtonOptions{Label: l.text("cancel")}).OnClick(func() { request(app.Cancel) })
					return
				}
				check := "check"
				if st.CanDownload || st.CanReveal {
					check = "recheck"
				}
				k.Button(c, controls.ButtonOptions{Label: l.text(check), Primary: st.CanCheck && !st.CanDownload && !st.CanReveal, Disabled: !st.CanCheck}).OnClick(func() { request(app.Check) })
				if st.CanDownload {
					k.Button(c, controls.ButtonOptions{Label: l.text("download"), Primary: true}).OnClick(func() { request(app.Download) })
				}
				if st.Phase == "available" {
					k.Button(c, controls.ButtonOptions{Label: l.text("notes")}).OnClick(func() {
						if url := ctrl.ReleaseURL(); url != "" {
							_ = mygo.Shell.OpenExternal(url)
						}
					})
				}
				if st.CanReveal {
					k.Button(c, controls.ButtonOptions{Label: l.text("reveal"), Primary: true}).OnClick(func() {
						if path, err := ctrl.DisplayPath(); err == nil {
							mygo.Shell.ShowItemInFolder(path)
						}
					})
				}
			})
			if st.CanChangeUpdates && (st.CanDefer || st.Deferred.Version != "") {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					if st.CanDefer && st.Candidate != st.Deferred.Version {
						for _, a := range []app.Action{app.RemindLater, app.SkipVersion} {
							k.Button(c, controls.ButtonOptions{Label: l.text(string(a))}).OnClick(func() { request(a) })
						}
					} else if st.Deferred.Version != "" {
						k.Button(c, controls.ButtonOptions{Label: l.text("restoreVersion")}).OnClick(func() { request(app.RestoreVersion) })
					}
				})
			}
		})
	})
}

func aboutView(c *ui.Context, k controls.Kit, l locale, state *ui.Signal[app.State], cfg app.Config, request dispatch) {

	k.Card(c).Style(s.Width(s.Fill), s.Padding(21), s.Gap(14)).Children(func() {
		row := func(key, value string) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Text(l.text(key)).Style(s.FontSize(14), s.TextColor(func() s.Color { return k.Theme(c).TextMuted }))
				ui.Spacer()
				ui.Text(value).Style(s.FontSize(15), s.FontWeight(550))
			})
		}
		row("version", "v"+cfg.Version)
		row("platform", platformName())
		row("package", l.text(cfg.Kind))
		row("preset", strings.ToUpper(cfg.Preset))
		ui.Divider().Style(s.Background(func() s.Color { return k.Theme(c).Border }))
		ui.Row().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(l.text("appearance")).Style(s.Grow(1), s.FontSize(14), s.TextColor(func() s.Color { return k.Theme(c).TextMuted }))
			ui.DynamicOn(func() string { return state.Get().Theme }, func(theme string) {
				for _, mode := range []app.Action{app.System, app.Light, app.Dark} {
					k.Button(c, controls.ButtonOptions{Label: l.text(string(mode)), Primary: string(mode) == theme}).OnClick(func() { request(mode) })
				}
			})
		})
	})
}
