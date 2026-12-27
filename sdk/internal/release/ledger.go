package release

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

const ledgerLimit = 16 << 20
const ledgerSuffix = ".ledger.json"

// The ledger lives with the protected signing identity, never in Pages output.
// All signed versions stay here, including records that expire out of the feed.
type ledger struct {
	Schema  int                        `json:"schema"`
	Key     string                     `json:"publicKey"`
	ID      string                     `json:"id"`
	Records map[string]verify.Envelope `json:"records"`
}

func exclusive(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}

func Init(seed string) (string, error) {
	if seed == "" {
		return "", errors.New("missing key path")
	}
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		return "", err
	}
	encoded := base64.StdEncoding.EncodeToString(pub)
	b, err := json.Marshal(ledger{Schema: 1, Key: encoded, Records: map[string]verify.Envelope{}})
	if err != nil {
		return "", err
	}
	if err := exclusive(seed, priv.Seed()); err != nil {
		return "", err
	}
	if err := exclusive(seed+ledgerSuffix, b); err != nil {
		_ = os.Remove(seed)
		return "", err
	}
	return encoded, nil
}

type Candidate struct {
	ID, Tag, Seed, Out string
	Days               int
	Files              map[string]string
}

// SignCandidate is a local v1 candidate writer. It cannot promote metadata,
// upload files, or replace a version's immutable target set.
func SignCandidate(ctx context.Context, c Candidate, now time.Time) (string, error) {
	if !verify.ValidID(c.ID) || !verify.ValidTag(c.Tag) || c.Seed == "" || c.Out == "" || c.Days < 1 || c.Days > 365 || len(c.Files) == 0 || now.IsZero() {
		return "", verify.ErrInvalid
	}
	r := verify.Release{Schema: 1, ID: c.ID, Version: c.Tag, Expires: now.UTC().AddDate(0, 0, c.Days).Truncate(time.Second), Targets: map[string]verify.Asset{}}
	for target, path := range c.Files {
		if !verify.ValidTarget(target) {
			return "", verify.ErrInvalid
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if strings.HasSuffix(target, "-portable") {
			ev, err := artifact.Inspect(ctx, path, target)
			if err != nil {
				return "", err
			}
			if ev.Binary.Module != "" && ev.Binary.Module != verify.ModulePrefix+c.ID {
				return "", verify.Failure{Code: verify.TargetMismatch}
			}
			if ev.Binary.Modified != nil && *ev.Binary.Modified {
				return "", verify.Failure{Code: verify.ProofMissing}
			}
			if ev.Binary.Version != "" && ev.Binary.Version != "(devel)" && ev.Binary.Version != c.Tag {
				return "", verify.Failure{Code: verify.TargetMismatch}
			}
			r.Targets[target] = ev.Asset
		} else {
			asset, err := artifact.Measure(ctx, path)
			if err != nil {
				return "", err
			}
			r.Targets[target] = asset
		}
	}
	if err := r.Validate(); err != nil {
		return "", err
	}
	return commit(ctx, c, r, now)
}
func commit(ctx context.Context, c Candidate, r verify.Release, now time.Time) (string, error) {
	file := c.Seed + ledgerSuffix
	unlock, err := fsx.Lock(file + ".lock")
	if err != nil {
		return "", err
	}
	defer unlock()
	seed, err := fsx.Read(c.Seed, ed25519.SeedSize)
	if err != nil || len(seed) != ed25519.SeedSize {
		return "", errors.New("missing or invalid signing seed")
	}
	k := ed25519.NewKeyFromSeed(seed)
	clear(seed)
	defer clear(k)
	pub := k.Public().(ed25519.PublicKey)
	rule := verify.V1(c.ID, pub)
	raw, err := fsx.Read(file, ledgerLimit)
	var state ledger
	if err != nil || safejson.Decode(raw, &state) != nil || state.Schema != 1 || state.Records == nil || state.Key != base64.StdEncoding.EncodeToString(pub) ||
		state.ID == "" && len(state.Records) != 0 || state.ID != "" && state.ID != c.ID {
		return "", errors.New("missing, invalid or unrelated signing ledger; restore the authoritative copy")
	}
	state.ID = c.ID
	existing := map[string]verify.Release{}
	for tag, e := range state.Records {
		record, err := e.Verify(c.ID, pub)
		if err != nil || record.Version != tag {
			return "", errors.New("damaged ledger record")
		}
		existing[tag] = record
	}
	if prior, ok := existing[c.Tag]; ok && !maps.Equal(prior.Targets, r.Targets) {
		return "", verify.Failure{Code: verify.VersionConflict}
	}
	dst := filepath.Join(c.Out, c.ID+".json")
	current, err := fsx.Read(dst, verify.Limit)
	if err == nil {
		_, prev, err := verify.Parse(current, rule)
		if err != nil {
			return "", err
		}
		for _, old := range prev {
			if !maps.Equal(existing[old.Version].Targets, old.Targets) {
				return "", verify.Failure{Code: verify.VersionConflict}
			}
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// Renewal may extend freshness but may not shorten a live record.
	if r.Expires.After(existing[c.Tag].Expires) {
		signed, err := verify.Sign(r, k)
		if err != nil {
			return "", err
		}
		state.Records[c.Tag] = signed
		existing[c.Tag] = r
	}
	tags := slices.SortedFunc(maps.Keys(existing), func(a, b string) int { return semver.Compare(b, a) })
	var catalog verify.Catalog
	for _, tag := range tags {
		if now.Before(existing[tag].Expires) {
			catalog = append(catalog, state.Records[tag])
		}
	}
	b, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		return "", err
	}
	b = append(b, '\n')
	d, err := (verify.Engine{}).Evaluate(ctx, verify.Request{Action: verify.Inspect, Policy: rule, Catalog: b, Now: now})
	if err != nil {
		return "", err
	}
	if d.Status != verify.Allow {
		return "", verify.Failure{Code: d.Code}
	}
	next, err := json.Marshal(state)
	if err != nil || len(next) > ledgerLimit {
		return "", errors.New("signing ledger limit exceeded")
	}
	// Reserve the identity first. If staging fails the exact same bytes are
	// retriable, and a new output directory cannot bypass this reservation.
	if err = fsx.Write(file, next, 0600); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err = fsx.Write(dst, b, 0644); err != nil {
		return "", err
	}
	return dst, nil
}
