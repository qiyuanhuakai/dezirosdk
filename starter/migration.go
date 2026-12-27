// The migration guide is a kit-only example. It reads no installation state
// and is excluded from every generated application.
package main

import (
	"context"
	"flag"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/deziro-ui/packages/ui-native/controls"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

const clipNotes = "https://github.com/qiyuanhuakai/dezirclip/releases/tag/" + clip.FinalTauri

func init() {
	messages["clip"] = [2]string{"DezirClip", "DezirClip"}
	flag.BoolFunc("clip", "open the DezirClip migration guide", func(value string) error {
		yes, err := strconv.ParseBool(value)
		if yes {
			initialPage = "clip"
		}
		return err
	})
	factories = append(factories, func(h *desktop) feature {
		return migrationFeature(h, func(link string) { _ = mygo.Shell.OpenExternal(link) })
	})
}

type clipChoice struct{ edition, system, arch string }

type guidance struct {
	title, detail, reference string
	code                     v.Code
}

func (q clipChoice) target() string {
	kind := map[string]string{"windows": "setup", "linux": "appimage", "darwin": "dmg"}[q.system]
	return q.system + "-" + q.arch + "-" + kind
}

// All decisions and package names use the same read-only Go adapter as dz clip.
// An example successor tests the cutover, but is never offered for download.
func (q clipChoice) guide(ctx context.Context, l locale) guidance {
	unavailable := guidance{title: l.pick("请核对桌面类型和系统", "Check the edition and system"), detail: l.pick("此组合没有对应的桌面包。", "No desktop package matches this selection."), code: v.NoTarget}
	variant, current := clip.MyGo, clip.FinalTauri
	switch q.edition {
	case "legacy":
		variant = clip.Tauri
	case "older":
		current = "v0.3.2"
	case "native":
	default:
		return unavailable
	}
	target := q.target()
	r, err := clip.Check(ctx, clip.Request{Current: current, Variant: variant, Target: target, Tag: "v0.4.0"})
	if err != nil || r.Status == v.Deny {
		if q.system == "darwin" && variant == clip.Tauri && r.Code == v.TargetMismatch {
			unavailable.detail = l.pick("macOS 只提供 MyGo Native，请选择对应的 MyGo 版本。", "macOS uses MyGo Native. Choose your MyGo version above.")
			unavailable.code = r.Code
		}
		return unavailable
	}
	if r.Code == v.OK && r.Advice == "same_desktop_only" && len(r.Indexes) == 1 {
		return guidance{l.pick("后续版本走独立的 Native 通道", "Future updates use the Native channel"),
			l.pick("可等待 v0.4.0 正式版。想体验候选版，可在 DezirClip 的“设置 → 关于”中选择预览版。", "Wait for the stable v0.4.0 release, or choose Preview in DezirClip under Settings → About to try release candidates."),
			r.Indexes[0], r.Code}
	}
	final, err := clip.Check(ctx, clip.Request{Tag: clip.FinalTauri})
	if err != nil || final.Status != v.Allow {
		return unavailable
	}
	for _, entry := range final.Entries {
		if entry.Variant != clip.MyGo || entry.Target != target {
			continue
		}
		switch r.Code {
		case v.ManualMigration:
			return guidance{l.pick("先备份，再手动切换到 MyGo", "Back up before switching to MyGo"),
				l.pick("v0.3.3 是 Tauri 末版。备份后记下数据目录，关闭自启并从托盘退出。切换后核对历史、附件和受保护条目。", "Tauri ends at v0.3.3. Back up, note the data folder, stop autostart and quit via the tray. Check history, files and protected items in MyGo."),
				entry.Name, r.Code}
		case v.BridgeRequired:
			return guidance{l.pick("先更新到 MyGo "+r.Bridge, "Update to MyGo "+r.Bridge+" first"),
				l.pick("在原应用中检查更新。升级后会使用独立的 Native 通道，可继续接收后续版本。", "Check for updates in the existing app. The new version will use the separate Native update channel for future releases."),
				entry.Name, r.Code}
		}
	}
	return unavailable
}

type selectPackage func(mygo.OpenDialogOptions) ([]string, error)
type checkPackage func(context.Context, string, string) (clip.DownloadReport, error)

func migrationFeature(h *desktop, open func(string)) feature {
	return migrationWithFiles(h, open, mygo.Dialog.Open, clip.CheckDownload)
}

func migrationWithFiles(h *desktop, open func(string), choose selectPackage, check checkPackage) feature {
	initial := "legacy"
	if runtime.GOOS == "darwin" {
		initial = "older"
	}
	edition, osName, arch := ui.NewSignal(initial), ui.NewSignal(runtime.GOOS), ui.NewSignal(runtime.GOARCH)
	current := func() clipChoice { return clipChoice{edition.Get(), osName.Get(), arch.Get()} }
	type result struct {
		choice clipChoice
		busy   bool
		code   v.Code
	}
	status := ui.NewSignal(result{})
	lifetime, end := context.WithCancel(h.ctx)
	var workers sync.WaitGroup
	var stop context.CancelFunc
	var sequence uint64
	clear := func() {
		sequence++
		if stop != nil {
			stop()
			stop = nil
		}
		status.Set(result{})
	}
	verify := func(c *ui.Context, l locale, q clipChoice, name string) {
		if !h.live || lifetime.Err() != nil || stop != nil || q != current() || name == "" {
			return
		}
		clear()
		job := sequence
		paths, err := choose(mygo.OpenDialogOptions{
			Parent: h.main, Title: l.pick("选择已下载的 MyGo 安装包", "Choose the downloaded MyGo package"),
			Filters: []mygo.FileFilter{{Name: name, Extensions: []string{strings.TrimPrefix(filepath.Ext(name), ".")}}},
		})
		if lifetime.Err() != nil || sequence != job || current() != q {
			return
		}
		if err != nil || len(paths) > 1 {
			status.Set(result{choice: q, code: v.StorageError})
			return
		}
		if len(paths) == 0 || paths[0] == "" {
			return
		}
		ctx, cancel := context.WithCancel(lifetime)
		stop = cancel
		status.Set(result{choice: q, busy: true})
		workers.Add(1)
		go func(path string) {
			defer workers.Done()
			defer cancel()
			r, err := check(ctx, q.target(), path)
			if ctx.Err() != nil {
				return
			}
			code := r.Code
			if err != nil || code == "" {
				code = v.StorageError
			}
			if code == v.OK && (r.Status != v.Allow || !r.Signed || r.Target != q.target() || r.Tag != clip.FinalTauri || r.Variant != clip.MyGo || r.Verified == nil || r.Expected == nil || r.Verified.Name != name || !r.Verified.Valid() || *r.Expected != *r.Verified) {
				code = v.InvalidSchema
			}
			c.Post(func() {
				if lifetime.Err() != nil || job != sequence {
					return
				}
				stop = nil
				if q != current() {
					status.Set(result{})
					return
				}
				status.Set(result{choice: q, code: code})
			})
		}(paths[0])
	}
	panel := func(c *ui.Context, k controls.Kit, l locale) {
		muted := func() s.Color { return k.Theme(c).TextMuted }
		ui.Column().Style(s.Width(s.Fill), s.Gap(spacing(c, 8, 6))).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Text(l.pick("DezirClip 迁移", "DezirClip migration")).Style(s.FontSize(19), s.FontWeight(650), s.Grow(1))
				ui.DynamicOn(func() result { return result{choice: current(), busy: status.Get().busy} }, func(st result) {
					q := st.choice
					guide := q.guide(h.ctx, l)
					if guide.code != v.ManualMigration && guide.code != v.BridgeRequired {
						return
					}
					if st.busy {
						k.Button(c, controls.ButtonOptions{Label: l.text("cancel")}).OnClick(clear)
						return
					}
					k.Button(c, controls.ButtonOptions{Label: l.pick("校验安装包", "Verify file"), Primary: true}).OnClick(func() { verify(c, l, q, guide.reference) })
				})
				k.Button(c, controls.ButtonOptions{Label: l.pick("v0.3.3 发布说明", "v0.3.3 release notes")}).OnClick(func() {
					if h.live && h.ctx.Err() == nil {
						open(clipNotes)
					}
				})
			})
			group := func(signal *ui.Signal[string], label string, items ...controls.RadioOption) {
				k.RadioGroup(c, signal, controls.RadioGroupOptions{Label: label, Options: items, OnChange: clear})
			}
			option := func(id, label string) controls.RadioOption { return controls.RadioOption{Value: id, Label: label} }
			ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				ui.Text(l.pick("当前版本", "Edition")).Style(s.FontSize(14), s.Grow(1), s.TextColor(muted))
				group(edition, l.pick("已装版本", "Installed edition"), option("legacy", "Tauri"), option("older", "MyGo < 0.3.3"), option("native", "MyGo 0.3.3"))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				group(osName, l.pick("安装方式", "Package type"), option("windows", "Windows"), option("linux", "AppImage"), option("darwin", "macOS"))
				ui.Spacer()
				group(arch, l.pick("处理器", "Processor"), option("amd64", "x64"), option("arm64", "ARM64"))
			})
			ui.DynamicOn(current, func(q clipChoice) {
				a := q.guide(h.ctx, l)
				ui.Column().Style(s.Width(s.Fill), s.Gap(spacing(c, 7, 5))).Children(func() {
					// Keep the selected file beside its platform controls. A long
					// translated paragraph must not push it below the viewport.
					if a.reference != "" {
						label := l.pick("安装包", "Package")
						if a.code == v.OK {
							label = l.pick("更新通道", "Channel")
						}
						ui.Row().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
							ui.Text(label).Style(s.FontSize(13), s.TextColor(muted))
							ui.Text(a.reference).Style(s.FontSize(13), s.FontWeight(550), s.Wrap(true), s.Grow(1), s.Basis(0), s.MinWidth(0))
						})
					}
					ui.Divider().Style(s.Background(func() s.Color { return k.Theme(c).Border }))
					ui.Text(a.title).Role(ui.RoleStatus).Style(s.Width(s.Fill), s.FontSize(16), s.FontWeight(650), s.Wrap(true))
					ui.Text(a.detail).Style(s.Width(s.Fill), s.FontSize(14), s.Wrap(true), s.TextColor(muted))
				})
			})
		})
	}
	return feature{id: "clip", panel: panel, release: func() { end(); workers.Wait() }, hint: func(l locale) string {
		st := status.Get()
		if st.choice == current() {
			if st.busy {
				return l.pick("正在本地校验签名和文件摘要…", "Checking the signature and hash locally…")
			}
			switch st.code {
			case v.OK:
				return l.pick("签名、大小和 SHA-256 均匹配。未运行安装包。", "Signature, size and SHA-256 match. Nothing was run.")
			case v.TargetMismatch:
				return l.pick("文件名不匹配，请核对包名、系统和架构。", "Wrong file name. Check the package, OS and CPU.")
			case v.BadSignature, v.SizeMismatch, v.DigestMismatch:
				return l.pick("校验失败，请勿运行。请从发布页重新下载。", "Check failed. Do not run this file. Download it again.")
			default:
				return l.pick("无法校验，请选择可读的本地安装包。", "Choose a readable local package to verify.")
			}
		}
		return l.pick("仅离线校验所选文件，不安装、不读取剪贴板。", "Offline file check only. No install or clipboard access.")
	}}
}
