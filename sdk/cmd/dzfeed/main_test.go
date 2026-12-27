package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestR08CandidateCLI(t *testing.T) {
	dir := t.TempDir()
	seed := filepath.Join(dir, "key.seed")
	file := filepath.Join(dir, "demo.exe")
	var out bytes.Buffer
	runCLI := func(want bool, args ...string) string {
		t.Helper()
		out.Reset()
		err := run(t.Context(), args, &out, io.Discard)
		if (err == nil) != want {
			t.Fatal(args, err)
		}
		return strings.TrimSpace(out.String())
	}
	runCLI(false, "-init", "-key", seed, "-days", "90")
	runCLI(false, "-init", "-key", seed, "-tag", "v0.2.0")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(ctx, []string{"-init", "-key", seed}, io.Discard, io.Discard); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(seed); !os.IsNotExist(err) {
		t.Fatal("wrote unwanted seed")
	}
	pub, err := v.PublicKey(runCLI(true, "-init", "-key", seed))
	if err != nil {
		t.Fatal(err)
	}
	runCLI(false, "-init", "-key", seed)
	write := func(data string) {
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("CLI setup fixture only")
	const id = "deziroexample"
	const target = "windows-amd64-setup"
	args := []string{"-id", id, "-tag", "v1.0.0", "-key", seed, "-out", filepath.Join(dir, "first"), target + "=" + file}
	path := runCLI(true, args...)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, records, err := v.Parse(raw, v.V1(id, pub))
	if err != nil || len(records) != 1 || records[0].Targets[target].Name != "demo.exe" {
		t.Fatal(err)
	}
	runCLI(false, append(args, target+"="+file)...)
	runCLI(false, append(args, "malformed")...)
	runCLI(false, "-unknown")
	write("different")
	args[7] = filepath.Join(dir, "second")
	runCLI(false, args...)
	if _, err := os.Stat(args[7]); !os.IsNotExist(err) {
		t.Fatal("fresh staging bypassed history")
	}
}
