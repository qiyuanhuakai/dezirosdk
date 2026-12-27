package packaging

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

func command(ctx context.Context, dir string, env []string, name string, args ...string) (string, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	for _, pair := range c.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		switch strings.ToUpper(key) {
		case "GITHUB_TOKEN", "GH_TOKEN", "GOFLAGS", "GOWORK", "GOOS", "GOARCH", "CGO_ENABLED", "GOAMD64", "GOARM64", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES":
			continue
		}
		c.Env = append(c.Env, pair)
	}
	c.Env = append(c.Env, env...)
	out, err := c.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// Do not forward Git remotes, authenticated module URLs, or arbitrary
		// tool output into reports.
		return "", fmt.Errorf("%s %s failed: %w", name, args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

func cleanRevision(ctx context.Context, dir, tag string) (string, error) {
	git := func(args ...string) (string, error) {
		return command(ctx, dir, []string{"GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0"}, "git", append([]string{"-c", "core.fsmonitor=false"}, args...)...)
	}
	root, err := git("rev-parse", "--show-prefix")
	if err != nil || root != "" {
		return "", errors.New("candidate requires an independent Git project root")
	}
	head, err := git("rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	rev, err := hex.DecodeString(head)
	if err != nil || len(rev) != 20 {
		return "", errors.New("expected a full Git revision")
	}
	tagged, err := git("rev-parse", "--verify", "refs/tags/"+tag+"^{commit}")
	if err != nil || head != tagged {
		return "", errors.New("candidate requires the matching Git tag at HEAD")
	}
	status, err := git("status", "--porcelain=v1", "--untracked-files=normal")
	if err != nil {
		return "", err
	}
	if status != "" {
		return "", errors.New("candidate requires a clean source tree and output outside tracked inputs")
	}
	return head, nil
}

// Build writes only to a fresh sibling staging directory. It invokes the
// compiler, never the compiled programs, and approves no distribution.
func Build(ctx context.Context, o Options) (Report, error) {
	if err := ctx.Err(); err != nil {
		return Report{}, err
	}
	r, err := plan(o)
	if err != nil || o.DryRun {
		return r, err
	}
	project, err := filepath.Abs(o.Project)
	if err != nil {
		return Report{}, err
	}
	// Use the same physical project path for Go's cwd and explicit GOWORK.
	project, err = filepath.EvalSymlinks(project)
	if err != nil {
		return Report{}, err
	}
	out, err := filepath.Abs(o.Out)
	if err != nil {
		return Report{}, err
	}
	candidate := r.Profile == "candidate"
	work := "off"
	if candidate {
		r.Revision, err = cleanRevision(ctx, project, r.Version)
		if err != nil {
			return Report{}, err
		}
	} else {
		path := filepath.Join(project, "go.work")
		if s, err := os.Lstat(path); err == nil && s.Mode().IsRegular() {
			work = path
		} else if !os.IsNotExist(err) {
			return Report{}, errors.New("invalid local workspace file")
		}
	}
	env := []string{"GOFLAGS=", "GOWORK=" + work, "CGO_ENABLED=0"}
	r.Go, err = command(ctx, project, env, "go", "env", "GOVERSION")
	if err != nil {
		return Report{}, err
	}
	err = fsx.FreshDir(out, func(stage string) error {
		var sums bytes.Buffer
		matrix := release.Matrix{Schema: 1, ID: r.ID, Repo: strings.TrimPrefix(r.Program, "github.com/"), Version: r.Version, Program: r.Program, Revision: r.Revision, Targets: map[string]release.Package{}}
		identity := v.Release{Schema: 1, ID: r.ID, Version: r.Version, Expires: time.Unix(1, 0), Targets: map[string]v.Asset{}}
		for _, pkg := range r.Targets {
			if err := ctx.Err(); err != nil {
				return err
			}
			osarch := strings.Split(pkg.Target, "-")
			filename := filepath.Join(stage, pkg.Entry)
			flags := "-s -w"
			if osarch[0] == "windows" {
				flags += " -H=windowsgui"
			}
			target := append(env, "GOOS="+osarch[0], "GOARCH="+osarch[1])
			if _, err := command(ctx, project, target, "go", "build", "-mod=readonly", "-trimpath", "-buildvcs="+strconv.FormatBool(candidate), "-ldflags", flags, "-o", filename, "."); err != nil {
				return fmt.Errorf("%s: %w", pkg.Target, err)
			}
			archivePath := filepath.Join(stage, pkg.Name)
			if err := archive(ctx, filename, archivePath, pkg.Entry); err != nil {
				return err
			}
			if err := os.Remove(filename); err != nil {
				return err
			}
			ev, err := artifact.Inspect(ctx, archivePath, pkg.Target)
			if err != nil {
				return err
			}
			b := ev.Binary
			if b.Entry != pkg.Entry || b.Module != r.Program || b.Program != r.Program || ev.Entries != 1 ||
				candidate && (b.Version != r.Version || b.Revision != r.Revision || b.Modified == nil || *b.Modified) {
				return fmt.Errorf("%s: binary identity differs from the selected project and revision", pkg.Target)
			}
			identity.Targets[pkg.Target] = ev.Asset
			matrix.Targets[pkg.Target] = release.Package{Name: pkg.Name, Entry: pkg.Entry}
			r.Archives = append(r.Archives, ev)
			fmt.Fprintf(&sums, "%s  %s\n", ev.Asset.SHA256, ev.Asset.Name)
		}
		if err := identity.Validate(); err != nil {
			return err
		}
		if _, err := v.ParseChecksums(sums.Bytes()); err != nil {
			return err
		}
		again, err := plan(o)
		if err != nil || again.ConfigDigest != r.ConfigDigest || again.ModuleDigest != r.ModuleDigest {
			return errors.New("project configuration changed during the build")
		}
		writeJSON := func(name string, value any) error {
			block, err := json.MarshalIndent(value, "", "  ")
			if err != nil {
				return err
			}
			return fsx.Write(filepath.Join(stage, name), append(block, '\n'), 0644)
		}
		if candidate {
			final, err := cleanRevision(ctx, project, r.Version)
			if err != nil || final != r.Revision {
				return errors.New("source tree changed during the candidate build")
			}
			// The site audit supports only registered Deziro repositories.
			if matrix.Repo == v.Owner+r.ID {
				if err := writeJSON("matrix.json", matrix); err != nil {
					return err
				}
				r.Matrix = true
			}
		}
		if err := fsx.Write(filepath.Join(stage, "SHA256SUMS.txt"), sums.Bytes(), 0644); err != nil {
			return err
		}
		if err := writeJSON("build.json", r); err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		return Report{}, err
	}
	return r, nil
}
