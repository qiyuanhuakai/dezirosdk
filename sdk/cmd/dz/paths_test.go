package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProtectReport(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "source.json")
	put(t, file, []byte("fixture"))
	if protectReport(file, file) == nil ||
		protectReport(filepath.Join(dir, "updates", "v1", "new.json"), filepath.Join(dir, "updates")) == nil ||
		protectReport(filepath.Join(dir, "build", "verification.json"), filepath.Join(dir, "updates")) != nil {
		t.Fatal("input/output isolation")
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(dir, alias); err != nil {
		t.Log("symlinks unavailable")
		return
	}
	if protectReport(filepath.Join(alias, "source.json"), file) == nil {
		t.Fatal("aliased input")
	}
}

func TestReportCannotOverwriteInput(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "catalog.json")
	put(t, file, []byte("[]"))
	cli(t, 3, nil, "verify", "--catalog", file, "--id", "example", "--public-key", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", "--report", file)
	if b, err := os.ReadFile(file); err != nil || string(b) != "[]" {
		t.Fatal("catalog overwritten", err)
	}
}
