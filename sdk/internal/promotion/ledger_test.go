package promotion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/testrepo"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type memory struct {
	sync.Mutex
	current      head
	blobs        map[string][]byte
	lose, before bool
	inject       func([]evidence.Reference) []evidence.Reference
}

func (m *memory) Head(context.Context) (head, error) {
	m.Lock()
	defer m.Unlock()
	return m.current, nil
}
func (m *memory) Read(_ context.Context, sha string) ([]byte, error) {
	m.Lock()
	defer m.Unlock()
	b, ok := m.blobs[sha]
	if !ok {
		return nil, offline
	}
	return bytes.Clone(b), nil
}
func (m *memory) Append(_ context.Context, base string, raw []byte) error {
	m.Lock()
	defer m.Unlock()
	if m.current.SHA != base {
		return conflict
	}
	if m.before {
		return offline
	}
	m.current = head{v.Digest(raw)[:40], base}
	m.blobs[m.current.SHA] = bytes.Clone(raw)
	if m.lose {
		return offline
	}
	return nil
}
func (m *memory) Inspect(_ context.Context, _ v.Policy, repo trust.Repository) ([]evidence.Reference, error) {
	var refs []evidence.Reference
	for _, a := range repo.Assets {
		for _, kind := range []string{evidence.Artifact, evidence.Public, evidence.Provenance} {
			refs = append(refs, reference(a, kind, "isolated-provider"))
		}
	}
	if m.inject != nil {
		refs = m.inject(refs)
	}
	return refs, nil
}

type fixture struct {
	repo   *testrepo.Exercise
	remote *memory
	p      v.Policy
	root   []byte
	now    time.Time
}

