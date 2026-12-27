package main

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestProofCLI(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "menu-0.2.0")
	args := []string{"--evidence", dir, "--tag", "v0.2.0", "--revision", "e236e51394d55cd21008019a2e41eca96e3379ba"}
	var out bytes.Buffer
	check := func(argv []string, want int) {
		t.Helper()
		out.Reset()
		if got := run(t.Context(), argv, &out, io.Discard); got != want {
			t.Fatalf("exit %d, expected %d", got, want)
		}
	}
	check(args, 0)
	if !strings.Contains(out.String(), `"signedSubjects": 9`) {
		t.Fatal("summary")
	}
	check(append(args, "--artifacts", t.TempDir()), 2)
	check(nil, 3)
	check([]string{"--help"}, 0)
	args[5] = strings.Repeat("0", 40)
	check(args, 1)
	args[5] = "bad"
	check(args, 3)
}
