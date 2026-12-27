package trust

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func accept(t *testing.T, c Config, b Bundle) *Verified {
	t.Helper()
	s, err := c.Refresh(context.Background(), b, now)
	if err != nil || s == nil {
		t.Fatalf("unexpected rejection: %v", err)
	}
	return s
}
func reject(t *testing.T, c Config, b Bundle, at time.Time, code verify.Code) {
	t.Helper()
	s, err := c.Refresh(context.Background(), b, at)
	if s != nil || err == nil || verify.CodeOf(err) != code {
		t.Fatalf("expected %s, got %v, %v", code, s != nil, err)
	}
}

func TestR01PersistedSnapshot(t *testing.T) {
	k := keys(t)
	c := config(t, k)
	old := makeBundle(t, k, [3]int64{1, 1, 1}, "one", "v1.0.0")
	full := makeBundle(t, k, [3]int64{2, 2, 2}, "one", "v2.0.0", "v1.0.0")
	early := accept(t, c, old)
	snapshot := accept(t, c, full)
	ctx := context.Background()
	d, err := snapshot.Discover(ctx, "0.1.0", testTarget, false, now)
	if err != nil || d.Subject.Version != "v2.0.0" || !d.ValidUntil.Equal(now.Add(time.Hour)) {
		t.Fatal(d, err)
	}
	if err := early.Current(now); verify.CodeOf(err) != verify.SessionStale {
		t.Fatal("older session survived", err)
	}
	// Reload from disk. Neither a full timestamp rollback nor a lower snapshot
	// behind a freshly signed timestamp may replace the latest trusted view.
	restarted := Config{Policy: c.Policy, StateDir: c.StateDir, InitialRoot: c.InitialRoot}
	accept(t, restarted, full)
	before, _ := os.ReadFile(c.file())
	reject(t, restarted, old, now, verify.CatalogRollback)
	reject(t, c, makeBundle(t, k, [3]int64{3, 1, 1}, "one", "v1.0.0"), now, verify.CatalogRollback)
	reject(t, c, makeBundle(t, k, [3]int64{3, 3, 1}, "one", "v1.0.0"), now, verify.CatalogRollback)
	for _, n := range [][3]int64{{2, 2, 2}, {3, 2, 2}, {3, 3, 2}} {
		reject(t, c, makeBundle(t, k, n, "one", "v1.0.0"), now, verify.CatalogConflict)
	}
	reject(t, c, makeBundle(t, k, [3]int64{3, 3, 3}, "different", "v1.0.0"), now, verify.VersionConflict)
	after, _ := os.ReadFile(c.file())
	if !bytes.Equal(before, after) {
		t.Fatal("failed refresh changed trusted state")
	}
	full.Catalog[0] ^= 1
	reject(t, c, full, now, verify.DigestMismatch)
	if d, err = snapshot.Discover(ctx, "0.1.0", testTarget, false, now); err != nil || d.Subject.Version != "v2.0.0" {
		t.Fatal("caller mutated snapshot")
	}
	if err := snapshot.Current(now.Add(time.Hour)); verify.CodeOf(err) != verify.Expired {
		t.Fatal(err)
	}
}

func TestS06RootRotationAndRevocation(t *testing.T) {
	a, b := keys(t), keys(t)
	b["feed"] = a["feed"]
	c := config(t, a)
	old := makeBundle(t, a, [3]int64{1, 1, 1}, "known", "v1.0.0")
	current := accept(t, c, old)
	next := makeBundle(t, b, [3]int64{2, 2, 2}, "next", "v2.0.0")
	next.Roots = [][]byte{root(t, b, 2)}
	reject(t, c, next, now, verify.BadSignature)
	if err := current.Current(now); err != nil {
		t.Fatal(err)
	}
	rotation := root(t, b, 2, a["root"])
	broken := next
	broken.Roots = [][]byte{rotation}
	broken.Snapshot = nil
	reject(t, c, broken, now, verify.InvalidSchema)
	if verify.CodeOf(current.Current(now)) != verify.SessionStale {
		t.Fatal("root revocation ignored")
	}
	reject(t, c, old, now, verify.BadSignature)
	next.Roots = nil
	if s := accept(t, c, next); s.History().Root.Version != 2 {
		t.Fatal(s.History())
	}
	next.Roots = [][]byte{rotation}
	accept(t, c, next)
}

func TestR08BindingCannotMove(t *testing.T) {
	k := keys(t)
	c := config(t, k)
	accept(t, c, makeBundle(t, k, [3]int64{1, 1, 1}, "one", "v1.0.0"))
	accept(t, c, makeBundle(t, k, [3]int64{2, 2, 2}, "two", "v2.0.0"))
	for _, change := range []func(*Binding){
		func(b *Binding) { b.Entry = "different.exe" },
		func(b *Binding) { b.Revision = strings.Repeat("b", 40) },
	} {
		b := makeWithBinding(t, k, [3]int64{3, 3, 3}, "one", c.Policy.Targets, change, "v1.0.0")
		reject(t, c, b, now, verify.VersionConflict)
	}
	accept(t, c, makeBundle(t, k, [3]int64{3, 3, 3}, "one", "v1.0.0"))
}
func TestPublicRootOnly(t *testing.T) {
	a := keys(t)
	anchor := root(t, a, 1)
	if err := ValidateAnchor(anchor); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{
		append([]byte(`{"private":"unwanted",`), anchor[1:]...),
		bytes.Replace(anchor, []byte(`"public":`), []byte(`"private":"unwanted","public":`), 1),
		bytes.Replace(anchor, []byte(`"keyid":`), []byte(`"private":"unwanted","keyid":`), 1),
	} {
		if err := ValidateAnchor(data); verify.CodeOf(err) != verify.InvalidSchema {
			t.Fatal("non-public field", err)
		}
	}
	a["targets"] = a["timestamp"]
	if err := ValidateAnchor(root(t, a, 1)); err == nil {
		t.Fatal("shared role key accepted")
	}
}

func TestTUFExpiryClockCorruptionAndScope(t *testing.T) {
	keys := keys(t)
	c := config(t, keys)
	b := makeBundle(t, keys, [3]int64{1, 1, 1}, "known", "v1.0.0")
	reject(t, c, b, now.Add(time.Hour), verify.Expired)
	accept(t, c, b)
	reject(t, c, b, now.Add(-time.Hour), verify.ClockUncertain)
	other := c
	other.Policy = verify.V1("dezirclip", c.Policy.Key)
	other.Policy.Targets = []string{testTarget}
	reject(t, other, b, now, verify.TargetMismatch)
	other.Policy.Profile = "portable-v1"
	reject(t, other, b, now, verify.TargetMismatch)
	// Keep exercising bundle/anchor scope beyond the DezirClip profile guard.
	other.Policy = verify.V1("another-app", c.Policy.Key)
	other.Policy.Targets = []string{testTarget}
	reject(t, other, b, now, verify.TargetMismatch)
	altered := b
	altered.Targets = append([]byte(" "), altered.Targets...)
	reject(t, c, altered, now, verify.SizeMismatch)
	altered = b
	altered.Timestamp = []byte(`{"signed":{},"signed":{}}`)
	reject(t, c, altered, now, verify.InvalidSchema)
	altered = b
	altered.Targets = bytes.Replace(altered.Targets, []byte("demo.exe"), []byte("demo.bin"), 1)
	reject(t, c, altered, now, verify.DigestMismatch)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Refresh(ctx, b, now); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.file(), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	reject(t, c, b, now, verify.CatalogConflict)
}
