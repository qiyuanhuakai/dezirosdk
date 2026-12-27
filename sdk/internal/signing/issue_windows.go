package signing

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/promotion"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type Receipt struct {
	Product  string    `json:"product"`
	Version  string    `json:"version"`
	Base     string    `json:"base"`
	Sequence int64     `json:"sequence"`
	Until    time.Time `json:"validUntil"`
	Snapshot string    `json:"snapshotSHA256"`
	Assets   int       `json:"assets"`
}
type reserved struct {
	Last       int64             `json:"last"`
	Identities map[string]string `json:"versions"`
}

func (s vault) reserve(dir string, prior *trust.Prior, tag, digest string) (int64, error) {
	name := filepath.Join(dir, "sequence.json")
	history := reserved{Identities: map[string]string{}}
	b, err := fsx.Read(name, v.Limit)
	if err == nil {
		if safejson.Decode(b, &history) != nil || history.Identities == nil || history.Last < 1 {
			return 0, unsafeVault
		}
	} else if !os.IsNotExist(err) {
		return 0, unsafeVault
	}
	if prior != nil {
		h := prior.Checkpoint.History
		history.Last = max(history.Last, h.Timestamp.Version, h.Snapshot.Version, h.Targets.Version)
	}
	if old, ok := history.Identities[tag]; ok && old != digest {
		return 0, v.Failure{Code: v.VersionConflict}
	}
	history.Last++
	if history.Last <= 0 {
		return 0, unsafeVault
	}
	history.Identities[tag] = digest
	data, err := json.Marshal(history)
	if err != nil || len(data) > v.Limit {
		return 0, unsafeVault
	}
	// Reserve before any material can leave the signer. A failed export can
	// leave a harmless gap, but can never reuse a signed role sequence.
	if err = fsx.Write(name, data, 0600); err != nil {
		return 0, err
	}
	return history.Last, nil
}
func Issue(ctx context.Context, tag, assets, out string) (Receipt, error) {
	var empty Receipt
	s, err := config()
	if err != nil {
		return empty, err
	}
	p, err := s.public()
	if err != nil {
		return empty, err
	}
	files, err := promotion.PrepareCanvas(ctx, p.Policy, tag, assets)
	if err != nil {
		return empty, err
	}
	dir := filepath.Join(s.home(), "issued")
	if err = restricted(dir, false); err != nil {
		return empty, err
	}
	unlock, err := fsx.Lock(filepath.Join(dir, "signing.dz-lock"))
	if err != nil {
		return empty, err
	}
	defer unlock()
	tx, err := promotion.Open(ctx, time.Now().UTC())
	if err != nil {
		return empty, err
	}
	prior := tx.SigningHistory(ID)
	if prior != nil && (prior.Checkpoint.Policy != p.Policy.Digest() || prior.Checkpoint.Anchor != v.Digest(p.Anchor)) {
		return empty, v.Failure{Code: v.PolicyChanged}
	}
	data, err := json.Marshal(files)
	if err != nil {
		return empty, err
	}
	seq, err := s.reserve(dir, prior, tag, v.Digest(data))
	if err != nil {
		return empty, err
	}
	keys, err := s.dailyKeys()
	if err != nil {
		return empty, err
	}
	b, err := keys.issue(seq, time.Now(), files)
	keys.close()
	if err != nil {
		return empty, err
	}
	checked, err := trust.Publication(ctx, p.Policy, p.Anchor, b, prior, time.Now().UTC())
	if err != nil {
		return empty, err
	}
	// Emit only signed public roles. No verification receipt enters a bundle.
	err = fsx.FreshDir(out, func(temp string) error {
		dest := filepath.Join(temp, ID)
		if err := os.Mkdir(dest, 0755); err != nil {
			return err
		}
		for name, raw := range map[string][]byte{"catalog.json": b.Catalog, "timestamp.json": b.Timestamp, "snapshot.json": b.Snapshot, "targets.json": b.Targets} {
			if err := fsx.Write(filepath.Join(dest, name), raw, 0644); err != nil {
				return err
			}
		}
		copy, err := trust.ReadBundle(dest)
		if err != nil {
			return err
		}
		if _, err = trust.Publication(ctx, p.Policy, p.Anchor, copy, prior, time.Now().UTC()); err != nil {
			return err
		}
		return ctx.Err()
	})
	if err != nil {
		return empty, err
	}
	return Receipt{Product: ID, Version: tag, Base: tx.Head(), Sequence: seq, Until: checked.ValidUntil, Snapshot: checked.Checkpoint.History.Snapshot.SHA256, Assets: len(files)}, nil
}
