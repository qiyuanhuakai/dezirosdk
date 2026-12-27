package main

import (
	"path/filepath"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestRehearseCLI(t *testing.T) {
	d := filepath.Join(t.TempDir(), "demo")
	cli(t, 0, nil, "demo", "--out", d)
	store := filepath.Join(t.TempDir(), "store")
	args := []string{"rehearse", "--root", filepath.Join(d, "root.json"), "--policy", filepath.Join(d, "policy.json"),
		"--artifacts", filepath.Join(d, "samples"), "--bundle", filepath.Join(d, "first"), "--text-demo"}
	cli(t, 3, nil, args...)
	cli(t, 3, nil, append(args, "--store", store, "--expect", "123")...)
	cli(t, 3, nil, append(args, "--store", d, "--expect", "empty")...)
	cli(t, 3, nil, append(args, "--store", filepath.Join(d, "first", "store"), "--expect", "empty")...)
	cli(t, 3, nil, append(args, "--store", store, "--expect", "empty", "--report", filepath.Join(store, "head.json"))...)
	cli(t, 3, nil, append(args, "--store", store, "--expect", "empty", "--report", filepath.Join(d, "root.json"))...)
	first := append(args, "--store", store, "--expect", "empty")
	var r rehearsal.Report
	cli(t, 0, &r, first...)
	if !r.Changed || r.Matched != 1 || !v.ValidDigest(r.Revision) || r.ProductionReady {
		t.Fatal(r)
	}
	cli(t, 1, nil, first...)
	cli(t, 0, nil, append(args, "--store", store, "--expect", r.Revision)...)
}
