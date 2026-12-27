package main

import (
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"example.org/deziro-starter/internal/app"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

func TestMigrationUsesPublishedNames(t *testing.T) {
	b, err := os.ReadFile("../sdk/testdata/clip-v0.3.3/native-stable.json")
	if err != nil {
		t.Fatal(err)
	}
	var channel struct {
		Native map[string]struct {
			URL string `json:"url"`
		} `json:"mygo_platforms"`
	}
	if err := json.Unmarshal(b, &channel); err != nil || len(channel.Native) != 6 {
		t.Fatal(err)
	}
	for _, osName := range []string{"windows", "linux", "darwin"} {
		for arch, system := range map[string]string{"arm64": "aarch64", "amd64": "x86_64"} {
			for _, lang := range []locale{"zh-CN", "en"} {
				for _, edition := range []string{"legacy", "older", "native"} {
					q := clipChoice{edition, osName, arch}
					a := q.guide(t.Context(), lang)
					want := map[string]v.Code{"legacy": v.ManualMigration, "older": v.BridgeRequired, "native": v.OK}[edition]
					file := path.Base(channel.Native[osName+"-"+system].URL)
					if want == v.OK {
						file = "native-stable.json"
					}
					if q.edition == "legacy" && osName == "darwin" {
						want = v.TargetMismatch
						file = ""
					}
					if a.title == "" || a.detail == "" || a.code != want || a.reference != file {
						t.Fatal(q, a, want, file)
					}
				}
			}
		}
	}
	for _, q := range []clipChoice{{"native", "freebsd", "amd64"}, {"native", "windows", "i386"}, {"unknown", "windows", "amd64"}} {
		if a := q.guide(t.Context(), "zh-CN"); a.reference != "" || a.code == v.OK {
			t.Fatal(q, a)
		}
	}
}
func TestMigrationInteraction(t *testing.T) {
	m := app.Model{Config: product}
	h := &desktop{ctx: t.Context(), model: m, ctrl: m.Start()}
	defer h.ctrl.Drain()
	var urls []string
	h.features = []feature{migrationFeature(h, func(url string) { urls = append(urls, url) })}
	defer h.features[0].release()
	tt := ui.NewTester(desktopView(t.Context(), product, h.ctrl, false, "clip", h), minWidth, minHeight)
	defer tt.Close()
	tt.UseScreenReader()
	click(t, tt, "v0.3.3 发布说明")
	if len(urls) != 0 {
		t.Fatal("snapshot started browser")
	}
	click(t, tt, "Windows")
	click(t, tt, "Tauri")
	click(t, tt, "x64")
	checkReference := func(file, title, site string) {
		t.Helper()
		visible(t, tt, file, title, site)
		ref, _ := tt.Find(file)
		advice, _ := tt.Find(title)
		footer, _ := tt.Find(site)
		if ref.Y+ref.H > advice.Y || advice.Y+advice.H > footer.Y {
			t.Fatalf("package hidden behind migration instructions or footer: %+v %+v %+v", ref, advice, footer)
		}
	}
	checkReference(testClipFile, "先备份，再手动切换到 MyGo", "访问官网")
	tt.Key(0, ui.KeyRight)
	tt.Advance(time.Millisecond * 160)
	tt.Frame()
	visible(t, tt, "DezirClip-v0.3.3-windows-arm64-MyGo-setup.exe")
	if !tt.Focused("ARM64") {
		t.Fatal("keyboard focus not retained")
	}
	click(t, tt, "macOS")
	visible(t, tt, "请核对桌面类型和系统")
	if tt.HasExactText("安装包") {
		t.Fatal("legacy macOS package offered")
	}
	click(t, tt, "MyGo < 0.3.3")
	visible(t, tt, "先更新到 MyGo v0.3.3", "DezirClip-MyGo_0.3.3_aarch64.dmg")
	click(t, tt, "English")
	click(t, tt, "AppImage")
	visible(t, tt, "Update to MyGo v0.3.3 first", "DezirClip-MyGo_0.3.3_aarch64.AppImage")
	click(t, tt, "Dark mode")
	click(t, tt, "MyGo 0.3.3")
	visible(t, tt, "Future updates use the Native channel", "native-stable.json")
	click(t, tt, "Updates")
	click(t, tt, "DezirClip")
	visible(t, tt, "native-stable.json")
	click(t, tt, "Tauri")
	checkReference("DezirClip-MyGo_0.3.3_aarch64.AppImage", "Back up before switching to MyGo", "Website")
	h.live = true
	click(t, tt, "v0.3.3 release notes")
	if len(urls) != 1 || urls[0] != "https://github.com/qiyuanhuakai/dezirclip/releases/tag/v0.3.3" {
		t.Fatal(urls)
	}
	if st := h.ctrl.Snapshot(); st.Phase != "development" || st.CanInstall || st.CanCheck || st.CanReveal || st.CanDownload || st.Preview {
		t.Fatal("guide changed update flow")
	}
}

func migrationTestUI(t *testing.T, choose selectPackage, check checkPackage) (*desktop, *ui.Tester) {
	t.Helper()
	m := app.Model{Config: product}
	h := newDesktop(t.Context(), m)
	h.ctrl = m.Start()
	for i, f := range h.features {
		if f.id == "clip" {
			f.release()
			h.features[i] = migrationWithFiles(h, func(string) { t.Error("unexpected external navigation") }, choose, check)
		}
	}
	tt := ui.NewTester(desktopView(t.Context(), product, h.ctrl, false, "clip", h), minWidth, minHeight)
	t.Cleanup(func() {
		for _, f := range h.features {
			if f.release != nil {
				f.release()
			}
		}
		tt.Close()
		h.ctrl.Drain()
	})
	click(t, tt, "Windows")
	click(t, tt, "Tauri")
	click(t, tt, "x64")
	return h, tt
}

const testClipFile = "DezirClip-v0.3.3-windows-x64-MyGo-setup.exe"

func TestMigrationChooser(t *testing.T) {
	var selections int
	dir := t.TempDir()
	name := filepath.Join(dir, testClipFile)
	if err := os.WriteFile(name, []byte("incorrect size"), 0600); err != nil {
		t.Fatal(err)
	}
	h, tt := migrationTestUI(t, func(opts mygo.OpenDialogOptions) ([]string, error) {
		selections++
		if opts.Multiple || opts.Directory || len(opts.Filters) != 1 || opts.Filters[0].Name != testClipFile || opts.Filters[0].Extensions[0] != "exe" {
			t.Fatal(opts)
		}
		switch selections {
		case 1:
			return nil, nil
		case 2:
			return nil, errors.New("private-folder")
		case 3:
			return []string{filepath.Join(dir, "private-folder.exe")}, nil
		default:
			return []string{name}, nil
		}
	}, clip.CheckDownload)
	click(t, tt, "校验安装包")
	if selections != 0 {
		t.Fatal("snapshot opened a dialog")
	}
	h.live = true
	click(t, tt, "校验安装包")
	visible(t, tt, "仅离线校验所选文件，不安装、不读取剪贴板。")
	click(t, tt, "校验安装包")
	visible(t, tt, "无法校验，请选择可读的本地安装包。")
	click(t, tt, "校验安装包")
	awaitText(t, tt, "文件名不匹配，请核对包名、系统和架构。")
	if tt.HasText("private-folder") {
		t.Fatal("picker error leaked")
	}
	click(t, tt, "校验安装包")
	awaitText(t, tt, "校验失败，请勿运行。请从发布页重新下载。")
	click(t, tt, "English")
	visible(t, tt, "Check failed. Do not run this file. Download it again.")
	click(t, tt, "ARM64")
	visible(t, tt, "Offline file check only. No install or clipboard access.")
	click(t, tt, "x64")
	visible(t, tt, "Offline file check only. No install or clipboard access.")
	click(t, tt, "MyGo 0.3.3")
	if tt.HasExactText("Verify file") {
		t.Fatal("already on the new channel")
	}
	click(t, tt, "Tauri")
	click(t, tt, "macOS")
	if tt.HasExactText("Verify file") {
		t.Fatal("Tauri for macOS should not be offered")
	}
	if selections != 4 {
		t.Fatal(selections)
	}
}

func TestMigrationCancelAndChoiceChanges(t *testing.T) {
	var calls atomic.Int32
	exits := make(chan struct{}, 3)
	h, tt := migrationTestUI(t, func(mygo.OpenDialogOptions) ([]string, error) { return []string{testClipFile}, nil },
		func(ctx context.Context, target, path string) (clip.DownloadReport, error) {
			calls.Add(1)
			<-ctx.Done()
			exits <- struct{}{}
			return clip.DownloadReport{Code: v.BadSignature}, nil
		})
	h.live = true
	click(t, tt, "校验安装包")
	visible(t, tt, "正在本地校验签名和文件摘要…")
	click(t, tt, "软件更新")
	click(t, tt, "DezirClip")
	click(t, tt, "取消")
	visible(t, tt, "校验安装包")
	click(t, tt, "校验安装包")
	click(t, tt, "ARM64")
	visible(t, tt, "校验安装包", "仅离线校验所选文件，不安装、不读取剪贴板。")
	click(t, tt, "x64")
	click(t, tt, "校验安装包")
	for _, f := range h.features {
		if f.id == "clip" {
			f.release()
		}
	}
	tt.Frame()
	if calls.Load() != 3 || len(exits) != 3 || tt.HasText("校验失败") {
		t.Fatal(calls.Load(), len(exits), tt.Texts())
	}
}

func TestMigrationRejectsWrongReceipt(t *testing.T) {
	h, tt := migrationTestUI(t, func(mygo.OpenDialogOptions) ([]string, error) { return []string{testClipFile}, nil },
		func(ctx context.Context, target, path string) (clip.DownloadReport, error) {
			return clip.DownloadReport{Status: v.Allow, Code: v.OK, Signed: true, Tag: clip.FinalTauri, Target: "windows-arm64-setup", Variant: clip.MyGo}, nil
		})
	h.live = true
	click(t, tt, "校验安装包")
	awaitText(t, tt, "无法校验，请选择可读的本地安装包。")
}

func TestMigrationRealDownload(t *testing.T) {
	dir := os.Getenv("DZ_TEST_CLIP_ARTIFACTS")
	if dir == "" {
		t.Skip("optional published input")
	}
	h, tt := migrationTestUI(t, func(mygo.OpenDialogOptions) ([]string, error) { return []string{filepath.Join(dir, testClipFile)}, nil }, clip.CheckDownload)
	h.live = true
	click(t, tt, "校验安装包")
	awaitText(t, tt, "签名、大小和 SHA-256 均匹配。未运行安装包。")
	if s := h.ctrl.Snapshot(); s.CanInstall || s.CanDownload || s.CanReveal || s.Phase != "development" {
		t.Fatal(s)
	}
	if dest := os.Getenv("DZ_TEST_MIGRATION_PREVIEW"); dest != "" {
		f, err := os.OpenFile(filepath.Join(dest, "verified.png"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, tt.Image())
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
	click(t, tt, "English")
	visible(t, tt, "Signature, size and SHA-256 match. Nothing was run.")
	click(t, tt, "MyGo < 0.3.3")
	visible(t, tt, "Offline file check only. No install or clipboard access.")
}
