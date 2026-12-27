package project

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"
)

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
