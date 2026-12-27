package trust_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

// Exercise the actual PE reader and the complete local rehearsal. The Git
// repository, author, tag, release metadata and signing keys are test-only.
// The program does nothing and is never executed.
func TestRehearsalTaggedBinary(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "test source")
	const id = "dezirocanvas"
	const tag = "v1.0.0"
	const target = "windows-amd64-portable"
	const module = v.ModulePrefix + id
	artifacts := filepath.Join(base, "inputs")
	releaseDir := filepath.Join(artifacts, tag)
	bundle := filepath.Join(base, "bundle")
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeJSON := func(path string, x any) {
		t.Helper()
		b, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		write(path, b)
	}
	write(filepath.Join(src, "go.mod"), []byte("module "+module+"\n\ngo 1.25.0\n"))
	program := filepath.Join(src, "cmd", "testprobe", "main.go")
	write(program, []byte("package main\nfunc main(){}\n"))
	run := func(tool string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), tool, args...)
		cmd.Dir = src
		for _, entry := range os.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			switch strings.ToUpper(key) {
			case "GH_TOKEN", "GITHUB_TOKEN", "GOFLAGS", "GOWORK", "GOARCH", "GOOS", "CGO_ENABLED", "GOPROXY":
				continue
			}
			if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
				continue
			}
			cmd.Env = append(cmd.Env, entry)
		}
		cmd.Env = append(cmd.Env, "CGO_ENABLED=0", "GOOS=windows", "GOARCH=amd64", "GOWORK=off", "GOPROXY=off", "GOFLAGS=",
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_TERMINAL_PROMPT=0",
			"GIT_AUTHOR_NAME=Kit Test", "GIT_AUTHOR_EMAIL=kit@example.invalid", "GIT_COMMITTER_NAME=Kit Test", "GIT_COMMITTER_EMAIL=kit@example.invalid")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v %s", tool, args[0], err, b)
		}
		return strings.TrimSpace(string(b))
	}
	run("git", "init", "-q", "--template=")
	run("git", "add", "go.mod", "cmd/testprobe/main.go")
	run("git", "commit", "-q", "-m", "Test fixture")
	run("git", "tag", tag)
	rev := run("git", "rev-parse", "HEAD")
	matrix := release.Matrix{Schema: 1, ID: id, Repo: v.Owner + id, Version: tag, Program: module + "/cmd/testprobe", Revision: rev,
		Targets: map[string]release.Package{target: {Name: "demo.zip", Entry: "demo.exe"}}}
	writeJSON(filepath.Join(releaseDir, "matrix.json"), matrix)
	configure := func() rehearsal.Request {
		t.Helper()
		exe := filepath.Join(base, "demo.exe")
		run("go", "build", "-trimpath", "-buildvcs=true", "-o", exe, "./cmd/testprobe")
		pe, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		item, err := z.Create("demo.exe")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = item.Write(pe); err != nil {
			t.Fatal(err)
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
		data := buf.Bytes()
		write(filepath.Join(releaseDir, "demo.zip"), data)
		published := time.Now().UTC()
		no := false
		info := v.PublicRelease{Tag: tag, Draft: &no, Preview: &no, Published: &published, Assets: []v.PublicAsset{
			{Name: "demo.zip", State: "uploaded", Size: int64(len(data)), Digest: "sha256:" + v.Digest(data)}}}
		writeJSON(filepath.Join(releaseDir, "github.json"), info)
		c, b := trust.TaggedFixture(t, data, rev)
		q := rehearsal.Request{Root: filepath.Join(base, "root.json"), Policy: filepath.Join(base, "policy.json"), Bundle: bundle,
			Store: filepath.Join(t.TempDir(), "private"), Artifacts: artifacts, Expect: rehearsal.Empty}
		write(q.Root, c.InitialRoot)
		writeJSON(q.Policy, c.Policy)
		for name, raw := range map[string][]byte{"timestamp.json": b.Timestamp, "snapshot.json": b.Snapshot, "targets.json": b.Targets, "catalog.json": b.Catalog} {
			write(filepath.Join(bundle, name), raw)
		}
		return q
	}
	q := configure()
	checkStagedBinary(t, q, rev)
	checkPortableTrial(t, q, v.OK)
	check := func(q rehearsal.Request, want v.Code) rehearsal.Report {
		t.Helper()
		r, err := rehearsal.Run(t.Context(), q)
		if err != nil || r.Code != want || r.Changed != (want == v.OK) || r.ProductionReady || r.TextDemo {
			t.Fatal(want, r, err)
		}
		return r
	}
	result := check(q, v.OK)
	if result.Matched != 1 || result.Objects != 5 {
		t.Fatal(result)
	}
	q.Expect = result.Revision
	check(q, v.Current)
	if err := os.Remove(filepath.Join(releaseDir, "demo.zip")); err != nil {
		t.Fatal(err)
	}
	check(q, v.ProofMissing)
	write(program, []byte("package main\nfunc main(){ println(1) }\n"))
	dirty := configure()
	checkPortableTrial(t, dirty, v.ProofMissing)
	check(dirty, v.ProofMissing)
	if _, err := os.Stat(filepath.Join(dirty.Store, "head.json")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
