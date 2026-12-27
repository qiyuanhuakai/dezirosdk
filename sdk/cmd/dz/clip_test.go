package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

func TestClipCLI(t *testing.T) {
	var r clip.Report
	dest := filepath.Join(t.TempDir(), "report.json")
	cli(t, 2, &r, "clip", "--tag", "v0.4.0", "--variant", "tauri", "--current", "v0.3.3", "--target", "windows-amd64-setup", "--report", dest)
	if r.Code != v.ManualMigration || r.Phase != "mygo-only" || len(r.Entries) != 6 || r.ProductionReady {
		t.Fatal(r)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Fatal(err)
	}
	cli(t, 0, &r, "clip", "--tag", "v0.3.3")
	if r.Phase != "final-tauri" || len(r.Entries) != 10 {
		t.Fatal(r)
	}
	cli(t, 2, &r, "clip", "--tag", "v0.3.2", "--github-snapshot", "../../testdata/clip-v0.3.2-github.json")
	if r.ReleaseFiles != 49 || r.Code != v.ProofMissing {
		t.Fatal(r)
	}
	cli(t, 1, nil, "clip", "--tag", "v0.03.3")
	cli(t, 3, nil, "clip")
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--variant", "tauri")
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--artifacts", "dir")
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--channel", dest, "--report", dest)
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--github-snapshot", dest, "--report", dest)
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--channel", dest+"-missing")
	cli(t, 1, nil, "clip", "--tag", "v0.4.0", "--channel", dest)
}

func TestCutoverCLI(t *testing.T) {
	const base = "../../testdata/clip-v0.3.3"
	args := []string{"clip", "--tag", "v0.3.3", "--cutover", base}
	var r release.CutoverReport
	cli(t, 2, &r, append(args, "--github-snapshot", base+"/github.json")...)
	if r.Code != v.ProofMissing || !r.ChannelValidated || !r.LegacyPinned || r.Signed != 0 || r.ProductionReady {
		t.Fatal(r)
	}
	for _, opt := range []string{"file", "preview", "public-key", "native-channel", "channel", "target", "bridge", "variant", "current"} {
		value := "off"
		if opt == "preview" {
			value = "false"
		}
		cli(t, 3, nil, append(args, "--"+opt+"="+value)...)
	}
	for _, opt := range []string{"--cutover=", "--artifacts=", "--github-snapshot=", "--report=" + base + "/existing.json"} {
		cli(t, 3, nil, append(args, opt)...)
	}
	cli(t, 1, nil, "clip", "--tag", "v0.3.2", "--cutover", base)
}

func TestCaptureFlagsOffline(t *testing.T) {
	const base = "../../testdata/clip-v0.3.3"
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--capture-github=")
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--capture-github", base, "--report", base+"/overwrite.json")
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--capture-github", base, "--cutover", base)
	cli(t, 1, nil, "clip", "--tag", "v0.3.2", "--capture-github", base)
	var r release.CaptureReport
	cli(t, 1, &r, "clip", "--tag", "v0.3.3", "--capture-github", base)
	if r.Code != v.CatalogConflict || r.Written || r.ProductionReady {
		t.Fatal(r)
	}
}

