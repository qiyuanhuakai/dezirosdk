package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestKitModesAndReproducibleZip(t *testing.T) {
	root := t.TempDir()
	in := filepath.Join(root, "source")
	files := map[string]fs.FileMode{
		"README.md": 0644, "sdk/x.go": 0644, "docs/dz": 0644,
		"bin/dz": 0755, "bin/dzfeed": 0755, "bin/dzproof": 0755,
		"bin/DeziroStarter": 0755, "bin/DeziroWorkbench": 0755, "bin/dz.exe": 0755,
		"bin/notes.txt": 0644,
	}
	for name := range files {
		path := filepath.Join(in, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var first []byte
	for _, file := range []string{"a.zip", "b.zip"} {
		path := filepath.Join(root, file)
		if err := pack(in, path); err != nil {
			t.Fatal(err)
		}
		if err := pack(in, path); err == nil {
			t.Fatal("overwrote an existing archive")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if first != nil && !bytes.Equal(data, first) {
			t.Fatal("archive changed between runs")
		}
		first = data
		dst := filepath.Join(root, file+".out")
		if err := unpack(path, dst); err != nil {
			t.Fatal(err)
		}
		if err := unpack(path, dst); err == nil {
			t.Fatal("reused extraction directory")
		}
		for name, mode := range files {
			p := filepath.Join(dst, name)
			b, err := os.ReadFile(p)
			if err != nil || string(b) != name {
				t.Fatal(name, err)
			}
			if runtime.GOOS != "windows" {
				st, err := os.Stat(p)
				if err != nil || st.Mode().Perm() != mode&0700 {
					t.Fatal(name, st, err)
				}
			}
		}
	}
}

func TestUnpackRejectsWrongModesAndNames(t *testing.T) {
	for _, entry := range []struct {
		name string
		perm fs.FileMode
	}{
		{prefix + "bin/dz", 0644}, {prefix + "bin/DeziroStarter", 0644}, {prefix + "bin/unknown", 0755},
		{prefix + "sdk/a.go", 0755}, {prefix + "docs/invalid", os.ModeSymlink | 0644},
		{prefix + "../outside", 0644}, {"unknown/a", 0644}, {prefix + "bad:stream", 0644},
	} {
		root := t.TempDir()
		path := filepath.Join(root, "input.zip")
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		z := zip.NewWriter(f)
		header := &zip.FileHeader{Name: entry.name}
		header.SetMode(entry.perm)
		if _, err := z.CreateHeader(header); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if err := unpack(path, filepath.Join(root, "out")); err == nil {
			t.Fatal(entry)
		}
		if _, err := os.Lstat(filepath.Join(root, "outside")); !os.IsNotExist(err) {
			t.Fatal("escaped extraction root", err)
		}
	}
}
