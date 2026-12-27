package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"example.org/deziro-starter/internal/app"
	"github.com/egoist/mygo/ui"
	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestProjectInitial(t *testing.T) {
	if projectInitial(app.Config{ID: "my-notes", Repo: "Example-Team/my-notes"}) != "M" ||
		projectInitial(app.Config{ID: "dezirocanvas", Repo: "qiyuanhuakai/dezirocanvas"}) != "" ||
		projectInitial(app.Config{}) != "" {
		t.Fatal("unexpected app mark")
	}
}

func TestWindow(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, updates := range []bool{false, true} {
			for _, size := range [][2]int{{480, 365}, {560, 388}} {
				im := ui.Render(view(context.Background(), app.Model{Config: product}, dark, updates), size[0], size[1], 1)
				if im.Bounds().Dx() != size[0] || im.Bounds().Dy() != size[1] {
					t.Fatal(im.Bounds())
				}
			}
		}
	}
}

func TestSelectedTools(t *testing.T) {
	m := app.Model{Config: product}
	h := newDesktop(t.Context(), m)
	h.ctrl = m.Start()
	defer h.ctrl.Drain()
	names := map[string]string{"resident": "常驻与托盘", "workbench": "文档工作台", "hybrid": "后端连接", "overlay": "桌面时钟", "lab": "离线更新演练", "clip": "DezirClip 迁移"}
	got := map[string]bool{}
	for _, feature := range h.features {
		if names[feature.id] == "" || got[feature.id] {
			t.Fatal("unknown or duplicate feature", feature.id)
		}
		got[feature.id] = true
	}
	for id := range names {
		if got[id] != slices.Contains(product.Capabilities, id) {
			t.Fatal("capability mismatch", id)
		}
	}
	if len(h.features) == 0 {
		return
	}
	tt := ui.NewTester(desktopView(t.Context(), product, h.ctrl, false, "workspace", h), minWidth, minHeight)
	defer tt.Close()
	for id := range got {
		click(t, tt, locale("zh-CN").text(id))
		if !tt.HasExactText(names[id]) {
			t.Fatal("missing tool", id, tt.Texts())
		}
	}
	click(t, tt, "English")
	for id := range got {
		click(t, tt, locale("en").text(id))
		visible(t, tt, map[string]string{"resident": "Hide to tray", "workbench": "Open file…", "hybrid": "Connect", "overlay": "Enable shortcut", "lab": "Run demo", "clip": "v0.3.3 release notes"}[id])
	}
	if h.live || h.main != nil || h.ctrl.Snapshot().CanCancel {
		t.Fatal("headless render started a desktop service")
	}
}

func click(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(150 * time.Millisecond)
	tt.Frame()
}

func visible(t *testing.T, tt *ui.Tester, labels ...string) {
	t.Helper()
	for _, label := range labels {
		r, ok := tt.Find(label)
		if !ok || r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X+r.W > minWidth+1 || r.Y+r.H > minHeight+1 {
			t.Fatalf("%q outside compact window: %+v among %q", label, r, tt.Texts())
		}
	}
}

func TestWindowReadsLatestSnapshotAtMount(t *testing.T) {
	if nativeLanguage(locale(app.Chinese)) != "zh-Hans" || nativeLanguage(locale(app.English)) != "en" {
		t.Fatal("mismatched native menu and application languages")
	}
	ctrl := app.Model{Config: product}.Start()
	defer ctrl.Close()
	content := window(t.Context(), product, ctrl, false, "workspace")
	if err := ctrl.Dispatch(t.Context(), app.English); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(content, minWidth, minHeight)
	defer tt.Close()
	if !tt.HasExactText("Workspace") {
		t.Fatalf("lost pre-mount change: %v", tt.Texts())
	}
	click(t, tt, "中文")
	if !tt.HasExactText("工作区") {
		t.Fatalf("lost subscribed change: %v", tt.Texts())
	}
}

