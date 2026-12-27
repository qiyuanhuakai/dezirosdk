// Package testrepo creates short-lived, local test metadata. The only signing
// keys it can use are generated in memory for one exercise. They cannot be
// imported, exported or used as production authorizations.
package testrepo

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

var invalid = v.Failure{Code: v.InvalidSchema}

type Exercise struct {
	keys   keys
	policy v.Policy
	now    time.Time
}

func New(id string, targets []string, now time.Time) (*Exercise, error) {
	p := v.Policy{ID: id, Repo: v.Owner + id, Profile: "portable-v1", Targets: slices.Clone(targets)}
	if len(p.Targets) == 0 || p.ValidateMatrix() != nil || now.IsZero() {
		return nil, invalid
	}
	k := keys{}
	if err := k.init(); err != nil {
		k.destroy()
		return nil, err
	}
	p.Key = k["catalog"].Public().(ed25519.PublicKey)
	return &Exercise{keys: k, policy: p, now: now.UTC().Truncate(time.Second)}, nil
}

func (e *Exercise) Close() { e.keys.destroy(); e.keys = nil }
func (e *Exercise) Policy() v.Policy {
	p := e.policy
	p.Targets = slices.Clone(p.Targets)
	p.Key = slices.Clone(p.Key)
	return p
}

type keys map[string]ed25519.PrivateKey

func (k keys) destroy() {
	for _, key := range k {
		clear(key)
	}
}
func (k keys) init() error {
	for _, role := range []string{"root", "targets", "snapshot", "timestamp", "catalog"} {
		_, priv, err := ed25519.GenerateKey(nil)
		if err != nil {
			return err
		}
		k[role] = priv
	}
	return nil
}
func sign[T metadata.Roles](m *metadata.Metadata[T], key ed25519.PrivateKey) ([]byte, error) {
	signer, err := signature.LoadED25519Signer(key)
	if err != nil {
		return nil, err
	}
	if _, err = m.Sign(signer); err != nil {
		return nil, err
	}
	return m.ToBytes(false)
}
func (e *Exercise) Anchor() ([]byte, error) {
	if e.keys == nil {
		return nil, invalid
	}
	k, now := e.keys, e.now
	root := metadata.Root(now.Add(24 * time.Hour))
	for _, role := range metadata.TOP_LEVEL_ROLE_NAMES {
		pub, err := metadata.KeyFromPublicKey(k[role].Public())
		if err != nil {
			return nil, err
		}
		if err = root.Signed.AddKey(pub, role); err != nil {
			return nil, err
		}
	}
	return sign(root, k["root"])
}

func linked(n int64, b []byte) *metadata.MetaFiles {
	h := sha256.Sum256(b)
	return &metadata.MetaFiles{Length: int64(len(b)), Version: n, Hashes: metadata.Hashes{"sha256": h[:]}}
}

func (e *Exercise) Snapshot(n int64, files []trust.BoundAsset) (trust.Bundle, error) {
	var b trust.Bundle
	if n < 1 || e.keys == nil || len(files) == 0 {
		return b, invalid
	}
	k, now, id := e.keys, e.now, e.policy.ID
	var list v.Catalog
	targets := metadata.Targets(now.Add(12 * time.Hour))
	targets.Signed.Version = n
	var tags []string
	records := map[string]v.Release{}
	for _, file := range files {
		a, binding := file.Asset, file.Binding
		if !a.Valid() || binding.Schema != 1 || binding.ID != id || binding.Repo != e.policy.Repo || !v.ValidTag(binding.Version) ||
			binding.Owner != "user" || binding.Component != "app" || binding.Variant != "native" ||
			!v.ValidFile(binding.Entry) || !slices.Contains(e.policy.Targets, binding.Target) {
			return b, invalid
		}
		rev, err := hex.DecodeString(binding.Revision)
		if err != nil || len(rev) != 20 || hex.EncodeToString(rev) != binding.Revision {
			return b, invalid
		}
		r, ok := records[binding.Version]
		if !ok {
			r = v.Release{Schema: 1, ID: id, Version: binding.Version, Expires: now.Add(10 * time.Hour), Targets: map[string]v.Asset{}}
			tags = append(tags, binding.Version)
		}
		if _, dup := r.Targets[binding.Target]; dup {
			return b, invalid
		}
		r.Targets[binding.Target] = a
		records[binding.Version] = r
		name := trust.AssetPath(id, binding.Version, binding.Target, a.Name)
		data, err := json.Marshal(binding)
		if err != nil {
			return b, err
		}
		digest, _ := hex.DecodeString(a.SHA256)
		tf := metadata.TargetFile()
		tf.Length = a.Size
		tf.Hashes = metadata.Hashes{"sha256": digest}
		tf.Custom = (*json.RawMessage)(&data)
		targets.Signed.Targets[name] = tf
	}
	for _, tag := range tags {
		r := records[tag]
		if len(r.Targets) != len(e.policy.Targets) {
			return b, v.Failure{Code: v.ProofMissing}
		}
		envelope, err := v.Sign(r, k["catalog"])
		if err != nil {
			return b, err
		}
		list = append(list, envelope)
	}
	var err error
	b.Catalog, err = json.Marshal(list)
	if err != nil {
		return b, err
	}
	path := trust.CatalogPath(id)
	targets.Signed.Targets[path], err = metadata.TargetFile().FromBytes(path, b.Catalog, "sha256")
	if err != nil {
		return b, err
	}
	b.Targets, err = sign(targets, k["targets"])
	if err != nil {
		return b, err
	}
	snap := metadata.Snapshot(now.Add(8 * time.Hour))
	snap.Signed.Version = n
	snap.Signed.Meta["targets.json"] = linked(n, b.Targets)
	b.Snapshot, err = sign(snap, k["snapshot"])
	if err != nil {
		return b, err
	}
	stamp := metadata.Timestamp(now.Add(4 * time.Hour))
	stamp.Signed.Version = n
	stamp.Signed.Meta["snapshot.json"] = linked(n, b.Snapshot)
	b.Timestamp, err = sign(stamp, k["timestamp"])
	return b, err
}
