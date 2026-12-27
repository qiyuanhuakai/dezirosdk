package packaging

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/project"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func write(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func writeSpec(t *testing.T, path string, p project.Project) {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(path, "deziro.project.json"), b)
}
func sample(t *testing.T) (Options, project.Project) {
	t.Helper()
	src := t.TempDir()
	o := Options{Project: src, Out: filepath.Join(t.TempDir(), "portable 输出")}
	p, err := project.Prepare(project.Options{ID: "deziro-pack-test", Name: "测试", Preset: "minimal", Dest: o.Out, Kit: src})
	if err != nil {
		t.Fatal(err)
	}
	writeSpec(t, src, p.Project)
	write(t, filepath.Join(src, "go.mod"), []byte("module "+p.Project.Module+"\n\ngo 1.25.0\n"))
	write(t, filepath.Join(src, "main.go"), []byte("package main\nfunc main(){}\n"))
	return o, p.Project
}

func TestPortableOnly(t *testing.T) {
	o, p := sample(t)
	o.DryRun = true
	p.ID, p.Name, p.Version = "dezirclip", "DezirClip", "0.4.0"
	p.Repo, p.InstallID, p.Module = v.Owner+p.ID, "moe.qiyuaner."+p.ID, v.ModulePrefix+p.ID
	writeSpec(t, o.Project, p)
	write(t, filepath.Join(o.Project, "go.mod"), []byte("module "+p.Module+"\n\ngo 1.25.0\n"))
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("DezirClip desktop using dzc package identity")
	}
}

func TestPlanRejectsProjectDrift(t *testing.T) {
	o, p := sample(t)
	o.DryRun = true
	base, err := Build(t.Context(), o)
	if err != nil || len(base.Targets) != 6 || !base.DryRun || base.ProductionReady || len(base.Archives) > 0 {
		t.Fatal(base, err)
	}
	for _, edit := range []func(*project.Project){
		func(p *project.Project) { p.ID = "con" }, func(p *project.Project) { p.Module += "/other" },
		func(p *project.Project) { p.Repo = "wrong" }, func(p *project.Project) { p.Version = "v0.1.0" },
		func(p *project.Project) { p.PublicKey = "private-value" }, func(p *project.Project) { p.InstallID = "other" },
		func(p *project.Project) { p.Preset = "unknown" }, func(p *project.Project) { p.Targets = p.Targets[:0] },
		func(p *project.Project) { p.Targets = []string{"linux-amd64-setup"} },
		func(p *project.Project) { p.Targets = []string{p.Targets[0], p.Targets[0]} },
		func(p *project.Project) { p.Kind = "setup" }, func(p *project.Project) { p.Policy = "portable-v1" },
	} {
		bad := p
		edit(&bad)
		writeSpec(t, o.Project, bad)
		if _, err := Build(t.Context(), o); err == nil {
			t.Fatal("invalid input", bad)
		}
	}
	writeSpec(t, o.Project, p)
	o.Targets = []string{"windows-amd64-portable", "windows-amd64-portable"}
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("duplicate target")
	}
	o.Targets = []string{"linux-arm64-setup"}
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("wrong target")
	}
	o.Targets = nil
	o.Profile = "release"
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("unsupported profile")
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal("dry run wrote files")
	}
}

func TestDevelopmentPackWithLinkedWorkspace(t *testing.T) {
	o, _ := sample(t)
	write(t, filepath.Join(o.Project, "go.work"), []byte("go 1.25.0\n\nuse .\n"))
	alias := filepath.Join(t.TempDir(), "project alias")
	if err := os.Symlink(o.Project, alias); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	o.Project = alias
	o.Targets = []string{"linux-amd64-portable"}
	r, err := Build(t.Context(), o)
	if err != nil || len(r.Archives) != 1 || r.ProductionReady || r.Matrix {
		t.Fatal("package through alias", err, r)
	}
}

func TestDevelopmentArchivesAndFailure(t *testing.T) {
	o, _ := sample(t)
	o.Targets = []string{"linux-arm64-portable", "windows-amd64-portable"}
	r, err := Build(t.Context(), o)
	if err != nil || len(r.Archives) != 2 || len(r.Omitted) != 4 || r.ProductionReady || r.Matrix {
		t.Fatal(r, err)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "matrix.json")); !os.IsNotExist(err) {
		t.Fatal("dev matrix")
	}
	b, err := os.ReadFile(filepath.Join(o.Out, "build.json"))
	if err != nil || strings.Contains(string(b), o.Project) || strings.Contains(string(b), o.Out) {
		t.Fatal(err)
	}
	var disk Report
	if json.Unmarshal(b, &disk) != nil || !reflect.DeepEqual(r, disk) {
		t.Fatal("build report drift")
	}
	b, err = os.ReadFile(filepath.Join(o.Out, "SHA256SUMS.txt"))
	sums, parseErr := v.ParseChecksums(b)
	if err != nil || parseErr != nil || len(sums) != 2 {
		t.Fatal(err, parseErr)
	}
	for _, e := range r.Archives {
		if sums[e.Asset.Name] != e.Asset.SHA256 || e.Binary.Module != r.Program || e.Binary.Program != r.Program || e.Entries != 1 {
			t.Fatal(e)
		}
	}
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("replaced existing target")
	}
	o.Out += "-new"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Build(ctx, o); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	o.Profile = "candidate"
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("build without Git identity")
	}
	o.Profile = "dev"
	write(t, filepath.Join(o.Project, "main.go"), []byte("not valid Go"))
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("build error not reported")
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal("partial output", err)
	}
}
func TestArchiveMetadataIsReproducible(t *testing.T) {
	root := t.TempDir()
	entry := "program"
	src := filepath.Join(root, entry)
	body := []byte("portable test")
	write(t, src, body)
	for _, suffix := range []string{".zip", ".tar.gz"} {
		var previous []byte
		for _, base := range []string{"a", "b"} {
			dst := filepath.Join(root, base+suffix)
			if err := archive(t.Context(), src, dst, entry); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(dst)
			if err != nil || previous != nil && !bytes.Equal(previous, b) {
				t.Fatal(err, "unstable output")
			}
			previous = b
		}
		if suffix == ".zip" {
			z, err := zip.NewReader(bytes.NewReader(previous), int64(len(previous)))
			if err != nil || len(z.File) != 1 || z.File[0].Mode().Perm() != 0755 || z.File[0].Name != entry {
				t.Fatal(err)
			}
		} else {
			gz, err := gzip.NewReader(bytes.NewReader(previous))
			if err != nil {
				t.Fatal(err)
			}
			tr := tar.NewReader(gz)
			h, err := tr.Next()
			if err != nil || h.Mode != 0755 || h.Name != entry {
				t.Fatal(err)
			}
			data, err := io.ReadAll(tr)
			if err != nil || !bytes.Equal(data, body) {
				t.Fatal(err)
			}
			if err := gz.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
