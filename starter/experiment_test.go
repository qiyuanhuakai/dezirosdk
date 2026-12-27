package main

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"example.org/deziro-starter/internal/app"
	"github.com/egoist/mygo/ui"
	"github.com/qiyuanhuakai/dezirosdk/sdk/examples/lab"
)

func labWindow(t *testing.T, run func(context.Context) (lab.Result, error), width, height float32) (*desktop, *ui.Tester) {
	t.Helper()
	model := app.Model{Config: product}
	h := &desktop{ctx: t.Context(), model: model, ctrl: model.Start()}
	h.features = []feature{labFeature(h, run)}
	tt := ui.NewTester(desktopView(t.Context(), product, h.ctrl, false, "tools", h), width, height)
	t.Cleanup(func() {
		h.features[0].release()
		tt.Close()
		h.ctrl.Close()
		h.ctrl.Drain()
	})
	return h, tt
}
func awaitText(t *testing.T, tt *ui.Tester, text string) {
	t.Helper()
	until := time.Now().Add(45 * time.Second)
	for !tt.HasExactText(text) && time.Now().Before(until) {
		time.Sleep(time.Millisecond * 3)
		tt.Frame()
	}
	if !tt.HasExactText(text) {
		t.Fatal(text, tt.Texts())
	}
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
}

func TestLabExercise(t *testing.T) {
	h, tt := labWindow(t, lab.Run, minWidth, minHeight)
	// The same action in snapshot mode must never create files or run jobs.
	click(t, tt, "开始演练")
	visible(t, tt, "开始演练", "保留新目录")
	h.live = true
	click(t, tt, "开始演练")
	awaitText(t, tt, "四项检查通过，临时文件已清理。")
	visible(t, tt, "v1.0.0   →   v2.0.0", "已丢弃  DIGEST_MISMATCH", "已拒绝  CATALOG_ROLLBACK", "已阻止  CATALOG_CONFLICT")
	click(t, tt, "软件更新")
	visible(t, tt, "本地开发模式")
	click(t, tt, "离线演练")
	click(t, tt, "English")
	click(t, tt, "Dark mode")
	visible(t, tt, "Run again", "Blocked  CATALOG_CONFLICT", "Discarded  DIGEST_MISMATCH")
	click(t, tt, "Run again")
	awaitText(t, tt, "All four checks passed. Temporary files removed.")
	visible(t, tt, "Rejected  CATALOG_ROLLBACK", "Blocked  CATALOG_CONFLICT", "Website")
	if s := h.ctrl.Snapshot(); s.CanCheck || s.CanDownload || s.CanInstall || s.CanReveal || s.Phase != "development" {
		t.Fatal(s)
	}
}

func TestLabCancelAndClose(t *testing.T) {
	var calls atomic.Int32
	exited := make(chan struct{}, 2)
	h, tt := labWindow(t, func(ctx context.Context) (lab.Result, error) {
		calls.Add(1)
		<-ctx.Done()
		exited <- struct{}{}
		return lab.Result{}, ctx.Err()
	}, minWidth, minHeight)
	h.live = true
	click(t, tt, "开始演练")
	click(t, tt, "工作区")
	click(t, tt, "离线演练")
	click(t, tt, "取消")
	awaitText(t, tt, "操作已取消。")
	if calls.Load() != 1 {
		t.Fatal("duplicate jobs")
	}
	click(t, tt, "再试一次")
	h.features[0].release()
	if calls.Load() != 2 || len(exited) != 2 {
		t.Fatal("unfinished worker")
	}
	tt.Frame()
	if tt.HasExactText("四项检查通过，临时文件已清理。") {
		t.Fatal("late result")
	}
}

func TestLabFailure(t *testing.T) {
	h, tt := labWindow(t, func(context.Context) (lab.Result, error) {
		return lab.Result{}, errors.New("private-directory")
	}, minWidth, minHeight)
	h.live = true
	click(t, tt, "开始演练")
	awaitText(t, tt, "演练未完成。请检查临时目录的权限和可用空间。")
	visible(t, tt, "再试一次", "保留新目录")
	if tt.HasText("private-directory") {
		t.Fatal("exposed error")
	}
}

func TestLabPreview(t *testing.T) {
	dir := os.Getenv("DZ_TEST_LAB_PREVIEW")
	if dir == "" {
		t.Skip("optional local preview")
	}
	h, tt := labWindow(t, lab.Run, windowWidth, windowHeight)
	h.live = true
	click(t, tt, "开始演练")
	awaitText(t, tt, "四项检查通过，临时文件已清理。")
	f, err := os.OpenFile(filepath.Join(dir, "lab-result.png"), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, tt.Image())
	if closeErr := f.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}
