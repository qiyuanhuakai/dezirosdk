package fsx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestScratchCannotReopen(t *testing.T) {
	f, err := Scratch()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString("archive"); err != nil {
		t.Fatal(err)
	}
	name := f.Name()
	if again, err := os.Open(name); err == nil {
		again.Close()
		t.Fatal("reopened private spool")
	}
	b := make([]byte, 3)
	if _, err := f.ReadAt(b, 1); err != nil || string(b) != "rch" {
		t.Fatal(string(b), err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(name); !os.IsNotExist(err) {
		t.Fatal("spool survived Close", err)
	}
}

func TestScratchCrash(t *testing.T) {
	if os.Getenv("DZ_TEST_CRASH_SPOOL") == "yes" {
		f, err := Scratch()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("sample"); err != nil {
			t.Fatal(err)
		}
		_, _ = os.Stdout.WriteString(filepath.Base(f.Name()))
		os.Exit(0)
	}
	tmp := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestScratchCrash$")
	cmd.Env = append(os.Environ(), "TMP="+tmp, "TEMP="+tmp, "TMPDIR="+tmp, "DZ_TEST_CRASH_SPOOL=yes")
	got, err := cmd.Output()
	if err != nil || !strings.HasPrefix(string(got), "dz-read-") {
		t.Fatal(string(got), err)
	}
	if _, err := os.Lstat(filepath.Join(tmp, string(got))); !os.IsNotExist(err) {
		t.Fatal("spool survived process exit", err)
	}
}