func TestNativeProjectionCLI(t *testing.T) {
	const base = "../../testdata/clip-v0.3.3"
	work := t.TempDir()
	output := filepath.Join(work, "out")
	args := []string{"clip", "--tag", "v0.3.3", "--cutover", base, "--artifacts", base, "--stage-native", output}
	var r release.CutoverReport
	cli(t, 2, &r, args...)
	if r.Code != v.ProofMissing || r.Scope != "native_local_staging" || len(r.Prepared) != 0 || r.ProductionReady {
		t.Fatal(r)
	}
	for _, options := range [][]string{
		{"--stage-native="}, {"--notes", "x"}, {"--stage-native", base + "/out"},
		{"--previous-preview", base}, {"--previous-preview="},
		{"--report", filepath.Join(output, "file.json")}, {"--public-key", "untrusted"},
		{"--stage-native", work, "--artifacts", output}, {"--artifacts", output},
	} {
		cli(t, 3, nil, append(args, options...)...)
	}
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--stage-native", output)
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--cutover", base, "--stage-native", output, "--artifacts", base)
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--cutover", base, "--stage-native", output, "--github-snapshot", base+"/github.json")
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--notes", base+"/stable.json")
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--cutover", base, "--previous-preview", base)
	advance := []string{"clip", "--tag", "v0.4.0-rc.2", "--cutover", base, "--stage-native", output, "--artifacts", base, "--github-snapshot", base + "/github.json"}
	cli(t, 3, nil, append(advance, "--previous-preview=")...)
	cli(t, 3, nil, append(advance, "--previous-preview", work)...)
	cli(t, 3, nil, append(advance, "--previous-preview", base, "--report", base+"/report.json")...)
	var result release.CutoverReport
	cli(t, 2, &result, append(advance, "--previous-preview", base)...)
	if result.Previous != nil || result.Code != v.ProofMissing || len(result.Prepared) > 0 {
		t.Fatal(result)
	}
	if entries, err := os.ReadDir(work); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}

func TestBridgeCLI(t *testing.T) {
	const base = "../../testdata/clip-v0.3.3"
	var r release.BridgeReport
	cli(t, 2, &r, "clip", "--tag", "v0.3.3", "--bridge", base)
	if r.MetadataFiles != 53 || r.NativeMatched != 6 || r.Signed != 0 || r.Status != v.Pending || r.Code != v.ProofMissing || r.ProductionReady {
		t.Fatal(r)
	}
	var m clip.Report
	cli(t, 2, &m, "clip", "--tag", "v0.3.3", "--channel", base+"/stable.json", "--native-channel", base+"/native-stable.json", "--github-snapshot", base+"/github.json")
	if !m.ChannelValidated || m.NativeMatches != 6 || m.Code != v.ProofMissing || m.ProductionReady {
		t.Fatal(m)
	}
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--bridge", base)
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--bridge", base, "--channel", base+"/stable.json")
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--bridge", base, "--report", base+"/report.json")
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--native-channel", base+"/native-stable.json")
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--channel", base+"/stable.json", "--native-channel", base+"/native-stable.json")
}

func TestSingleClipFileCLI(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "DezirClip-v0.3.3-windows-x64-MyGo-setup.exe")
	args := []string{"clip", "--tag", "v0.3.3", "--target", "windows-amd64-setup", "--file", path}
	var r clip.DownloadReport
	cli(t, 2, &r, args...)
	if r.Status != v.Pending || r.Code != v.ProofMissing || r.Signed || r.Verified != nil || r.ProductionReady {
		t.Fatal(r)
	}
	if err := os.WriteFile(path, []byte("fake setup"), 0600); err != nil {
		t.Fatal(err)
	}
	cli(t, 1, &r, append(args, "--report", filepath.Join(dir, "download.json"))...)
	if r.Code != v.SizeMismatch || r.Status != v.Deny || r.Verified != nil || r.Expected == nil || r.Expected.Name != filepath.Base(path) {
		t.Fatal(r)
	}
	for _, extra := range [][]string{{"--report", path}, {"--public-key", "fake"}, {"--preview=false"}, {"--current", "v0.3.2"}, {"--bridge", dir}, {"--artifacts", dir}, {"--channel", path}, {"--native-channel", path}, {"--variant", "tauri"}, {"--github-snapshot", path}} {
		cli(t, 3, nil, append(args, extra...)...)
	}
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--file", path)
	cli(t, 3, nil, "clip", "--tag", "v0.4.0", "--file", path, "--target", "windows-amd64-setup")
	cli(t, 3, nil, "clip", "--tag", "v0.3.3", "--file", "")
	if b, err := os.ReadFile(path); err != nil || string(b) != "fake setup" {
		t.Fatal(err)
	}
}
