//go:build windows || linux || darwin

package fsx

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestExclusiveMove(t *testing.T) {
	// Keep the whole path long on Windows without exceeding a Linux
	// filesystem's byte limit for one UTF-8 component.
	dir := filepath.Join(t.TempDir(), strings.Repeat("d", 110), strings.Repeat("文", 48), strings.Repeat("件", 48), strings.Repeat("x", 45))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []bool{true, false} {
		a, b := filepath.Join(dir, "甲"), filepath.Join(dir, "乙")
		for _, name := range []string{a, b} {
			var err error
			if folder {
				err = os.Mkdir(name, 0700)
			} else {
				err = os.WriteFile(name, []byte(name), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		oldA, err := os.Lstat(a)
		if err != nil {
			t.Fatal(err)
		}
		oldB, err := os.Lstat(b)
		if err != nil {
			t.Fatal(err)
		}
		if err := MoveNew(a, b); err == nil {
			t.Fatal("replaced existing destination")
		}
		if st, err := os.Lstat(a); err != nil || !os.SameFile(st, oldA) {
			t.Fatal("changed original", err)
		}
		if st, err := os.Lstat(b); err != nil || !os.SameFile(st, oldB) {
			t.Fatal("changed destination", err)
		}
		if err := os.Remove(b); err != nil {
			t.Fatal(err)
		}
		if err := MoveNew(a, b); err != nil {
			t.Fatal(err)
		}
		if st, err := os.Lstat(b); err != nil || !os.SameFile(st, oldA) {
			t.Fatal("changed identity", err)
		}
		if err := os.Remove(b); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPublishOneWinner(t *testing.T) {
	dir := t.TempDir()
	to := filepath.Join(dir, "winner")
	const n = 12
	successful := make(chan string, n)
	ready := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		from := filepath.Join(dir, string(rune('a'+i)))
		if err := os.WriteFile(from, []byte(from), 0600); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			<-ready
			if err := MoveNew(from, to); err == nil {
				successful <- from
				return
			}
			if data, err := os.ReadFile(from); err != nil || string(data) != from {
				t.Error("losing writer lost data", err)
			}
		})
	}
	close(ready)
	wg.Wait()
	close(successful)
	if len(successful) != 1 {
		t.Fatal("winners", len(successful))
	}
	if data, err := os.ReadFile(to); err != nil || string(data) != <-successful {
		t.Fatal("winner mismatch", err)
	}
}
