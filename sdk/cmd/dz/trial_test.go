package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/trial"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestTrialCLI(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "input"), filepath.Join(dir, "output")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := []string{"trial", "--tag", "v0.2.0", "--id", "sample", "--current", "v0.1.0", "--artifacts", src, "--out"}
	cli(t, 3, nil, "trial")
	cli(t, 3, nil, append(cmd, src)...)
	cli(t, 3, nil, append(cmd, dir)...)
	cli(t, 3, nil, append(cmd, filepath.Join(src, "nested"))...)
	var r trial.Report
	cli(t, 2, &r, append(cmd, dst)...)
	if r.Status != v.Pending || r.Code != v.ProofMissing || r.ProductionReady || r.Installed {
		t.Fatal(r)
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
