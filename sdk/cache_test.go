//go:build linux || darwin || windows

package update

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func managedTransfer(t *testing.T, dir string, p CachePolicy) (*StagedFile, error) {
	t.Helper()
	q, key := fixture(t)
	o, err := Select(encode(t, key, release("v1.0.0")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c := Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, data) })}
	return c.StageFileWithOptions(t.Context(), *o, dir, StageOptions{Cache: &p})
}

func TestCacheSingleOwner(t *testing.T) {
	base := t.TempDir()
	p := DefaultCachePolicy()
	p.MaxBytes = int64(len(data))
	s, err := managedTransfer(t, base, p)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path, err := s.DisplayPath()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := managedTransfer(t, base, p); verify.CodeOf(err) != verify.CacheBusy {
		t.Fatal(err)
	}
	if _, err := p.Prune(t.Context(), base); verify.CodeOf(err) != verify.CacheBusy {
		t.Fatal(err)
	}
	if contents, err := os.ReadFile(path); err != nil || string(contents) != data {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Dir(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if r, err := p.Prune(t.Context(), base); err != nil || r != (CacheReport{}) {
		t.Fatal(r, err)
	}
	p.MaxBytes--
	if _, err := managedTransfer(t, base, p); verify.CodeOf(err) != verify.CacheFull {
		t.Fatal(err)
	}
}

func TestCacheCrash(t *testing.T) {
	if base := os.Getenv("DZ_KIT_CACHE_TEST_CHILD"); base != "" {
		// Test binary invoked by the parent on its own new temporary directory.
		if _, err := managedTransfer(t, base, DefaultCachePolicy()); err != nil {
			t.Fatal(err)
		}
		os.Exit(73)
	}
	base := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCacheCrash$")
	cmd.Env = append(os.Environ(), "DZ_KIT_CACHE_TEST_CHILD="+base)
	out, err := cmd.CombinedOutput()
	exit := new(exec.ExitError)
	if !errors.As(err, &exit) || exit.ExitCode() != 73 {
		t.Fatal(err, string(out))
	}
	p := CachePolicy{MaxBytes: int64(len(data)), MaxAge: time.Hour}
	r, err := p.Prune(t.Context(), base)
	if err != nil || r.Retained != 1 || r.RetainedBytes != p.MaxBytes {
		t.Fatal(r, err)
	}
	if _, err = managedTransfer(t, base, p); verify.CodeOf(err) != verify.CacheFull {
		t.Fatal(err)
	}
	p.MaxAge = time.Nanosecond
	r, err = p.Prune(t.Context(), base)
	if err != nil || r.Removed != 1 || r.RemovedBytes != p.MaxBytes || r.Skipped != 0 {
		t.Fatal(r, err)
	}
	s, err := managedTransfer(t, base, p)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCacheDoesNotSweepOtherObjects(t *testing.T) {
	for _, kind := range []string{"same-bytes", "changed-bytes", "addition", "receipt", "unknown", "folder", "partial"} {
		t.Run(kind, func(t *testing.T) {
			base := t.TempDir()
			p := DefaultCachePolicy()
			s, err := managedTransfer(t, base, p)
			if err != nil {
				t.Fatal(err)
			}
			path := s.path
			dir := filepath.Dir(path)
			s.lease.close()
			// Leave the managed record in the same state as an interrupted process.
			legacy := filepath.Join(base, "deziro-old")
			if err := os.Mkdir(legacy, 0700); err != nil {
				t.Fatal(err)
			}
			extra := filepath.Join(legacy, ".partial")
			if err := os.WriteFile(extra, []byte("legacy"), 0600); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "same-bytes":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0600); err != nil {
					t.Fatal(err)
				}
			case "changed-bytes":
				if err := os.WriteFile(path, []byte("X"+data[1:]), 0600); err != nil {
					t.Fatal(err)
				}
			case "addition":
				if err := os.WriteFile(filepath.Join(dir, "important.txt"), []byte("note"), 0600); err != nil {
					t.Fatal(err)
				}
			case "receipt":
				if err := os.WriteFile(filepath.Join(dir, receiptName), []byte("{}"), 0600); err != nil {
					t.Fatal(err)
				}
			case "unknown":
				if err := os.Remove(filepath.Join(dir, anchorName)); err != nil {
					t.Fatal(err)
				}
			case "folder":
				if err := os.Rename(dir, dir+"-other"); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(dir+"-other", filepath.Base(path))
			case "partial":
				if err := os.Rename(path, filepath.Join(dir, partialName)); err != nil {
					t.Fatal(err)
				}
				if err := os.Truncate(filepath.Join(dir, partialName), 3); err != nil {
					t.Fatal(err)
				}
			}
			p.MaxAge = time.Nanosecond
			r, err := p.Prune(t.Context(), base)
			if err != nil {
				t.Fatal(r, err)
			}
			if kind == "partial" {
				if r.Removed != 1 || r.RemovedBytes != 3 {
					t.Fatal(r)
				}
				if _, err := os.Stat(dir); !os.IsNotExist(err) {
					t.Fatal(err)
				}
			} else {
				if r.Skipped != 1 || r.Removed != 0 {
					t.Fatal(r)
				}
				if _, err := os.Stat(path); err != nil {
					t.Fatal(err)
				}
			}
			if b, err := os.ReadFile(extra); err != nil || string(b) != "legacy" {
				t.Fatal(err)
			}
		})
	}
}

func TestCacheFailedDownload(t *testing.T) {
	q, key := fixture(t)
	o, err := Select(encode(t, key, release("v1.0.0")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := DefaultCachePolicy()
	for _, tc := range []struct {
		body string
		want verify.Code
	}{{"short", verify.SizeMismatch}, {data + "x", verify.SizeMismatch}, {strings.ToUpper(data), verify.DigestMismatch}, {data, verify.Cancelled}} {
		c := Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, tc.body) })}
		ctx, cancel := context.WithCancel(t.Context())
		s, err := c.StageFileWithOptions(ctx, *o, dir, StageOptions{Cache: &p, Progress: func(n TransferProgress) {
			if tc.want == verify.Cancelled && n.Written > 0 {
				cancel()
			}
		}})
		cancel()
		if s != nil || verify.CodeOf(err) != tc.want {
			t.Fatal(s, err)
		}
		if r, err := p.Prune(t.Context(), dir); err != nil || r != (CacheReport{}) {
			t.Fatal(r, err)
		}
	}
}
