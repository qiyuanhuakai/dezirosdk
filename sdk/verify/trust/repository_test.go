package trust

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestReviewRepositoryRotationsAndBridge(t *testing.T) {
	before, after := keys(t), keys(t)
	after["feed"] = before["feed"]
	c := config(t, before)
	a := makeBundle(t, before, [3]int64{1, 1, 1}, "one", "v1.0.0")
	next := makeBundle(t, after, [3]int64{7, 4, 3}, "two", "v2.0.0")
	next.Roots = [][]byte{root(t, after, 2, before["root"])}
	var site Repository
	inspect := func(_ context.Context, r Repository) error { site = r; return nil }
	old, err := c.ReviewRepository(t.Context(), a, RepositoryReview{Inspect: inspect})
	if err != nil || len(site.Objects) != 5 || len(site.Assets) != 1 || site.Checkpoint.ID != testID {
		t.Fatal(err)
	}
	checkpoint := site.Checkpoint
	failed := errors.New("artifact verification failed")
	_, err = c.ReviewRepository(t.Context(), next, RepositoryReview{Previous: &checkpoint, Inspect: func(context.Context, Repository) error { return failed }})
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if v.CodeOf(old.Current(time.Now())) != v.SessionStale {
		t.Fatal("failed candidate undid root rotation")
	}
	h, err := c.load()
	if err != nil || h.History.Root.Version != 2 || h.History.Snapshot.Version != 1 || len(h.Versions) != 1 {
		t.Fatal(err, h.History)
	}
	next.Roots = nil
	current, err := c.ReviewRepository(t.Context(), next, RepositoryReview{Previous: &checkpoint, Inspect: inspect})
	if err != nil || len(site.Objects) != 6 || len(site.Checkpoint.Identities) != 2 || len(site.Assets) != 1 {
		t.Fatal(err)
	}
	base := "updates/v2/" + testID + "/"
	if !bytes.Equal(site.Objects[CatalogPath(testID)], next.Catalog) || !bytes.Equal(site.Objects[base+v.Digest(next.Catalog)+".catalog.json"], next.Catalog) ||
		!bytes.Equal(site.Objects[base+"4.snapshot.json"], next.Snapshot) || !bytes.Equal(site.Objects[base+"3.targets.json"], next.Targets) {
		t.Fatal("incorrect static paths")
	}
	fetch := &siteTransport{t: t, files: map[string][]byte{}, replies: map[string]int{}}
	for path, b := range site.Objects {
		if local, ok := strings.CutPrefix(path, base); ok {
			fetch.files[local] = b
		}
	}
	// A clean machine starts at root 1 and receives the entire chain.
	consumer := c
	consumer.StateDir = t.TempDir()
	replay, err := consumer.RefreshSite(t.Context(), fetch)
	if err != nil || replay.History() != current.History() {
		t.Fatal(err)
	}
	site.Objects[base+"timestamp.json"][0] ^= 1
	site.Assets[0].Binding.Entry = "modified"
	delete(site.Checkpoint.Identities, "v1.0.0")
	if err := current.Current(time.Now()); err != nil {
		t.Fatal(err)
	}
	d, err := current.Discover(t.Context(), "0.1.0", testTarget, false, time.Now())
	if err != nil || d.Subject.Version != "v2.0.0" {
		t.Fatal(d, err)
	}
	if _, err := c.ReviewRepository(t.Context(), next, RepositoryReview{Previous: &checkpoint, Inspect: inspect}); err != nil || len(site.Checkpoint.Identities) != 2 {
		t.Fatal(err)
	}
}

func TestReviewRepositoryRejectsMissingOrRestoredHistory(t *testing.T) {
	k := keys(t)
	c := config(t, k)
	b := makeBundle(t, k, [3]int64{1, 1, 1}, "same", "v1.0.0")
	if _, err := c.ReviewRepository(t.Context(), b, RepositoryReview{}); v.CodeOf(err) != v.InvalidSchema {
		t.Fatal(err)
	}
	var p Checkpoint
	check := func(_ context.Context, s Repository) error { p = s.Checkpoint; return nil }
	if _, err := c.ReviewRepository(t.Context(), b, RepositoryReview{Inspect: check}); err != nil {
		t.Fatal(err)
	}
	never := func(context.Context, Repository) error { t.Fatal("inspector reached"); return nil }
	reject := func(c Config, prev Checkpoint) {
		t.Helper()
		if _, err := c.ReviewRepository(t.Context(), b, RepositoryReview{Previous: &prev, Inspect: never}); v.CodeOf(err) != v.CatalogConflict {
			t.Fatal(err)
		}
	}
	missing := c
	missing.StateDir = t.TempDir()
	reject(missing, p)
	changed := p
	changed.History.Targets.Version++
	reject(c, changed)
	changed = p
	changed.History.Root.SHA256 = strings.Repeat("b", 64)
	reject(c, changed)
	changed = p
	changed.Policy = "changed"
	reject(c, changed)
	changed = p
	changed.Identities = map[string]string{"v1.0.0": strings.Repeat("a", 64)}
	reject(c, changed)
}
