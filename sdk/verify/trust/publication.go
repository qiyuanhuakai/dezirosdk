package trust

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/mod/semver"
)

// Prior is supplied by the protected history reader, never an incoming product
// or client cache. It includes identities for releases no longer in the feed.
type Prior struct {
	Checkpoint Checkpoint `json:"checkpoint"`
	Observed   time.Time  `json:"observed"`
	Roots      [][]byte   `json:"roots,omitempty"`
}

// Publication verifies a proposed repository from a fresh runner. There is no
// network fetch, on-disk trust mutation or publication authority at this layer.
// Replay all prior root rotations from the independent embedded public anchor.
// When a candidate is rejected the caller must not change the remote pointer.
func Publication(ctx context.Context, policy verify.Policy, anchor []byte, b Bundle, prior *Prior, now time.Time) (Repository, error) {
	if err := ctx.Err(); err != nil {
		return Repository{}, err
	}
	if policy.Profile != "portable-v1" || policy.ID == "deziro-offline-demo" || len(policy.Targets) == 0 || policy.Validate() != nil || len(anchor) == 0 || len(anchor) > maxRootBytes {
		return Repository{}, invalid
	}
	if now.IsZero() {
		return Repository{}, verify.Failure{Code: verify.ClockUncertain}
	}
	c := Config{Policy: policy, InitialRoot: anchor}
	s := state{Schema: 1, ID: policy.ID, Anchor: verify.Digest(anchor), PolicyDigest: policy.Digest(), Versions: map[string]string{}, Observed: now.UTC()}
	if prior != nil {
		p := prior.Checkpoint
		if p.ID != s.ID || p.Anchor != s.Anchor || p.Policy != s.PolicyDigest {
			return Repository{}, verify.Failure{Code: verify.PolicyChanged}
		}
		if prior.Observed.IsZero() || now.Before(prior.Observed.Add(-5*time.Minute)) {
			return Repository{}, verify.Failure{Code: verify.ClockUncertain}
		}
		if prior.Observed.After(now) {
			s.Observed = prior.Observed
		}
		if len(p.Identities) == 0 || len(prior.Roots) > maxRoots {
			return Repository{}, conflict
		}
		for tag, digest := range p.Identities {
			if !verify.ValidTag(tag) || !verify.ValidDigest(digest) {
				return Repository{}, conflict
			}
		}
		for _, r := range []Reference{p.History.Root, p.History.Timestamp, p.History.Snapshot, p.History.Targets} {
			if r.Version < 1 || !verify.ValidDigest(r.SHA256) {
				return Repository{}, conflict
			}
		}
		s.Versions = maps.Clone(p.Identities)
		s.History = p.History
		s.Roots = slices.Clone(prior.Roots)
		last := anchor
		if len(s.Roots) > 0 {
			last = s.Roots[len(s.Roots)-1]
		}
		if s.History.Root.SHA256 != verify.Digest(last) {
			return Repository{}, conflict
		}
	}
	t, err := c.roots(&s, b.Roots, now, nil)
	if err != nil {
		return Repository{}, err
	}
	review, err := validate(ctx, t, &s, policy, &b, now, nil)
	if err != nil {
		return Repository{}, err
	}
	if err = ctx.Err(); err != nil {
		return Repository{}, err
	}
	// A higher TUF sequence cannot silently put an older stable tag back at
	// the front of the stable feed. New stable releases also supersede previews.
	var stable, newest string
	for _, r := range review.view.Records() {
		if len(r.Targets) != len(policy.Targets) {
			return Repository{}, verify.Failure{Code: verify.ProofMissing}
		}
		if !now.Before(r.Expires) {
			return Repository{}, expired
		}
		if semver.Compare(r.Version, newest) > 0 {
			newest = r.Version
		}
		if semver.Prerelease(r.Version) == "" && semver.Compare(r.Version, stable) > 0 {
			stable = r.Version
		}
	}
	for tag := range s.Versions {
		if semver.Compare(tag, newest) > 0 || semver.Prerelease(tag) == "" && semver.Compare(tag, stable) > 0 {
			return Repository{}, verify.Failure{Code: verify.CatalogRollback}
		}
	}
	return layout(c, s, b, review), nil
}
