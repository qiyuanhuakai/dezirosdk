package packaging

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/trial"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// The pilot runner supplies a disposable, clean, locally tagged copy of the
// Canvas sources. No release or caller key is used. Keep the signed fixtures
// inside this test run and let the product test use the actual UI provider.
func TestPilotCanvasArchives(t *testing.T) {
	dir := os.Getenv("DEZIRO_CANVAS_TEST_BUILDS")
	if dir == "" {
		t.Skip("run scripts/pilots.mjs --signed-canvas")
	}
	const id, tag = "dezirocanvas", "v0.1.0"
	artifacts := filepath.Join(dir, "test-archives")
	if err := os.Mkdir(artifacts, 0700); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(artifacts, tag)
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	matrix := release.Matrix{Schema: 1, ID: id, Repo: v.Owner + id, Version: tag, Program: v.ModulePrefix + id + "/cmd/deziro-canvas", Revision: os.Getenv("DEZIRO_CANVAS_TEST_REVISION"), Targets: map[string]release.Package{}}
	no := false
	published := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	simulated := v.PublicRelease{Tag: tag, Published: &published, Draft: &no, Preview: &no}
	for _, osName := range []string{"darwin", "linux", "windows"} {
		for _, arch := range []string{"amd64", "arm64"} {
			target := osName + "-" + arch + "-portable"
			name := "deziro-canvas_" + strings.TrimPrefix(tag, "v") + "_" + osName + "_" + arch
			entry := "deziro-canvas"
			if osName == "windows" {
				name += ".zip"
				entry += ".exe"
			} else {
				name += ".tar.gz"
			}
			matrix.Targets[target] = release.Package{Name: name, Entry: entry}
			dst := filepath.Join(base, name)
			if err := archive(t.Context(), filepath.Join(dir, target, entry), dst, entry); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(dst)
			if err != nil {
				t.Fatal(err)
			}
			simulated.Assets = append(simulated.Assets, v.PublicAsset{Name: name, State: "uploaded", Size: int64(len(raw)), Digest: "sha256:" + v.Digest(raw)})
		}
	}
	for n, value := range map[string]any{"matrix.json": matrix, "github.json": simulated} {
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(base, n), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := trial.Run(t.Context(), trial.Request{ID: id, Current: "0.0.9", Tag: tag, Artifacts: artifacts, Out: filepath.Join(dir, "test-repository")})
	if err != nil || r.Status != v.Allow || r.Matched != 6 || !r.Cleaned || r.Installed || r.ProductionReady {
		t.Fatal(r.Code, r.Failed, err)
	}
}