func TestWindowInteraction(t *testing.T) {
	cfg := product
	cfg.PublicKey = ""
	cfg.UpdateProtocol, cfg.TrustRoot = "v1", nil
	file := filepath.Join(t.TempDir(), "settings.json")
	ctrl := app.Model{Config: cfg, SettingsPath: file}.Start()
	defer ctrl.Close()
	tt := ui.NewTester(window(t.Context(), cfg, ctrl, false, "workspace"), minWidth, minHeight)
	defer tt.Close()
	tt.UseScreenReader()
	visible(t, tt, "输入文字", "Unicode 码点", "访问官网")
	click(t, tt, "输入文字")
	if !tt.Focused("输入文字") {
		t.Fatal("editor did not receive focus")
	}
	tt.Type("A界")
	tt.Frame()
	for _, s := range []string{"2", "4", "1"} {
		if !tt.HasExactText(s) {
			t.Fatal(tt.Texts())
		}
	}
	click(t, tt, "深色外观")
	click(t, tt, "English")
	visible(t, tt, "Clear", "Unicode code points", "Website")
	if externalProject(cfg) {
		if _, ok := tt.Find("Updates"); ok || ctrl.Snapshot().CanCheck || projectWebsite(cfg) != "https://github.com/"+cfg.Repo || dataFolder(cfg) != cfg.InstallID {
			t.Fatal("external project inherited Deziro endpoints or data")
		}
	} else {
		click(t, tt, "Updates")
		visible(t, tt, "Stable", "Preview", "Development mode", "Check for updates")
		click(t, tt, "Preview")
		if s := ctrl.Snapshot(); !s.Preview || s.CanCheck || s.Theme != "dark" || s.Language != "en" {
			t.Fatal(s)
		}
		if !tt.HasExactText(locale("en").text("previewHint")) {
			t.Fatal(tt.Texts())
		}
	}
	click(t, tt, "About")
	visible(t, tt, "Appearance", "System", "Light mode", "Dark mode")
	click(t, tt, "System")
	click(t, tt, "Workspace")
	if !tt.HasExactText("4") {
		t.Fatalf("draft lost after switching tabs: %q", tt.Texts())
	}
	click(t, tt, "Clear")
	if !tt.HasExactText("0") || tt.HasExactText("4") {
		t.Fatal(tt.Texts())
	}
	b, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(b), "A界") || ctrl.Snapshot().Theme != "system" {
		t.Fatal(string(b), err)
	}
}

func TestContrastChangesWithoutDroppingText(t *testing.T) {
	ctrl := app.Model{Config: product}.Start()
	defer ctrl.Close()
	tt := ui.NewTester(window(t.Context(), product, ctrl, false, "workspace"), minWidth, minHeight)
	defer tt.Close()
	click(t, tt, "输入文字")
	tt.Type("A界")
	tt.Frame()
	// The leading app mark is drawn in the current accent. Track its
	// background rather than text pixels, which differ by font and OS.
	pixel := func() uint32 {
		im := tt.Image()
		r, g, b, _ := im.At(30, 28).RGBA()
		return (r>>8)<<16 | (g>>8)<<8 | (b >> 8)
	}
	initial := pixel()
	tt.SetPreferences(ui.Preferences{HighContrast: true, ReduceMotion: true})
	tt.Frame()
	if next := pixel(); next == initial || next != 0 {
		t.Fatalf("accent did not adopt high contrast: %x -> %x", initial, next)
	}
	visible(t, tt, "输入文字", "Unicode 码点", "访问官网")
	tt.SetPreferences(ui.Preferences{})
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if next := pixel(); next != initial {
		t.Fatalf("accent not restored: %x -> %x", initial, next)
	}
	if !tt.Focused("输入文字") || !tt.HasExactText("4") {
		t.Fatal("preferences reset editor", tt.Texts())
	}
}

type fakeHTTP func(*http.Request) (*http.Response, error)

