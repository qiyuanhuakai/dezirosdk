package trust

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/theupdateframework/go-tuf/v2/metadata"
	"github.com/theupdateframework/go-tuf/v2/metadata/trustedmetadata"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Binding is stored in the corresponding TUF target's signed custom metadata.
// The v2 pilot is intentionally scoped to user-owned native portable applications.
type Binding struct {
	Schema    int    `json:"schema"`
	ID        string `json:"id"`
	Repo      string `json:"repo"`
	Component string `json:"component"`
	Variant   string `json:"variant"`
	Owner     string `json:"owner"`
	Version   string `json:"version"`
	Target    string `json:"target"`
	Revision  string `json:"revision"`
	Entry     string `json:"entry"`
}

func CatalogPath(id string) string { return "updates/v1/" + id + ".json" }
func AssetPath(id, version, target, name string) string {
	return "products/" + id + "/" + version + "/" + target + "/" + name
}

func rootVersion(raw []byte) (int64, error) {
	var root struct {
		Signed struct {
			Version int64 `json:"version"`
		} `json:"signed"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return 0, err
	}
	return root.Signed.Version, nil
}

func rootShape(raw []byte) bool {
	if len(raw) > maxRootBytes || !safejson.Unique(raw) {
		return false
	}
	r, err := metadata.Root().FromBytes(raw)
	if err != nil || r.Signed.Version < 1 || !r.Signed.ConsistentSnapshot || r.Signed.Type != metadata.ROOT ||
		len(r.Signed.Roles) != len(metadata.TOP_LEVEL_ROLE_NAMES) || len(r.UnrecognizedFields) != 0 || len(r.Signed.UnrecognizedFields) != 0 {
		return false
	}
	// These bytes can be embedded into a generated public application. Reject
	// extra key fields, unused key material and non-public PEM trailing data.
	for _, sig := range r.Signatures {
		if !verify.ValidDigest(sig.KeyID) || len(sig.UnrecognizedFields) != 0 {
			return false
		}
	}
	used := map[string]bool{}
	for _, role := range metadata.TOP_LEVEL_ROLE_NAMES {
		keys := r.Signed.Roles[role]
		if keys == nil || keys.Threshold < 1 || len(keys.KeyIDs) < keys.Threshold || len(keys.UnrecognizedFields) != 0 {
			return false
		}
		for _, id := range keys.KeyIDs {
			if used[id] || r.Signed.Keys[id] == nil {
				return false
			}
			k := r.Signed.Keys[id]
			if len(k.UnrecognizedFields) != 0 || len(k.Value.UnrecognizedFields) != 0 {
				return false
			}
			pub, err := k.ToPublicKey()
			if err != nil {
				return false
			}
			canonical, err := metadata.KeyFromPublicKey(pub)
			if err != nil || canonical.Type != k.Type || canonical.Scheme != k.Scheme || canonical.Value.PublicKey != k.Value.PublicKey {
				return false
			}
			derived, err := k.ID()
			if err != nil || derived != id {
				return false
			}
			used[id] = true
		}
	}
	return len(used) == len(r.Signed.Keys)
}

// ValidateAnchor checks the host-provided root's structure and self-signature.
// The host must obtain these bytes independently of the update server. An old
// root may still authenticate a sequence of rotations before expiry is checked.
func ValidateAnchor(raw []byte) error {
	if !rootShape(raw) {
		return invalid
	}
	if _, err := trustedmetadata.New(raw); err != nil {
		return badSignature
	}
	return nil
}

func tufError(err error) error {
	var exp *metadata.ErrExpiredMetadata
	var version *metadata.ErrBadVersionNumber
	switch {
	case errors.As(err, &exp):
		return expired
	case errors.As(err, &version):
		return conflict
	default:
		return badSignature
	}
}

type reviewed struct {
	until  time.Time
	view   *verify.CatalogView
	assets []BoundAsset
}

func validate(ctx context.Context, t *trustedmetadata.TrustedMetadata, prev *state, p verify.Policy, b *Bundle, now time.Time, get getter) (reviewed, error) {
	var zero reviewed
	var err error
	b.Timestamp, err = roleBytes(get, b.Timestamp, "timestamp.json", verify.Limit)
	if err != nil {
		return zero, err
	}
	if !safejson.Unique(b.Timestamp) {
		return zero, invalid
	}
	timestamp, err := t.UpdateTimestamp(b.Timestamp)
	if err != nil {
		return zero, tufError(err)
	}
	if err = updateRef(&prev.History.Timestamp, timestamp.Signed.Version, b.Timestamp); err != nil {
		return zero, err
	}
	b.Snapshot, err = linkedRole(get, b.Snapshot, timestamp.Signed.Meta, "snapshot.json")
	if err != nil {
		return zero, err
	}
	if !safejson.Unique(b.Snapshot) {
		return zero, invalid
	}
	snapshot, err := t.UpdateSnapshot(b.Snapshot, false)
	if err != nil {
		return zero, tufError(err)
	}
	if err = updateRef(&prev.History.Snapshot, snapshot.Signed.Version, b.Snapshot); err != nil {
		return zero, err
	}
	b.Targets, err = linkedRole(get, b.Targets, snapshot.Signed.Meta, "targets.json")
	if err != nil {
		return zero, err
	}
	if !safejson.Unique(b.Targets) {
		return zero, invalid
	}
	targets, err := t.UpdateTargets(b.Targets)
	if err != nil {
		return zero, tufError(err)
	}
	if targets.Signed.Delegations != nil {
		return zero, invalid
	}
	if err = updateRef(&prev.History.Targets, targets.Signed.Version, b.Targets); err != nil {
		return zero, err
	}
	idx := targets.Signed.Targets[CatalogPath(p.ID)]
	if idx == nil || idx.Length < 1 || len(idx.Hashes["sha256"]) != 32 {
		return zero, mismatch
	}
	b.Catalog, err = roleBytes(get, b.Catalog, catalogObject(idx.Hashes["sha256"]), idx.Length)
	if err != nil {
		return zero, err
	}
	if idx.VerifyLengthHashes(b.Catalog) != nil {
		return zero, verify.Failure{Code: verify.DigestMismatch}
	}
	decision, view, err := (verify.Engine{}).Review(ctx, verify.Request{Action: verify.Inspect, Policy: p, Catalog: b.Catalog, Now: now})
	if err != nil {
		return zero, err
	}
	if decision.Status != verify.Allow {
		return zero, verify.Failure{Code: decision.Code}
	}
	until := *decision.ValidUntil
	for _, exp := range []time.Time{t.Root.Signed.Expires, timestamp.Signed.Expires, snapshot.Signed.Expires, targets.Signed.Expires} {
		if !now.Before(exp) {
			return zero, expired
		}
		if exp.Before(until) {
			until = exp
		}
	}
	n := 1
	var assets []BoundAsset
	for _, r := range view.Records() {
		bindings := make(map[string]Binding, len(r.Targets))
		for target, asset := range r.Targets {
			f := targets.Signed.Targets[AssetPath(r.ID, r.Version, target, asset.Name)]
			if f == nil || f.Length != asset.Size || hex.EncodeToString(f.Hashes["sha256"]) != asset.SHA256 || f.Custom == nil {
				return zero, mismatch
			}
			var binding Binding
			if safejson.Decode(*f.Custom, &binding) != nil {
				return zero, invalid
			}
			rev, err := hex.DecodeString(binding.Revision)
			if err != nil || len(rev) != 20 || binding.Revision != strings.ToLower(binding.Revision) || !verify.ValidFile(binding.Entry) || binding.Schema != 1 || binding.ID != r.ID || binding.Repo != p.Repo ||
				binding.Version != r.Version || binding.Target != target || binding.Variant != "native" || binding.Component != "app" || binding.Owner != "user" {
				return zero, mismatch
			}
			bindings[target] = binding
			assets = append(assets, BoundAsset{Binding: binding, Asset: asset})
			n++
		}
		// Renewal may change expiry, never the archive, its entry point or
		// the provenance associated with an already observed version.
		raw, _ := json.Marshal(struct {
			Assets   map[string]verify.Asset `json:"assets"`
			Bindings map[string]Binding      `json:"bindings"`
		}{r.Targets, bindings})
		identity := verify.Digest(raw)
		if prev.Versions[r.Version] != "" && prev.Versions[r.Version] != identity {
			return zero, verify.Failure{Code: verify.VersionConflict}
		}
		prev.Versions[r.Version] = identity
	}
	if n != len(targets.Signed.Targets) {
		return zero, mismatch
	}
	return reviewed{until: until, view: view, assets: assets}, nil
}
