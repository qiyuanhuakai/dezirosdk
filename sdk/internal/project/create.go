package project

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/site"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

//go:embed templates
var templates embed.FS

// Create performs all checks in a private sibling, with no writes to an existing project.
func Create(ctx context.Context, o Options, dry bool) (Plan, error) {
	plan, err := Prepare(o)
	if err != nil {
		return Plan{}, err
	}
	plan.DryRun = dry
	if dry {
		return plan, nil
	}
	if _, err := exec.LookPath("go"); err != nil {
		return Plan{}, errors.New("Go toolchain unavailable")
	}
	err = fsx.FreshDir(plan.Destination, func(tmp string) error { return plan.populate(ctx, tmp) })
	return plan, err
}

func (p Plan) populate(ctx context.Context, tmp string) error {
	root := filepath.Join(p.Kit, "starter")
	write := func(rel string, b []byte) error {
		dst := filepath.Join(tmp, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0644)
	}
	writeJSON := func(rel string, v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return err
		}
		return write(rel, append(b, '\n'))
	}
	spec := p.Project
	guide, err := p.guide()
	if err != nil {
		return err
	}
	if err := write("README.md", guide); err != nil {
		return err
	}
	// Preserve the template notice without assigning a license to the
	// user's own application code or claiming its root LICENSE file.
	notice, err := fsx.Read(filepath.Join(p.Kit, "sdk", "LICENSE"), verify.Limit)
	if err != nil || !bytes.Contains(notice, []byte("SPDX-License-Identifier: LicenseRef-MITNC-1.0")) {
		return errors.New("missing or invalid Deziro Native Kit license")
	}
	if err := write("LICENSE-Deziro-Native-Kit.txt", notice); err != nil {
		return err
	}
	if err := writeJSON("deziro.project.json", spec); err != nil {
		return err
	}
	if spec.Policy != "disabled" {
		registration := site.Product{ID: spec.ID, Name: spec.Name, Repo: spec.Repo, State: "pending", Policy: spec.Policy, Targets: spec.Targets, Preset: spec.Preset, Docs: spec.Docs}
		if err := writeJSON("packaging/site-product.json", registration); err != nil {
			return err
		}
	}
	if err := writeJSON("packaging/targets.json", spec.Targets); err != nil {
		return err
	}
	files := []string{"go.mod", "go.sum", ".gitignore", ".github/workflows/check.yml"}
	extra := []string{}
	if spec.Preset == "minimal" {
		extra = append(extra, "main.go", "main_test.go")
	} else {
		files = append(files, "product.go", "main.go", "host.go", "view.go", "view_test.go", "workspace.go", "strings.go",
			"internal/app/app.go", "internal/app/flow.go", "internal/app/app_test.go", "internal/app/settings.go",
			"internal/app/preferences.go", "internal/app/preferences_test.go")
	}
	if slices.Contains(spec.Capabilities, "cli") {
		extra = append(extra, "info.go")
	}
	for _, feature := range []string{"resident", "overlay", "workbench", "hybrid"} {
		if slices.Contains(spec.Capabilities, feature) {
			extra = append(extra, feature+".go", feature+"_test.go")
			if feature == "hybrid" {
				extra = append(extra, "internal/hostlink/link.go", "internal/hostlink/link_test.go", "internal/hostlink/child_windows.go")
			}
		}
	}
	for _, name := range extra {
		b, err := templates.ReadFile("templates/" + name + ".tmpl")
		if err != nil {
			return err
		}
		b, err = rewriteImports(name, b, spec.Module)
		if err != nil {
			return err
		}
		if err := write(name, b); err != nil {
			return err
		}
	}
	for _, rel := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, err := fsx.Read(filepath.Join(root, rel), verify.Limit)
		if err != nil {
			return err
		}
		switch {
		case rel == "go.mod":
			b, err = p.module(b)
		case strings.HasSuffix(rel, ".go"):
			b, err = rewriteImports(rel, b, spec.Module)
		case rel == ".github/workflows/check.yml" && p.DependencyMode == "workspace":
			rel = "packaging/check.yml.example"
		}
		if err != nil {
			return err
		}
		if err := write(rel, b); err != nil {
			return err
		}
	}
	work := "off"
	if p.DependencyMode == "workspace" {
		// Go compares the module root to its working directory. Resolve both
		// paths before computing the replacement (e.g. /var on macOS).
		logical := tmp
		tmp, err = filepath.EvalSymlinks(tmp)
		if err != nil {
			return err
		}
		sdk, err := filepath.EvalSymlinks(filepath.Join(p.Kit, "sdk"))
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(sdk, "go.mod")); err != nil {
			return errors.New("missing SDK module")
		}
		rel, err := filepath.Rel(tmp, sdk)
		if err != nil {
			rel = sdk
		} else if logical != tmp {
			// A shell can retain the logical PWD. Prefer a relative path
			// only if it selects the same module from both locations.
			fromLink, err := filepath.EvalSymlinks(filepath.Join(logical, rel))
			if err != nil || fromLink != sdk {
				rel = sdk
			}
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasPrefix(rel, ".") && !filepath.IsAbs(rel) {
			rel = "./" + rel
		}
		work = filepath.Join(tmp, "go.work")
		if err := write("go.work", []byte("go 1.27.5\n\nuse .\n\nreplace "+SDK+" => "+strconv.Quote(rel)+"\n")); err != nil {
			return err
		}
	}
	goCmd := func(args ...string) error {
		c := exec.CommandContext(ctx, "go", args...)
		c.Dir = tmp
		c.Env = append(c.Environ(), "GOWORK="+work)
		var stderr bytes.Buffer
		c.Stderr = &stderr
		if err := c.Run(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("go %s failed: %s", args[0], strings.TrimSpace(stderr.String()))
		}
		return nil
	}
	if p.DependencyMode != "workspace" {
		if err := goCmd("mod", "tidy"); err != nil {
			return err
		}
	}
	if err := goCmd("list", "-deps", "-test", "./..."); err != nil {
		return err
	}
	// go list resolves modules but doesn't type-check a selected UI adapter.
	// Compile the application and its tests without executing generated code.
	probe := filepath.Join(tmp, ".dz-build-check.exe")
	if err := goCmd("test", "-c", "-o", probe, "."); err != nil {
		return err
	}
	if err := os.Remove(probe); err != nil {
		return err
	}
	return ctx.Err()
}

func (p Plan) module(raw []byte) ([]byte, error) {
	m, err := modfile.Parse("go.mod", raw, nil)
	if err != nil {
		return nil, err
	}
	if err = m.AddModuleStmt(p.Project.Module); err != nil {
		return nil, err
	}
	if err = m.DropReplace(SDK, ""); err != nil {
		return nil, err
	}
	if p.DependencyMode == "none" {
		err = m.DropRequire(SDK)
	} else {
		err = m.AddRequire(SDK, p.Project.SDKVersion)
	}
	if err != nil {
		return nil, err
	}
	m.Cleanup()
	return m.Format()
}

// Rewrite import nodes only. User strings are never interpolated into Go code.
func rewriteImports(name string, raw []byte, module string) ([]byte, error) {
	const prefix = "example.org/deziro-starter/"
	fs := token.NewFileSet()
	f, err := parser.ParseFile(fs, name, raw, parser.ParseComments)
	if err != nil {
		return nil, err
	}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			return nil, err
		}
		if suffix, ok := strings.CutPrefix(path, prefix); ok {
			imp.Path.Value = strconv.Quote(module + "/" + suffix)
		}
	}
	var b bytes.Buffer
	if err := format.Node(&b, fs, f); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