func (f fakeHTTP) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUpdatePreferencesView(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := product
	cfg.Repo = "qiyuanhuakai/" + cfg.ID // isolated fake feed, not the generated app's repository
	cfg.UpdateProtocol, cfg.TrustRoot = "v1", nil
	cfg.PublicKey = base64.StdEncoding.EncodeToString(pub)
	cfg.Version = "0.1.0"
	target := runtime.GOOS + "-" + runtime.GOARCH + "-portable"
	e, err := update.Sign(update.Release{Schema: 1, ID: cfg.ID, Version: "v1.0.0", Expires: time.Now().Add(time.Hour),
		Targets: map[string]update.Asset{target: {Name: "app.zip", SHA256: verify.Digest([]byte("test")), Size: 4}}}, key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(update.Catalog{e})
	m := app.Model{Config: cfg, SettingsPath: filepath.Join(t.TempDir(), "settings.json"), Cache: t.TempDir(),
		Client: update.Client{Transport: fakeHTTP(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "deziro.qiyuaner.moe" {
				t.Error("manual action contacted a package host")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
		})}}
	c := m.Start()
	defer c.Drain()
	tt := ui.NewTester(window(t.Context(), cfg, c, false, "updates"), minWidth, minHeight)
	defer tt.Close()
	wait := func(label string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for !tt.HasExactText(label) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			tt.Frame()
		}
		visible(t, tt, label)
	}
	save := func(name string) {
		t.Helper()
		if dir := os.Getenv("DZ_TEST_PREFERENCES_SHOTS"); dir != "" {
			f, err := os.OpenFile(filepath.Join(dir, name+".png"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image())
			if closeErr := f.Close(); err != nil || closeErr != nil {
				t.Fatal(err, closeErr)
			}
		}
	}
	visible(t, tt, "手动", "检查", "检查并下载", "检查更新")
	click(t, tt, "检查")
	if s := c.Snapshot(); s.Updates.StartupMode() != app.CheckAtStart || s.CanCancel {
		t.Fatal(s)
	}
	click(t, tt, "检查更新")
	wait("下载并校验")
	visible(t, tt, "24 小时后提醒", "跳过此版本", "发布说明")
	save("preferences")
	click(t, tt, "跳过此版本")
	visible(t, tt, "恢复提醒", "检查更新")
	if s := c.Snapshot(); s.CanDownload || s.Deferred.Version != "v1.0.0" {
		t.Fatal(s)
	}
	click(t, tt, "English")
	visible(t, tt, "Restore alerts", "Manual", "Check", "Check & download")
	click(t, tt, "Restore alerts")
	click(t, tt, "Check & download")
	click(t, tt, "Check for updates")
	wait("Download and verify")
	visible(t, tt, "Check again", "Release notes", "Remind in 24 h", "Skip version")
	click(t, tt, "Dark mode")
	visible(t, tt, "Release notes", "Remind in 24 h", "Skip version")
	save("preferences-en")
	click(t, tt, "Workspace")
	visible(t, tt, "View update")
	click(t, tt, "View update")
	click(t, tt, "Remind in 24 h")
	visible(t, tt, "Restore alerts", "Check for updates")
	if s := c.Snapshot(); s.Updates.StartupMode() != app.StageAtStart || s.Deferred.Until <= time.Now().Unix() || s.Candidate != "" {
		t.Fatal(s)
	}
	click(t, tt, "Preview")
	if tt.HasExactText("Restore alerts") {
		t.Fatal("reused the stable decision")
	}
	click(t, tt, "Stable")
	click(t, tt, "Restore alerts")
	click(t, tt, "Manual")
	if s := c.Snapshot(); s.Updates.Mode != "" || s.Deferred.Version != "" {
		t.Fatal(s)
	}
}

func TestWindowDownload(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := product
	cfg.Repo = "qiyuanhuakai/" + cfg.ID // isolated fake feed, not the generated app's repository
	cfg.UpdateProtocol, cfg.TrustRoot = "v1", nil
	cfg.PublicKey = base64.StdEncoding.EncodeToString(pub)
	cfg.Version = "0.1.0"
	target := runtime.GOOS + "-" + runtime.GOARCH + "-portable"
	body := "test"
	e, err := update.Sign(update.Release{Schema: 1, ID: cfg.ID, Version: "v1.0.0", Expires: time.Now().Add(time.Hour), Targets: map[string]update.Asset{target: {Name: "app.zip", SHA256: verify.Digest([]byte(body)), Size: 4}}}, key)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(update.Catalog{e})
	bodyReader, bodyWriter := io.Pipe()
	defer bodyReader.Close()
	defer bodyWriter.Close()
	client := update.Client{Transport: fakeHTTP(func(r *http.Request) (*http.Response, error) {
		var src io.ReadCloser = io.NopCloser(strings.NewReader(string(b)))
		if r.URL.Host == "github.com" {
			src = bodyReader
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: src}, nil
	})}
	ctrl := app.Model{Config: cfg, Client: client, Cache: t.TempDir()}.Start()
	defer ctrl.Close()
	tt := ui.NewTester(window(t.Context(), cfg, ctrl, false, "updates"), minWidth, minHeight)
	defer tt.Close()
	wait := func(label string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !tt.HasExactText(label) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
			tt.Frame()
		}
		visible(t, tt, label)
	}
	click(t, tt, "English")
	click(t, tt, "Check for updates")
	wait("Download and verify")
	visible(t, tt, "Check again", "Release notes")
	click(t, tt, "Download and verify")
	wait("0%    0 B / 4 B")
	if err := tt.Focus("Cancel"); err != nil {
		t.Fatal(err)
	}
	write := func(part string) {
		done := make(chan error, 1)
		go func() { _, err := io.WriteString(bodyWriter, part); done <- err }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("transfer did not read the expected chunk")
		}
	}
	write(body[:2])
	wait("50%    2 B / 4 B")
	if !tt.Focused("Cancel") {
		t.Fatal("progress dropped keyboard focus")
	}
	write(body[2:])
	wait("100%    4 B / 4 B")
	visible(t, tt, "Download complete. Verifying the file…", "Cancel")
	if !tt.Focused("Cancel") || ctrl.Snapshot().CanReveal || tt.HasExactText("Show file") {
		t.Fatal("progress alone completed the transfer or lost focus", tt.Texts())
	}
	if err := bodyWriter.Close(); err != nil {
		t.Fatal(err)
	}
	wait("Show file")
	if ctrl.Snapshot().Transfer.Total != 0 || tt.HasExactText("100%    4 B / 4 B") {
		t.Fatal("progress survived completion")
	}
	path, err := ctrl.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	click(t, tt, "Preview")
	if _, err := os.Stat(path); !os.IsNotExist(err) || tt.HasExactText("Show file") {
		t.Fatal("stale file or control", err)
	}
}
