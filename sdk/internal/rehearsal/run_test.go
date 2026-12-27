package rehearsal

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/demo"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

func sample(t *testing.T) Request {
	t.Helper()
	d := filepath.Join(t.TempDir(), "text fixture")
	if _, err := demo.Run(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	return Request{
		Root: filepath.Join(d, "root.json"), Policy: filepath.Join(d, "policy.json"),
		Artifacts: filepath.Join(d, "samples"), Bundle: filepath.Join(d, "first"),
		Expect: Empty, TextDemo: true, Store: filepath.Join(t.TempDir(), "local site"),
	}
}
func next(q Request, expect string) Request {
	q.Expect = expect
	q.Bundle = filepath.Join(filepath.Dir(q.Bundle), "second")
	return q
}
func run(t *testing.T, q Request, want v.Code) Report {
	t.Helper()
	r, err := Run(t.Context(), q)
	if err != nil || r.Code != want || r.ProductionReady || r.Changed != (want == v.OK) {
		t.Fatal(want, r, err)
	}
	if want != v.OK && want != v.Current && (r.Revision != "" || r.Site != "") {
		t.Fatal("failed report exposed site", r)
	}
	return r
}
func current(t *testing.T, q Request, want string) {
	t.Helper()
	value, err := readHead(q.Store, "deziro-offline-demo")
	if err != nil || value != want {
		t.Fatal(value, want, err)
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }
func replay(t *testing.T, q Request, r Report, version string) {
	t.Helper()
	dir := filepath.Join(q.Store, filepath.FromSlash(r.Site))
	base := "updates/v2/" + r.ID + "/"
	c, err := trust.Load(q.Root, q.Policy, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.RefreshSite(t.Context(), transport(func(req *http.Request) (*http.Response, error) {
		public, ok := strings.CutPrefix(req.URL.String(), "https://deziro.qiyuaner.moe/")
		if !ok || !strings.HasPrefix(public, base) {
			t.Fatal(req.URL)
		}
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(public)))
		status := 200
		if os.IsNotExist(err) {
			status = 404
		} else if err != nil {
			t.Fatal(err)
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data)), ContentLength: int64(len(data))}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	d, err := s.Discover(t.Context(), "0.1.0", "windows-amd64-portable", false, time.Now())
	if err != nil || d.Code != v.OK || d.Subject.Version != version {
		t.Fatal(d, err)
	}
	legacy, err := os.ReadFile(filepath.Join(dir, trust.CatalogPath(r.ID)))
	if err != nil {
		t.Fatal(err)
	}
	compat, err := (v.Engine{}).Evaluate(t.Context(), v.Request{Action: v.Discover, Policy: c.Policy, Current: "0.1.0", Target: "windows-amd64-portable", Catalog: legacy, Now: time.Now()})
	if err != nil || compat.Code != d.Code || compat.Subject.Version != version || *compat.Subject.Asset != *d.Subject.Asset {
		t.Fatal(compat, err)
	}
}
func TestCommitAndReplay(t *testing.T) {
	q := sample(t)
	a := run(t, q, v.OK)
	if a.Matched != 1 || a.Objects != 5 || a.Previous != Empty || !v.ValidDigest(a.Revision) {
		t.Fatal(a)
	}
	current(t, q, a.Revision)
	replay(t, q, a, "v1.0.0")
	run(t, next(q, Empty), v.CatalogConflict)
	b := run(t, next(q, a.Revision), v.OK)
	if b.Matched != 2 || b.Previous != a.Revision || a.Revision == b.Revision {
		t.Fatal(b)
	}
	current(t, q, b.Revision)
	replay(t, q, a, "v1.0.0")
	replay(t, q, b, "v2.0.0")
	retry := run(t, next(q, b.Revision), v.Current)
	if retry.Revision != b.Revision || retry.Status != v.NoChange {
		t.Fatal(retry)
	}
	q.Expect = b.Revision
	run(t, q, v.CatalogRollback)
	current(t, q, b.Revision)
}

func TestFailurePreservesHead(t *testing.T) {
	q := sample(t)
	a := run(t, q, v.OK)
	n := next(q, a.Revision)
	path := filepath.Join(q.Artifacts, "demo-v2.0.0.zip")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	write := func(b []byte) {
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	run(t, n, v.ProofMissing)
	write(data[:len(data)-1])
	run(t, n, v.SizeMismatch)
	edited := bytes.Clone(data)
	edited[0] ^= 1
	write(edited)
	run(t, n, v.DigestMismatch)
	current(t, q, a.Revision)
	replay(t, q, a, "v1.0.0")
	write(data)
	// With the wrong input type, the demo must not bypass binary evidence.
	n.TextDemo = false
	run(t, n, v.TargetMismatch)
	n.TextDemo = true
	unlock, err := fsx.Lock(filepath.Join(q.Store, "writer.dz-lock"))
	if err != nil {
		t.Fatal(err)
	}
	run(t, n, v.CatalogConflict)
	unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := Run(ctx, n); !errors.Is(err, context.Canceled) || r.Changed || r.Code != v.Cancelled {
		t.Fatal(r, err)
	}
	current(t, q, a.Revision)
	b := run(t, n, v.OK)
	current(t, q, b.Revision)
}
func TestCompetingWriters(t *testing.T) {
	q := sample(t)
	a := run(t, q, v.OK)
	n := next(q, a.Revision)
	start := make(chan struct{})
	var wg sync.WaitGroup
	const workers = 8
	results := make(chan Report, workers)
	for range workers {
		wg.Go(func() {
			<-start
			r, err := Run(t.Context(), n)
			if err != nil {
				t.Error(err)
			}
			results <- r
		})
	}
	close(start)
	wg.Wait()
	close(results)
	winners := 0
	for r := range results {
		switch r.Code {
		case v.OK:
			current(t, q, r.Revision)
			winners++
		case v.CatalogConflict:
			if r.Changed {
				t.Fatal(r)
			}
		default:
			t.Fatal(r)
		}
	}
	if winners != 1 {
		t.Fatal(winners)
	}
}
func TestCorruptStoreDoesNotAdvance(t *testing.T) {
	for _, kind := range []string{"missing-history", "extra-file", "changed-v1", "altered-receipt", "missing-object", "empty-directory", "bad-head"} {
		t.Run(kind, func(t *testing.T) {
			q := sample(t)
			a := run(t, q, v.OK)
			dir := filepath.Join(q.Store, filepath.FromSlash(a.Site))
			var err error
			switch kind {
			case "missing-history":
				err = os.Remove(filepath.Join(q.Store, ".dz-state", a.ID+".trusted.json"))
			case "extra-file":
				err = os.WriteFile(filepath.Join(dir, "extra"), []byte("extra"), 0600)
			case "empty-directory":
				err = os.Mkdir(filepath.Join(dir, "unexpected"), 0700)
			case "changed-v1":
				err = os.WriteFile(filepath.Join(dir, trust.CatalogPath(a.ID)), []byte("[]"), 0600)
			case "missing-object":
				err = os.Remove(filepath.Join(dir, "updates", "v2", a.ID, "timestamp.json"))
			case "altered-receipt":
				err = os.WriteFile(filepath.Join(filepath.Dir(dir), "receipt.json"), []byte("{}"), 0600)
			case "bad-head":
				err = os.WriteFile(filepath.Join(q.Store, "head.json"), []byte("{}"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			run(t, next(q, a.Revision), v.CatalogConflict)
			if kind != "bad-head" {
				current(t, q, a.Revision)
			}
		})
	}
}

func TestResumeAfterPointerInterruption(t *testing.T) {
	q := sample(t)
	a := run(t, q, v.OK)
	initial, err := os.ReadFile(filepath.Join(q.Store, "head.json"))
	if err != nil {
		t.Fatal(err)
	}
	n := next(q, a.Revision)
	b := run(t, n, v.OK)
	// Simulate a write interrupted after staging and history persistence, but
	// before the pointer switch. Retrying must validate the orphaned tree.
	if err := fsx.Write(filepath.Join(q.Store, "head.json"), initial, 0600); err != nil {
		t.Fatal(err)
	}
	current(t, q, a.Revision)
	if got := run(t, n, v.OK); got.Revision != b.Revision {
		t.Fatal(got)
	}
}
