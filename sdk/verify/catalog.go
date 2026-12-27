package verify

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
)

const (
	Limit      = 1 << 20
	MaxFile    = 1 << 30
	MaxRecords = 64
)

var (
	ErrInvalid     = errors.New("invalid or unauthenticated release")
	ErrExpired     = errors.New("release expired")
	ErrNoTarget    = errors.New("no compatible release")
	ErrIntegrity   = errors.New("asset integrity failure")
	ErrUnavailable = errors.New("feed unavailable")
)

type Asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Release struct {
	Schema  int              `json:"schema"`
	ID      string           `json:"id"`
	Version string           `json:"version"`
	Expires time.Time        `json:"expires"`
	Targets map[string]Asset `json:"targets"`
}
type Envelope struct {
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}
type Catalog []Envelope

func Digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func ValidDigest(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
func (a Asset) Valid() bool {
	return ValidFile(a.Name) && a.Size > 0 && a.Size <= MaxFile && ValidDigest(a.SHA256)
}

func (r Release) Validate() error {
	if r.Schema != 1 || !ValidID(r.ID) || !ValidTag(r.Version) || r.Expires.IsZero() || len(r.Targets) == 0 {
		return failure(InvalidSchema)
	}
	names := map[string]bool{}
	for target, a := range r.Targets {
		if !ValidTarget(target) || !a.Valid() || names[strings.ToLower(a.Name)] {
			return failure(InvalidSchema)
		}
		names[strings.ToLower(a.Name)] = true
	}
	for target, a := range r.Targets {
		if !matchesName(target, a.Name) || strings.HasSuffix(target, "-mygo") && a.Size > Limit {
			return failure(TargetMismatch)
		}
		// After the last dual desktop release, never admit a legacy installer
		// through a generic catalog, including a correctly signed one.
		if r.ID == clipprofile.ID && clipprofile.NativeOnly(r.Version) &&
			a.Name != clipprofile.File(r.Version, clipprofile.MyGo, target) &&
			a.Name != clipprofile.File(r.Version, "dzc", target) {
			return failure(TargetMismatch)
		}
	}
	return nil
}

func Sign(r Release, key ed25519.PrivateKey) (Envelope, error) {
	if err := r.Validate(); err != nil {
		return Envelope{}, err
	}
	if len(key) != ed25519.PrivateKeySize {
		return Envelope{}, failure(InvalidSchema)
	}
	raw, err := json.Marshal(r)
	if err != nil || len(raw) > Limit {
		return Envelope{}, failure(InvalidSchema)
	}
	return Envelope{raw, ed25519.Sign(key, raw)}, nil
}

func (e Envelope) Verify(id string, key ed25519.PublicKey) (Release, error) {
	if len(key) != ed25519.PublicKeySize || len(e.Signature) != ed25519.SignatureSize || len(e.Payload) > Limit || !ed25519.Verify(key, e.Payload, e.Signature) {
		return Release{}, failure(BadSignature)
	}
	var r Release
	if safejson.Decode(e.Payload, &r) != nil || r.ID != id {
		return Release{}, failure(InvalidSchema)
	}
	if err := r.Validate(); err != nil {
		return Release{}, err
	}
	return r, nil
}

// Parse verifies the original payload bytes of every record, including expired
// records and targets other than the one currently requested.
func Parse(raw []byte, p Policy) (Catalog, []Release, error) {
	var catalog Catalog
	if err := p.Validate(); err != nil {
		return nil, nil, err
	}
	if len(raw) > Limit || safejson.Decode(raw, &catalog) != nil || len(catalog) == 0 || len(catalog) > MaxRecords {
		return nil, nil, failure(InvalidSchema)
	}
	seen := make(map[string]bool, len(catalog))
	records := make([]Release, 0, len(catalog))
	for _, e := range catalog {
		r, err := e.Verify(p.ID, p.Key)
		if err != nil {
			return nil, nil, err
		}
		if seen[r.Version] {
			return nil, nil, failure(InvalidSchema)
		}
		seen[r.Version] = true
		for target := range r.Targets {
			if len(p.Targets) > 0 && !slices.Contains(p.Targets, target) {
				return nil, nil, failure(TargetMismatch)
			}
			// The registered hybrid desktop has always selected MyGo. It may
			// not fall back to the other desktop or a standalone dzc archive.
			if p.ID == clipprofile.ID && p.Profile == "hybrid-v1" &&
				r.Targets[target].Name != clipprofile.File(r.Version, clipprofile.MyGo, target) {
				return nil, nil, failure(TargetMismatch)
			}
		}
		records = append(records, r)
	}
	return catalog, records, nil
}
