package project

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"
)

func TestWorkspaceThroughLinkedParent(t *testing.T) {
	kit := os.Getenv("DZ_KIT")
	if kit == "" {
		t.Skip("run node verify.mjs to test the complete kit")
	}
	root := t.TempDir()
	real := filepath.Join(root, "private", "projects", "nested")
	if err := os.MkdirAll(real, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked projects")
	if err := os.Symlink(real, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("directory symlinks unavailable: %v", err)
		}
		t.Fatal(err)
	}
	// The link and its target have different depths. The SDK replacement
	// must still work after the staging directory is published.
	t.Setenv("GOWORK", "off")
	opts := Options{ID: "linktest", Name: "Link Test", Owner: "example-team", Kit: kit, Dest: filepath.Join(link, "项目")}
	p, err := Create(t.Context(), opts, false)
	if err != nil || p.Destination != opts.Dest || p.DependencyMode != "workspace" {
		t.Fatal("create through alias", err, p.Destination, p.DependencyMode)
	}
	project := filepath.Join(real, "项目")
	data, err := os.ReadFile(filepath.Join(project, "go.work"))
	if err != nil {
		t.Fatal(err)
	}
	w, err := modfile.ParseWork("go.work", data, nil)
	if err != nil || len(w.Replace) != 1 || w.Replace[0].Old.Path != SDK {
		t.Fatal("invalid workspace", err, string(data))
	}
	want, err := os.Stat(filepath.Join(kit, "sdk", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{project, opts.Dest} {
		sdk := filepath.FromSlash(w.Replace[0].New.Path)
		if !filepath.IsAbs(sdk) {
			sdk = filepath.Join(dir, sdk)
		}
		got, err := os.Stat(filepath.Join(sdk, "go.mod"))
		if err != nil || !os.SameFile(got, want) {
			t.Fatal("wrong SDK replacement from", dir, err)
		}
		cmd := exec.CommandContext(t.Context(), "go", "list", "-deps", "-test", "./...")
		cmd.Dir = dir
		cmd.Env = append(cmd.Environ(), "GOWORK=")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatal("go list from", dir, err, string(out))
		}
	}
}

// Exercise module mode through Go's real file proxy protocol without pushing
// a tag or adding a fixture to the user's module cache.
func TestS07ModuleMode(t *testing.T) {
	kit := os.Getenv("DZ_KIT")
	if kit == "" {
		t.Skip("run node verify.mjs to test the complete kit")
	}
	const version = "v0.2.0-fixture"
	tmp := t.TempDir()
	goRun := func(cwd string, args ...string) string {
		t.Helper()
		c := exec.CommandContext(t.Context(), "go", args...)
		c.Dir = cwd
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("go %s: %v\n%s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	cache := goRun(kit, "env", "GOMODCACHE")
	proxy := filepath.Join(tmp, "local proxy")
	dir := filepath.Join(proxy, SDK, "@v")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(kit, "sdk")
	raw, err := os.ReadFile(filepath.Join(path, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		version + ".mod":  string(raw),
		version + ".info": `{"Version":"` + version + `","Time":"2026-01-01T00:00:00Z"}`,
		"list":            version + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	z, err := os.Create(filepath.Join(dir, version+".zip"))
	if err != nil {
		t.Fatal(err)
	}
	e := modzip.CreateFromDir(z, module.Version{Path: SDK, Version: version}, path)
	if err = z.Close(); err != nil || e != nil {
		t.Fatal(err, e)
	}
	toURL := func(p string) string {
		p = filepath.ToSlash(p)
		if !strings.HasPrefix(p, "/") {
			p = "/" + p
		}
		return (&url.URL{Scheme: "file", Path: p}).String()
	}
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", toURL(proxy)+","+toURL(filepath.Join(cache, "cache", "download")))
	t.Setenv("GONOPROXY", "none")
	t.Setenv("GONOSUMDB", SDK)
	t.Setenv("GOMODCACHE", filepath.Join(tmp, "isolated cache"))
	t.Setenv("GOFLAGS", "-modcacherw")
	dst := filepath.Join(tmp, "module consumer")
	opts := Options{ID: "demomodule", Name: "Module test", SDKVersion: version, Kit: kit, Dest: dst}
	plan, err := Create(t.Context(), opts, false)
	if err != nil || plan.DependencyMode != "module" || plan.CI != "enabled" {
		t.Fatal(err, plan)
	}
	for _, name := range []string{"local-sdk", "go.work", ".git"} {
		if _, err := os.Lstat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Fatal("unexpected", name)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, ".github", "workflows", "check.yml")); err != nil {
		t.Fatal(err)
	}
	gomod, err := os.ReadFile(filepath.Join(dst, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := modfile.Parse("go.mod", gomod, nil)
	if err != nil || len(m.Replace) != 0 {
		t.Fatal(err, string(gomod))
	}
	var info struct {
		Path, Version string
		Replace       *struct{}
	}
	if err := json.Unmarshal([]byte(goRun(dst, "list", "-mod=readonly", "-m", "-json", SDK)), &info); err != nil || info.Replace != nil || info.Version != version || info.Path != SDK {
		t.Fatal(err, info)
	}
	goRun(dst, "mod", "verify")
	goRun(dst, "test", "-mod=readonly", "./...")
	opts.Dest = filepath.Join(tmp, "missing version")
	opts.SDKVersion = "v0.2.0-missing"
	if _, err := Create(t.Context(), opts, false); err == nil {
		t.Fatal("unavailable version accepted")
	}
	if _, err := os.Lstat(opts.Dest); !os.IsNotExist(err) {
		t.Fatal("partial project")
	}
}
