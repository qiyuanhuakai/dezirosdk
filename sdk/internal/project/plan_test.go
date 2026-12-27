package project

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestR07NoPartialProject(t *testing.T) {
	root := t.TempDir()
	dst := filepath.Join(root, "project with spaces")
	for _, preset := range []string{"desktop", "minimal", "hybrid"} {
		if _, err := Prepare(Options{ID: "dezirclip", Name: "DezirClip", Dest: dst, Preset: preset}); err == nil {
			t.Fatal("standalone CLI treated as a portable application", preset)
		}
	}
	for _, id := range []string{"con", "com1", "nul", "deziro", "deziro-ui", "A-", "../escaped", "-bad"} {
		if _, err := Create(context.Background(), Options{ID: id, Name: "示例", Dest: dst}, false); err == nil {
			t.Fatal(id)
		}
	}
	o := Options{ID: "demo", Name: "示例 $&", Dest: dst, Kit: root}
	for _, preset := range []string{"minimal", "desktop", "resident", "overlay", "workbench", "hybrid"} {
		o.Preset = preset
		p, err := Create(context.Background(), o, true)
		if err != nil || p.Project.Name != o.Name || len(p.Project.Targets) != 6 || p.Project.Preset != preset {
			t.Fatal(p, err)
		}
	}
	o.With = []string{"cli", "cli"}
	if _, err := Prepare(o); err == nil {
		t.Fatal("duplicate capability")
	}
	o.With = nil
	if _, err := Create(context.Background(), o, false); err == nil {
		t.Fatal("missing template")
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatal("leaked files", files, err)
	}
	if err := os.Mkdir(dst, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Prepare(o); err == nil {
		t.Fatal("existing destination")
	}
}
func TestMissingToolchain(t *testing.T) {
	t.Setenv("PATH", "")
	dir := t.TempDir()
	o := Options{ID: "example", Name: "Example", Dest: filepath.Join(dir, "missing")}
	if _, err := Create(context.Background(), o, false); err == nil {
		t.Fatal("missing Go")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal(err, entries)
	}
}

func TestR07CompileFailureIsAtomic(t *testing.T) {
	kit := os.Getenv("DZ_KIT")
	if kit == "" {
		t.Skip("run node verify.mjs with the complete kit")
	}
	fake := t.TempDir()
	for _, dir := range []string{"starter", "sdk"} {
		if err := os.CopyFS(filepath.Join(fake, dir), os.DirFS(filepath.Join(kit, dir))); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(fake, "starter", "workspace.go")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, []byte("\nvar badColor int = \"not a number\"\n")...)
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	opts := Options{ID: "demobroken", Name: "Broken", Kit: fake, Dest: filepath.Join(dir, "nonexistent")}
	if _, err := Create(t.Context(), opts, false); err == nil {
		t.Fatal("broken template accepted")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("left partial artifacts", err, entries)
	}
}
