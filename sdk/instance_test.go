package update

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestSingleInstanceLease(t *testing.T) {
	dir := t.TempDir()
	const id = "sample"
	one, err := AcquireInstance(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	if err := one.Current(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			l, err := AcquireInstance(dir, id)
			if v.CodeOf(err) != v.HostBusy || l != nil {
				_ = l.Close()
				t.Error("unexpected host admission", err)
			}
		})
	}
	wg.Wait()
	another, err := AcquireInstance(dir, "another")
	if err != nil {
		t.Fatal(err)
	}
	defer another.Close()
	if one.Close() != nil || one.Close() != nil || v.CodeOf(one.Current()) != v.SessionStale {
		t.Fatal("lease survived")
	}
	after, err := AcquireInstance(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	if err := another.Current(); err != nil {
		t.Fatal(err)
	}
}

func TestLeaseIdentity(t *testing.T) {
	dir := t.TempDir()
	id := "deziro-probe"
	if _, err := AcquireInstance(dir, "../bad"); v.CodeOf(err) != v.InvalidSchema {
		t.Fatal(err)
	}
	if _, err := AcquireInstance(filepath.Join(dir, "missing"), id); v.CodeOf(err) != v.StorageError {
		t.Fatal(err)
	}
	name := filepath.Join(dir, id+".instance.lock")
	if err := os.WriteFile(name, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := AcquireInstance(dir, id); v.CodeOf(err) != v.StorageError {
		t.Fatal(err)
	}
	if b, e := os.ReadFile(name); e != nil || string(b) != "untouched" {
		t.Fatal(string(b), e)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	lease, err := AcquireInstance(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Close()
	if err := os.Rename(name, name+".old"); err == nil {
		if err := os.WriteFile(name, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if v.CodeOf(lease.Current()) != v.SessionStale {
			t.Fatal("replaced file")
		}
		if err := lease.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(name); err != nil {
			t.Fatal("removed replacement")
		}
	} else if err := lease.Current(); err != nil {
		t.Fatal(err)
	}
}
