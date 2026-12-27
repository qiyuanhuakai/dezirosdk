// Package trust implements the Deziro v2 portable profile using
// go-tuf trusted metadata. A protected host supplies the initial root, product
// policy, clock and durable private state directory, separately from the bundle.
package trust

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata/trustedmetadata"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const maxState = 16 << 20
const maxRoots = 64
const maxRootBytes = 128 << 10

type Config struct {
	InitialRoot []byte
	Policy      verify.Policy
	StateDir    string
}

// Bundle uses standard TUF roles, with the v1 catalog bound as a target.
// Roots contains sequential, dual-signed rotations. A missing v2 role is fatal.
type Bundle struct {
	Roots                                 [][]byte
	Timestamp, Snapshot, Targets, Catalog []byte
}

type Reference struct {
	Version int64  `json:"version"`
	SHA256  string `json:"sha256"`
}
type History struct {
	Root      Reference `json:"root"`
	Timestamp Reference `json:"timestamp"`
	Snapshot  Reference `json:"snapshot"`
	Targets   Reference `json:"targets"`
}

type state struct {
	Schema       int               `json:"schema"`
	ID           string            `json:"id"`
	Anchor       string            `json:"anchor"`
	Roots        [][]byte          `json:"roots,omitempty"`
	History      History           `json:"history"`
	Observed     time.Time         `json:"observed"`
	Versions     map[string]string `json:"versions"`
	PolicyDigest string            `json:"policyDigest"`
}

func (c Config) file() string { return filepath.Join(c.StateDir, c.Policy.ID+".trusted.json") }

func (c Config) validate() error {
	if c.StateDir == "" || c.Policy.Profile != "" && c.Policy.Profile != "portable-v1" || len(c.Policy.Targets) == 0 || len(c.InitialRoot) == 0 || len(c.InitialRoot) > maxRootBytes {
		return invalid
	}
	// Even a caller supplying an untyped v1 policy is requesting a portable
	// application here. Keep the original policy digest for persisted history.
	p := c.Policy
	p.Profile = "portable-v1"
	return p.Validate()
}
func (c Config) load() (state, error) {
	b, err := fsx.Read(c.file(), maxState)
	var prev state
	if err != nil {
		return prev, err
	}
	if safejson.Decode(b, &prev) != nil || prev.Schema != 1 || prev.ID != c.Policy.ID || prev.Anchor != verify.Digest(c.InitialRoot) || len(prev.Roots) > maxRoots || prev.Versions == nil || prev.History.Root.Version < 1 || !verify.ValidDigest(prev.History.Root.SHA256) || prev.Observed.IsZero() {
		return prev, conflict
	}
	h := prev.History
	for _, ref := range []Reference{h.Timestamp, h.Snapshot, h.Targets} {
		if ref.Version == 0 && ref.SHA256 == "" && len(prev.Versions) == 0 && len(prev.Roots) > 0 {
			continue
		}
		if ref.Version < 1 || !verify.ValidDigest(ref.SHA256) || len(prev.Versions) == 0 {
			return prev, conflict
		}
	}
	for tag, digest := range prev.Versions {
		if !verify.ValidTag(tag) || !verify.ValidDigest(digest) {
			return prev, conflict
		}
	}
	return prev, nil
}

func (c Config) save(s state) error {
	b, err := json.Marshal(s)
	if err != nil || len(b) > maxState {
		return errors.New("trusted state exceeds size limit")
	}
	return fsx.Write(c.file(), b, 0600)
}

var (
	invalid      = verify.Failure{Code: verify.InvalidSchema}
	conflict     = verify.Failure{Code: verify.CatalogConflict}
	expired      = verify.Failure{Code: verify.Expired}
	badSignature = verify.Failure{Code: verify.BadSignature}
	mismatch     = verify.Failure{Code: verify.TargetMismatch}
)

func updateRef(prev *Reference, version int64, raw []byte) error {
	if version < 1 {
		return invalid
	}
	ref := Reference{Version: version, SHA256: verify.Digest(raw)}
	if version < prev.Version {
		return verify.Failure{Code: verify.CatalogRollback}
	}
	if version == prev.Version && ref.SHA256 != prev.SHA256 {
		return conflict
	}
	*prev = ref
	return nil
}

func (c Config) roots(prev *state, rotations [][]byte, now time.Time, get getter) (*trustedmetadata.TrustedMetadata, error) {
	if !rootShape(c.InitialRoot) {
		return nil, invalid
	}
	trusted, err := trustedmetadata.New(c.InitialRoot)
	if err != nil {
		return nil, badSignature
	}
	trusted.RefTime = now
	last := c.InitialRoot
	for _, raw := range prev.Roots {
		if !rootShape(raw) {
			return nil, conflict
		}
		if _, err := trusted.UpdateRoot(raw); err != nil {
			return nil, conflict
		}
		last = raw
	}
	if err := updateRef(&prev.History.Root, trusted.Root.Signed.Version, last); err != nil {
		return nil, err
	}
	if len(rotations) > maxRoots {
		return nil, invalid
	}
	for i := 0; get != nil || i < len(rotations); i++ {
		var raw []byte
		expected := trusted.Root.Signed.Version + 1
		if expected <= 0 {
			return nil, invalid
		}
		if get != nil {
			raw, err = get("roots/"+versioned(expected, "root.json"), maxRootBytes)
			if errors.Is(err, missing) {
				break
			}
			if err != nil {
				return nil, err
			}
		} else {
			raw = rotations[i]
		}
		if !rootShape(raw) {
			return nil, invalid
		}
		next, err := rootVersion(raw)
		if err != nil {
			return nil, invalid
		}
		if get != nil && next != expected {
			return nil, conflict
		}
		if next <= trusted.Root.Signed.Version {
			// Static bundles may include previously verified rotations.
			found := false
			for _, stored := range prev.Roots {
				if slices.Equal(raw, stored) {
					found = true
					break
				}
			}
			if !found {
				return nil, conflict
			}
			continue
		}
		if len(prev.Roots) >= maxRoots {
			return nil, invalid
		}
		if _, err := trusted.UpdateRoot(raw); err != nil {
			return nil, badSignature
		}
		if err := updateRef(&prev.History.Root, trusted.Root.Signed.Version, raw); err != nil {
			return nil, err
		}
		prev.Roots = append(prev.Roots, slices.Clone(raw))
		// Persist each authenticated rotation even if a later role is invalid.
		// Revoked keys must not regain authority after a failed refresh.
		// A publication review is side-effect free. Its state is committed
		// only by the protected remote compare-and-swap, never by a runner.
		if c.StateDir != "" {
			if err := c.save(*prev); err != nil {
				return nil, err
			}
		}
	}
	if !now.Before(trusted.Root.Signed.Expires) {
		return nil, expired
	}
	return trusted, nil
}

