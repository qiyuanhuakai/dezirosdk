// Package promotion joins protected release history to the unified evaluator.
// It never accepts a serialized Decision or an operator's 'verified' flag.
package promotion

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

const Repository = "qiyuanhuakai/deziro-release"

// Genesis is an independently pinned, signed empty ledger. A fresh runner
// never infers that an absent or inaccessible remote means 'first release'.
const Genesis = "e0fcba7a56f1b866a53ad48b15ff490df18ea10c"
const initial = "{\"schema\":1,\"sequence\":0,\"products\":{}}\n"
const ledgerLimit = 900 << 10
const maxPromotions = 128

var (
	conflict     = v.Failure{Code: v.CatalogConflict}
	mismatch     = v.Failure{Code: v.TargetMismatch}
	invalid      = v.Failure{Code: v.InvalidSchema}
	missing      = v.Failure{Code: v.ProofMissing}
	offline      = v.Failure{Code: v.SourceUnavailable}
	badSignature = v.Failure{Code: v.BadSignature}
)

type product struct {
	Prior     trust.Prior `json:"history"`
	Timestamp []byte      `json:"timestamp"`
	Snapshot  []byte      `json:"snapshot"`
	Targets   []byte      `json:"targets"`
	Catalog   []byte      `json:"catalog"`
	Evidence  string      `json:"evidenceSHA256"`
}

func (p product) bundle() trust.Bundle {
	return trust.Bundle{Roots: p.Prior.Roots, Timestamp: p.Timestamp, Snapshot: p.Snapshot, Targets: p.Targets, Catalog: p.Catalog}
}
func (p product) same(b trust.Bundle) bool {
	return bytes.Equal(p.Catalog, b.Catalog) && bytes.Equal(p.Timestamp, b.Timestamp) && bytes.Equal(p.Snapshot, b.Snapshot) && bytes.Equal(p.Targets, b.Targets) && slices.EqualFunc(p.Prior.Roots, b.Roots, bytes.Equal)
}

// The ledger is one Git blob. Readers fetch the immutable blob at the
// observed revision. Every record retains all prior version identities.
type ledger struct {
	Schema   int                `json:"schema"`
	Sequence int64              `json:"sequence"`
	Parent   string             `json:"parent,omitempty"`
	Previous string             `json:"previousSHA256,omitempty"`
	Products map[string]product `json:"products"`
}

type head struct{ SHA, Parent string }
type source interface {
	Head(context.Context) (head, error)
	Read(context.Context, string) ([]byte, error)
	Append(context.Context, string, []byte) error
	Inspect(context.Context, v.Policy, trust.Repository) ([]evidence.Reference, error)
}

func parse(raw []byte, h head) (ledger, error) {
	var l ledger
	if !evidence.Revision(h.SHA) || len(raw) > ledgerLimit || safejson.Decode(raw, &l) != nil || l.Schema != 1 || l.Products == nil {
		return l, conflict
	}
	if h.SHA == Genesis {
		if string(raw) != initial {
			return l, conflict
		}
		return l, nil
	}
	if l.Sequence <= 0 || l.Parent != h.Parent || !evidence.Revision(l.Parent) || l.Parent == h.SHA || !v.ValidDigest(l.Previous) || len(l.Products) == 0 {
		return l, conflict
	}
	for id, p := range l.Products {
		c := p.Prior.Checkpoint
		if !v.ValidID(id) || id != c.ID || !v.ValidDigest(c.Anchor) || !v.ValidDigest(c.Policy) || !v.ValidDigest(p.Evidence) || len(c.Identities) == 0 || p.Prior.Observed.IsZero() {
			return l, conflict
		}
		if c.History.Timestamp.SHA256 != v.Digest(p.Timestamp) || c.History.Snapshot.SHA256 != v.Digest(p.Snapshot) || c.History.Targets.SHA256 != v.Digest(p.Targets) || len(p.Catalog) == 0 {
			return l, conflict
		}
		for tag, sum := range c.Identities {
			if !v.ValidTag(tag) || !v.ValidDigest(sum) {
				return l, conflict
			}
		}
	}
	return l, nil
}
func extends(prev, next ledger) error {
	if next.Sequence != prev.Sequence+1 {
		return conflict
	}
	for id, old := range prev.Products {
		item, ok := next.Products[id]
		if !ok || item.Prior.Observed.Before(old.Prior.Observed) {
			return conflict
		}
		c, p := item.Prior.Checkpoint, old.Prior.Checkpoint
		if c.Anchor != p.Anchor || c.Policy != p.Policy || len(item.Prior.Roots) < len(old.Prior.Roots) {
			return conflict
		}
		if !slices.EqualFunc(old.Prior.Roots, item.Prior.Roots[:len(old.Prior.Roots)], bytes.Equal) {
			return conflict
		}
		for tag, digest := range p.Identities {
			if c.Identities[tag] != digest {
				return v.Failure{Code: v.VersionConflict}
			}
		}
		a, b := p.History, c.History
		for _, pair := range [][2]trust.Reference{{a.Root, b.Root}, {a.Timestamp, b.Timestamp}, {a.Snapshot, b.Snapshot}, {a.Targets, b.Targets}} {
			if pair[1].Version < pair[0].Version {
				return v.Failure{Code: v.CatalogRollback}
			}
			if pair[1].Version == pair[0].Version && pair[1] != pair[0] {
				return conflict
			}
		}
	}
	return nil
}

