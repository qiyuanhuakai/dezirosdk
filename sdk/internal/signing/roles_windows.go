package signing

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
	"github.com/sigstore/sigstore/pkg/signature"
	"github.com/theupdateframework/go-tuf/v2/metadata"
)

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
func link(n int64, b []byte) *metadata.MetaFiles {
	h := sha256.Sum256(b)
	return &metadata.MetaFiles{Version: n, Length: int64(len(b)), Hashes: metadata.Hashes{"sha256": h[:]}}
}

type roles map[string]ed25519.PrivateKey

func (k roles) close() {
	for _, val := range k {
		clear(val)
	}
}
func (s vault) dailyKeys() (roles, error) {
	if err := restricted(filepath.Join(s.home(), "daily"), false); err != nil {
		return nil, err
	}
	k := roles{}
	for _, role := range daily {
		key, err := loadKey(s.home(), role)
		if err != nil {
			k.close()
			return nil, err
		}
		k[role] = key
	}
	return k, nil
}
func (k roles) issue(n int64, now time.Time, files []trust.BoundAsset) (trust.Bundle, error) {
	var b trust.Bundle
	if n < 1 || now.IsZero() || len(files) != len(targets) {
		return b, v.ErrInvalid
	}
	now = now.UTC().Truncate(time.Second)
	scope := metadata.Targets(now.AddDate(0, 6, 0))
	scope.Signed.Version = n
	r := v.Release{Schema: 1, ID: ID, Version: files[0].Binding.Version, Targets: map[string]v.Asset{}, Expires: now.AddDate(0, 6, 0)}
	for _, file := range files {
		x, a := file.Binding, file.Asset
		if x.ID != ID || x.Repo != v.Owner+ID || x.Version != r.Version || !a.Valid() || r.Targets[x.Target].Name != "" {
			return b, v.ErrInvalid
		}
		raw, err := json.Marshal(x)
		if err != nil {
			return b, err
		}
		hash, err := hex.DecodeString(a.SHA256)
		if err != nil {
			return b, err
		}
		target := metadata.TargetFile()
		target.Length = a.Size
		target.Hashes = metadata.Hashes{"sha256": hash}
		target.Custom = (*json.RawMessage)(&raw)
		scope.Signed.Targets[trust.AssetPath(ID, x.Version, x.Target, a.Name)] = target
		r.Targets[x.Target] = a
	}
	for _, t := range targets {
		if !r.Targets[t].Valid() {
			return b, v.ErrInvalid
		}
	}
	env, err := v.Sign(r, k["catalog"])
	if err != nil {
		return b, err
	}
	b.Catalog, err = json.Marshal(v.Catalog{env})
	if err != nil {
		return b, err
	}
	path := trust.CatalogPath(ID)
	scope.Signed.Targets[path], err = metadata.TargetFile().FromBytes(path, b.Catalog, "sha256")
	if err != nil {
		return b, err
	}
	b.Targets, err = sign(scope, k["targets"])
	if err != nil {
		return b, err
	}
	snap := metadata.Snapshot(now.AddDate(0, 3, 0))
	snap.Signed.Version = n
	snap.Signed.Meta["targets.json"] = link(n, b.Targets)
	b.Snapshot, err = sign(snap, k["snapshot"])
	if err != nil {
		return b, err
	}
	ts := metadata.Timestamp(now.Add(30 * 24 * time.Hour))
	ts.Signed.Version = n
	ts.Signed.Meta["snapshot.json"] = link(n, b.Snapshot)
	b.Timestamp, err = sign(ts, k["timestamp"])
	return b, err
}