// Verified is process-local. Its public report does not carry the catalog or
// replace the stored history. A new refresh invalidates older handles.
type Verified struct {
	config  Config
	history History
	reviewed
	observed time.Time
}

func (s *Verified) History() History      { return s.history }
func (s *Verified) ValidUntil() time.Time { return s.until }
func (s *Verified) Current(now time.Time) error {
	if s == nil || s.view == nil {
		return invalid
	}
	if !now.Before(s.until) {
		return expired
	}
	if now.Before(s.observed.Add(-5 * time.Minute)) {
		return verify.Failure{Code: verify.ClockUncertain}
	}
	h, err := s.config.load()
	if err != nil {
		return err
	}
	if h.History != s.history || h.PolicyDigest != s.config.Policy.Digest() {
		return verify.Failure{Code: verify.SessionStale}
	}
	if now.Before(h.Observed.Add(-5 * time.Minute)) {
		return verify.Failure{Code: verify.ClockUncertain}
	}
	return nil
}

func (s *Verified) Discover(ctx context.Context, current, target string, preview bool, now time.Time) (verify.Decision, error) {
	_, d, err := s.Select(ctx, current, target, preview, now)
	return d, err
}

// Select reuses the authenticated catalog while enforcing the latest durable
// history, freshness and the earliest role expiry for this particular choice.
func (s *Verified) Select(ctx context.Context, current, target string, preview bool, now time.Time) (verify.Selection, verify.Decision, error) {
	if err := s.Current(now); err != nil {
		return verify.Selection{}, verify.Decision{Action: verify.Discover, Status: verify.Deny, Code: verify.CodeOf(err)}, err
	}
	return s.view.Select(ctx, current, target, preview, now, s.until)
}

// Refresh verifies a complete product bundle and commits its history only after
// all covered targets match. The state directory must outlive cache cleanups.
func (c Config) Refresh(ctx context.Context, b Bundle, now time.Time) (*Verified, error) {
	return c.refresh(ctx, b, now, nil, nil)
}

func (c Config) refresh(ctx context.Context, b Bundle, now time.Time, get getter, review *RepositoryReview) (*Verified, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	if now.IsZero() {
		return nil, verify.Failure{Code: verify.ClockUncertain}
	}
	c.InitialRoot = slices.Clone(c.InitialRoot)
	c.Policy.Targets = slices.Clone(c.Policy.Targets)
	c.Policy.Key = slices.Clone(c.Policy.Key)
	if err := os.MkdirAll(c.StateDir, 0700); err != nil {
		return nil, err
	}
	unlock, err := fsx.Lock(c.file() + ".lock")
	if err != nil {
		return nil, err
	}
	defer unlock()
	prev, err := c.load()
	if os.IsNotExist(err) {
		if review != nil && review.Previous != nil {
			return nil, conflict
		}
		prev = state{Schema: 1, ID: c.Policy.ID, Anchor: verify.Digest(c.InitialRoot), Versions: map[string]string{}}
	} else if err != nil {
		return nil, err
	}
	if review != nil && review.Previous != nil && !review.covers(prev, c.Policy.Digest()) {
		return nil, conflict
	}
	if now.Before(prev.Observed.Add(-5 * time.Minute)) {
		return nil, verify.Failure{Code: verify.ClockUncertain}
	}
	if now.After(prev.Observed) {
		prev.Observed = now.UTC()
	}
	trusted, err := c.roots(&prev, b.Roots, now, get)
	if err != nil {
		return nil, err
	}
	checked, err := validate(ctx, trusted, &prev, c.Policy, &b, now, get)
	if err != nil {
		return nil, err
	}
	if review != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := review.Inspect(ctx, layout(c, prev, b, checked)); err != nil {
			return nil, err
		}
	}
	if get != nil || review != nil {
		end := time.Now().UTC()
		if !end.Before(checked.until) {
			return nil, expired
		}
		if end.Before(prev.Observed.Add(-5 * time.Minute)) {
			return nil, verify.Failure{Code: verify.ClockUncertain}
		}
		if end.After(prev.Observed) {
			prev.Observed = end
		}
	}
	prev.PolicyDigest = c.Policy.Digest()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := c.save(prev); err != nil {
		return nil, err
	}
	return &Verified{config: c, history: prev.History, reviewed: checked, observed: prev.Observed}, nil
}
