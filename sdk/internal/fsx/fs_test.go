package fsx

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBoundedCommit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "folder", "file")
	for _, body := range []string{"before", "after"} {
		if err := Write(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		b, err := Read(path, int64(len(body)))
		if err != nil || string(b) != body {
			t.Fatal(string(b), err)
		}
		if b, err := Read(path, int64(len(body)-1)); b != nil || !errors.Is(err, ErrTooLarge) {
			t.Fatal(err)
		}
	}
	if _, err := Read(dir, 1000); err == nil {
		t.Fatal("directory read")
	}
	if err := Write(filepath.Dir(path), []byte("bad"), 0600); err == nil {
		t.Fatal("replaced directory")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err == nil {
		if _, err := Read(link, 100); err == nil {
			t.Fatal("read symlink")
		}
	}
}
func TestExclusiveAndIdempotent(t *testing.T) {
	name := filepath.Join(t.TempDir(), "lock")
	unlock, err := Lock(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Lock(name); !errors.Is(err, os.ErrExist) {
		t.Fatal("multiple owners", err)
	}
	unlock()
	finish, err := Lock(name)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	if _, err := Lock(name); !errors.Is(err, os.ErrExist) {
		t.Fatal("old owner released newer lock")
	}
	finish()
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
func TestFreshDir(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "output")
	want := errors.New("build interrupted")
	if err := FreshDir(name, func(tmp string) error {
		if err := Write(filepath.Join(tmp, "incomplete"), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
		return want
	}); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	build := func(tmp string) error { return Write(filepath.Join(tmp, "result"), []byte("new"), 0600) }
	if err := FreshDir(name, func(tmp string) error {
		if err := FreshDir(name, build); !errors.Is(err, os.ErrExist) {
			t.Fatal("second writer", err)
		}
		return build(tmp)
	}); err != nil {
		t.Fatal(err)
	}
	if err := FreshDir(name, build); err == nil {
		t.Fatal("overwrote existing output")
	}
	if b, err := Read(filepath.Join(name, "result"), 3); err != nil || string(b) != "new" {
		t.Fatal(err)
	}
	appeared := filepath.Join(dir, "appeared")
	if err := FreshDir(appeared, func(string) error { return os.Mkdir(appeared, 0700) }); err == nil {
		t.Fatal("adopted existing dir")
	}
	if info, err := os.Lstat(appeared); err != nil || !info.IsDir() {
		t.Fatal(err)
	}
}