// A transaction never owns the protected branch. It can append only if the
// server atomically accepts the observed head. Checksum and parent links
// make removal or substitution of previous identities detectable on a cold job.
type Transaction struct {
	src        source
	base       head
	digest     string
	before     ledger
	next       ledger
	deadlines  map[string]time.Time
	engineTime time.Time
	changed    bool
}

func Open(ctx context.Context, now time.Time) (*Transaction, error) {
	return open(ctx, github{}, now)
}
func open(ctx context.Context, src source, now time.Time) (*Transaction, error) {
	if now.IsZero() {
		return nil, v.Failure{Code: v.ClockUncertain}
	}
	h, err := src.Head(ctx)
	if err != nil {
		return nil, err
	}
	if !evidence.Revision(h.SHA) {
		return nil, conflict
	}
	raw, err := src.Read(ctx, h.SHA)
	if err != nil {
		return nil, err
	}
	l, err := parse(raw, h)
	if err != nil {
		return nil, err
	}
	for id, p := range l.Products {
		if now.Before(p.Prior.Observed.Add(-5 * time.Minute)) {
			return nil, v.Failure{Code: v.ClockUncertain}
		}
		if p.Prior.Checkpoint.ID != id {
			return nil, conflict
		}
	}
	at, cur := h.SHA, l
	// Bound accidental or hostile histories. Re-anchor before 128 promotions.
	if cur.Sequence > maxPromotions {
		return nil, v.Failure{Code: v.RecoveryRequired}
	}
	for at != Genesis {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		old, err := src.Read(ctx, cur.Parent)
		if err != nil {
			return nil, err
		}
		if v.Digest(old) != cur.Previous {
			return nil, conflict
		}
		var link ledger
		if len(old) > ledgerLimit || json.Unmarshal(old, &link) != nil {
			return nil, conflict
		}
		prior, err := parse(old, head{cur.Parent, link.Parent})
		if err != nil {
			return nil, err
		}
		if err = extends(prior, cur); err != nil {
			return nil, err
		}
		at, cur = cur.Parent, prior
	}
	return &Transaction{src: src, base: h, digest: v.Digest(raw), before: l, next: ledger{Schema: 1, Sequence: l.Sequence + 1, Parent: h.SHA, Previous: v.Digest(raw), Products: maps.Clone(l.Products)}, deadlines: map[string]time.Time{}, engineTime: now}, nil
}
func (t *Transaction) Head() string       { return t.base.SHA }
func (t *Transaction) Has(id string) bool { _, ok := t.before.Products[id]; return ok }
func (t *Transaction) Changed() bool      { return t.changed }
func (t *Transaction) fresh(ctx context.Context, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(t.deadlines) == 0 {
		return missing
	}
	if now.Before(t.engineTime.Add(-5 * time.Minute)) {
		return v.Failure{Code: v.ClockUncertain}
	}
	for _, end := range t.deadlines {
		if !now.Before(end) {
			return v.Failure{Code: v.Expired}
		}
	}
	return nil
}

// Finish either checks a read-only decision or performs one conditional
// append. A lost acknowledgement is resolved by re-reading the protected head.
func (t *Transaction) Finish(ctx context.Context, expected string, now time.Time) (string, error) {
	started := time.Now()
	if err := t.fresh(ctx, now); err != nil {
		return "", err
	}
	if expected != "" && expected != t.base.SHA {
		return "", conflict
	}
	current, err := t.src.Head(ctx)
	if err != nil {
		return "", err
	}
	if current != t.base {
		return "", conflict
	}
	if expected == "" || !t.changed {
		return current.SHA, t.fresh(ctx, now.Add(time.Since(started)))
	}
	// Do not commit a revision that clean readers would refuse to traverse.
	if t.next.Sequence > maxPromotions {
		return "", v.Failure{Code: v.RecoveryRequired}
	}
	if err = extends(t.before, t.next); err != nil {
		return "", err
	}
	raw, err := json.Marshal(t.next)
	if err != nil || len(raw)+1 > ledgerLimit {
		return "", v.Failure{Code: v.SizeMismatch}
	}
	raw = append(raw, '\n')
	var roundtrip ledger
	if safejson.Decode(raw, &roundtrip) != nil {
		return "", invalid
	}
	if err = t.fresh(ctx, now.Add(time.Since(started))); err != nil {
		return "", err
	}
	sent := t.src.Append(ctx, expected, raw)
	if err = ctx.Err(); err != nil {
		return "", err
	}
	after, err := t.src.Head(ctx)
	if err != nil {
		return "", v.Failure{Code: v.RecoveryRequired}
	}
	if after == current {
		if sent != nil && errors.Is(sent, conflict) {
			return "", conflict
		}
		return "", v.Failure{Code: v.RecoveryRequired}
	}
	if after.Parent != expected {
		return "", conflict
	}
	check, err := t.src.Read(ctx, after.SHA)
	if err != nil {
		return "", v.Failure{Code: v.RecoveryRequired}
	}
	if !bytes.Equal(check, raw) {
		return "", conflict
	}
	return after.SHA, nil
}
