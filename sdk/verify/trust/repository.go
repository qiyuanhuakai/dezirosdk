package trust

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// BoundAsset is the pairing already checked against both the product's
// original catalog record and the signed TUF target metadata.
type BoundAsset struct {
	Binding Binding      `json:"binding"`
	Asset   verify.Asset `json:"asset"`
}

// Bound returns a copy of one authenticated identity for read-only comparison.
// A binding is never a download, handoff or installation capability.
func (s *Verified) Bound(tag, target string, now time.Time) (BoundAsset, error) {
	if err := s.Current(now); err != nil {
		return BoundAsset{}, err
	}
	for _, a := range s.assets {
		if a.Binding.Version == tag && a.Binding.Target == target {
			return a, nil
		}
	}
	return BoundAsset{}, verify.Failure{Code: verify.NoTarget}
}

// Checkpoint describes the minimum history needed to extend an existing
// local repository. It can only add constraints to the client's trust store.
type Checkpoint struct {
	ID         string            `json:"id"`
	Anchor     string            `json:"anchorSHA256"`
	Policy     string            `json:"policySHA256"`
	History    History           `json:"history"`
	Identities map[string]string `json:"identities"`
}

// Repository contains copies of the authenticated metadata. Objects is the
// complete static site layout for this one product, without private state.
// This value does not grant authority to install or publish anything.
type Repository struct {
	Checkpoint Checkpoint
	ValidUntil time.Time
	Objects    map[string][]byte
	Assets     []BoundAsset
}

type RepositoryReview struct {
	Previous *Checkpoint
	Inspect  func(context.Context, Repository) error
}

// ReviewRepository runs the local inspector while the trust history is locked.
// The inspector must not re-enter this store. A failure prevents committing
// snapshot and version identities. Authenticated root rotations still persist.
// Callers must check Current before switching their own active pointer.
func (c Config) ReviewRepository(ctx context.Context, b Bundle, review RepositoryReview) (*Verified, error) {
	if review.Inspect == nil {
		return nil, invalid
	}
	return c.refresh(ctx, b, time.Now().UTC(), nil, &review)
}

func (r RepositoryReview) covers(s state, policy string) bool {
	p := r.Previous
	if p.ID != s.ID || p.Anchor != s.Anchor || p.Policy != policy || s.PolicyDigest != policy || len(p.Identities) == 0 {
		return false
	}
	newer := func(got, min Reference) bool {
		return min.Version > 0 && verify.ValidDigest(min.SHA256) && (got.Version > min.Version || got == min)
	}
	if !newer(s.History.Root, p.History.Root) || !newer(s.History.Timestamp, p.History.Timestamp) ||
		!newer(s.History.Snapshot, p.History.Snapshot) || !newer(s.History.Targets, p.History.Targets) {
		return false
	}
	for tag, digest := range p.Identities {
		if !verify.ValidDigest(digest) || s.Versions[tag] != digest {
			return false
		}
	}
	return true
}

func layout(c Config, s state, b Bundle, checked reviewed) Repository {
	h := s.History
	prefix := "updates/v2/" + c.Policy.ID + "/"
	objects := map[string][]byte{
		prefix + "timestamp.json":                               slices.Clone(b.Timestamp),
		prefix + versioned(h.Snapshot.Version, "snapshot.json"): slices.Clone(b.Snapshot),
		prefix + versioned(h.Targets.Version, "targets.json"):   slices.Clone(b.Targets),
		prefix + verify.Digest(b.Catalog) + ".catalog.json":     slices.Clone(b.Catalog),
		CatalogPath(c.Policy.ID):                                slices.Clone(b.Catalog),
	}
	for _, root := range s.Roots {
		// All persisted rotations have just been replayed through go-tuf.
		version, _ := rootVersion(root)
		objects[prefix+"roots/"+versioned(version, "root.json")] = slices.Clone(root)
	}
	assets := slices.Clone(checked.assets)
	slices.SortFunc(assets, func(a, b BoundAsset) int {
		return cmp.Or(cmp.Compare(a.Binding.Version, b.Binding.Version), cmp.Compare(a.Binding.Target, b.Binding.Target))
	})
	return Repository{
		Checkpoint: Checkpoint{ID: s.ID, Anchor: s.Anchor, Policy: c.Policy.Digest(), History: h, Identities: maps.Clone(s.Versions)},
		ValidUntil: checked.until.UTC(), Objects: objects, Assets: assets,
	}
}