func setup(t *testing.T) fixture {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	e, err := testrepo.New("dezirocanvas", []string{"windows-amd64-portable", "linux-arm64-portable"}, now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	root, err := e.Anchor()
	if err != nil {
		t.Fatal(err)
	}
	return fixture{e, &memory{current: head{SHA: Genesis}, blobs: map[string][]byte{Genesis: []byte(initial)}}, e.Policy(), root, now}
}
func (f fixture) start(t *testing.T) *Transaction {
	t.Helper()
	tx, err := open(t.Context(), f.remote, f.now)
	if err != nil {
		t.Fatal(err)
	}
	return tx
}
func (f fixture) bundle(t *testing.T, n int64, tag, mark string) *trust.Bundle {
	t.Helper()
	var files []trust.BoundAsset
	for _, target := range f.p.Targets {
		name := target + ".zip"
		files = append(files, trust.BoundAsset{
			Binding: trust.Binding{Schema: 1, ID: f.p.ID, Repo: f.p.Repo, Component: "app", Variant: "native", Owner: "user", Version: tag, Target: target, Revision: strings.Repeat("a", 40), Entry: "canvas"},
			Asset:   v.Asset{Name: name, Size: 64, SHA256: v.Digest([]byte(tag + target + mark))},
		})
	}
	b, err := f.repo.Snapshot(n, files)
	if err != nil {
		t.Fatal(err)
	}
	return &b
}
func (f fixture) expect(t *testing.T, tx *Transaction, b *trust.Bundle, status v.Status, code v.Code) {
	t.Helper()
	d, files := tx.Review(t.Context(), f.p, f.root, b)
	if d.Status != status || d.Code != code {
		t.Fatalf("want %s/%s, got %+v", status, code, d)
	}
	if status == v.Allow {
		if len(files) != 5 || len(d.Evidence) != 10 || d.Action != v.Publish || !d.ValidUntil.Equal(f.now.Add(4*time.Hour)) {
			t.Fatalf("scope %+v", d)
		}
		if b != nil && !bytes.Equal(files[trust.CatalogPath(f.p.ID)], b.Catalog) {
			t.Fatal("v1 differs from v2")
		}
		if !bytes.Equal(files[trust.CatalogPath(f.p.ID)], files[fmt.Sprintf("updates/v2/%s/%s.catalog.json", f.p.ID, d.CatalogDigest)]) {
			t.Fatal("catalog layout")
		}
	} else if files != nil {
		t.Fatal("returned rejected data")
	}
}
func (f fixture) advance(t *testing.T, b *trust.Bundle) string {
	t.Helper()
	tx := f.start(t)
	f.expect(t, tx, b, v.Allow, v.OK)
	sha, err := tx.Finish(t.Context(), tx.Head(), f.now)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}
func TestColdPublisher(t *testing.T) {
	f := setup(t)
	first := f.bundle(t, 1, "v0.1.1", "")
	f.expect(t, f.start(t), nil, v.Pending, v.ProofMissing)
	dry := f.start(t)
	f.expect(t, dry, first, v.Allow, v.OK)
	if at, err := dry.Finish(t.Context(), "", f.now); err != nil || at != Genesis || len(f.remote.blobs) != 1 {
		t.Fatalf("preview published %s %v", at, err)
	}
	f.remote.before = true
	if _, err := dry.Finish(t.Context(), Genesis, f.now); v.CodeOf(err) != v.RecoveryRequired {
		t.Fatal(err)
	}
	if len(f.remote.blobs) != 1 {
		t.Fatal("interrupted request moved pointer")
	}
	f.remote.before = false
	f.remote.lose = true
	sha := f.advance(t, first)
	if sha == Genesis || sha != f.advance(t, first) || len(f.remote.blobs) != 2 {
		t.Fatal("idempotency")
	}
	f.expect(t, f.start(t), nil, v.Allow, v.OK)
	next := f.bundle(t, 2, "v0.1.2", "")
	f.advance(t, next)
	f.expect(t, f.start(t), nil, v.Allow, v.OK)
	f.expect(t, f.start(t), first, v.Deny, v.CatalogRollback)
	f.expect(t, f.start(t), f.bundle(t, 3, "v0.1.1", ""), v.Deny, v.CatalogRollback)
	f.expect(t, f.start(t), f.bundle(t, 3, "v0.1.1", "different"), v.Deny, v.VersionConflict)
	f.expect(t, f.start(t), f.bundle(t, 2, "v0.1.3", ""), v.Deny, v.CatalogConflict)
	if len(f.remote.blobs) != 3 {
		t.Fatal("failed requests advanced pointer")
	}
	delete(f.remote.blobs, sha)
	if _, err := open(t.Context(), f.remote, f.now); !errors.Is(err, offline) {
		t.Fatalf("missing predecessor %v", err)
	}
}
func TestConcurrentWriters(t *testing.T) {
	f := setup(t)
	x, y := f.start(t), f.start(t)
	f.expect(t, x, f.bundle(t, 1, "v1.0.0", ""), v.Allow, v.OK)
	f.expect(t, y, f.bundle(t, 1, "v1.1.0", ""), v.Allow, v.OK)
	results := make(chan error, 2)
	for _, tx := range []*Transaction{x, y} {
		go func() { _, err := tx.Finish(t.Context(), Genesis, f.now); results <- err }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || v.CodeOf(b) != v.CatalogConflict || len(f.remote.blobs) != 2 {
		t.Fatal(a, b, len(f.remote.blobs))
	}
	f.expect(t, f.start(t), nil, v.Allow, v.OK)
}
func TestIncompleteOrCrossedEvidence(t *testing.T) {
	f := setup(t)
	b := f.bundle(t, 1, "v1.0.0", "")
	for _, test := range []struct {
		name  string
		code  v.Code
		alter func([]evidence.Reference) []evidence.Reference
	}{
		{"missing-provenance", v.ProofMissing, func(x []evidence.Reference) []evidence.Reference { return x[:len(x)-1] }},
		{"wrong-product", v.InvalidSchema, func(x []evidence.Reference) []evidence.Reference { x[0].ID = "another"; return x }},
		{"wrong-revision", v.TargetMismatch, func(x []evidence.Reference) []evidence.Reference { x[2].Revision = strings.Repeat("b", 40); return x }},
		{"changed-size", v.SizeMismatch, func(x []evidence.Reference) []evidence.Reference { x[1].Size++; return x }},
		{"changed-digest", v.DigestMismatch, func(x []evidence.Reference) []evidence.Reference {
			x[0].SHA256 = v.Digest([]byte("tampered"))
			return x
		}},
		{"two-matching-proofs", v.InvalidSchema, func(x []evidence.Reference) []evidence.Reference { return append(x, x[0]) }},
		{"changed-entry", v.TargetMismatch, func(x []evidence.Reference) []evidence.Reference { x[2].Entry = "other"; return x }},
	} {
		t.Run(test.name, func(t *testing.T) {
			f.remote.inject = test.alter
			state := v.Deny
			if test.code == v.ProofMissing {
				state = v.Pending
			}
			tx := f.start(t)
			f.expect(t, tx, b, state, test.code)
			if _, err := tx.Finish(t.Context(), Genesis, f.now); !errors.Is(err, missing) {
				t.Fatal(err)
			}
		})
	}
	f.remote.inject = nil
	bad := *b
	bad.Targets = bytes.Clone(b.Targets)
	bad.Targets[len(bad.Targets)-2] ^= 1
	f.expect(t, f.start(t), &bad, v.Deny, v.DigestMismatch)
	tx := f.start(t)
	f.expect(t, tx, b, v.Allow, v.OK)
	if _, err := tx.Finish(t.Context(), Genesis, f.now.Add(4*time.Hour)); v.CodeOf(err) != v.Expired {
		t.Fatal(err)
	}
	c, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tx.Finish(c, Genesis, f.now); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(f.remote.blobs) != 1 {
		t.Fatal("wrote rejected transaction")
	}
}
func TestRefuseUnrecoverableAppend(t *testing.T) {
	f := setup(t)
	tx := f.start(t)
	f.expect(t, tx, f.bundle(t, 1, "v1.2.3", "clean"), v.Allow, v.OK)
	tx.before.Sequence, tx.next.Sequence = maxPromotions, maxPromotions+1
	if _, err := tx.Finish(t.Context(), Genesis, f.now); v.CodeOf(err) != v.RecoveryRequired {
		t.Fatal("expected checkpoint renewal before append", err)
	}
	if len(f.remote.blobs) != 1 || f.remote.current.SHA != Genesis {
		t.Fatal("unreadable revision was committed")
	}
}

func TestLedgerErasure(t *testing.T) {
	f := setup(t)
	f.advance(t, f.bundle(t, 1, "v1.0.0", ""))
	sha := f.advance(t, f.bundle(t, 2, "v1.1.0", ""))
	var l ledger
	if err := json.Unmarshal(f.remote.blobs[sha], &l); err != nil {
		t.Fatal(err)
	}
	delete(l.Products[f.p.ID].Prior.Checkpoint.Identities, "v1.0.0")
	f.remote.blobs[sha], _ = json.Marshal(l)
	if _, err := open(t.Context(), f.remote, f.now); v.CodeOf(err) != v.VersionConflict {
		t.Fatal(err)
	}
}
