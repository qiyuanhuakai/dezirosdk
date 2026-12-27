// Package rehearsal assembles a local-only, single-product static mirror.
// It has no signing keys, network access, deployment, or installer handoff.
package rehearsal

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

const maxReceipt = 24 << 20
const Empty = "empty"
const scope = "local_rehearsal"

var (
	conflict = v.Failure{Code: v.CatalogConflict}
	mismatch = v.Failure{Code: v.TargetMismatch}
	invalid  = v.Failure{Code: v.InvalidSchema}
)

type head struct {
	Schema   int    `json:"schema"`
	ID       string `json:"id"`
	Revision string `json:"revision"`
}
type receipt struct {
	Schema     int                   `json:"schema"`
	Scope      string                `json:"scope"`
	TextDemo   bool                  `json:"textDemo"`
	Checkpoint trust.Checkpoint      `json:"checkpoint"`
	ValidUntil time.Time             `json:"validUntil"`
	Targets    []trust.BoundAsset    `json:"targets"`
	References map[string]references `json:"inputs,omitempty"`
	Objects    map[string]string     `json:"objects"`
}

func directory(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return invalid
	}
	return nil
}

func readHead(dir, id string) (string, error) {
	raw, err := fsx.Read(filepath.Join(dir, "head.json"), 4096)
	if errors.Is(err, os.ErrNotExist) {
		return Empty, nil
	}
	if err != nil {
		return "", err
	}
	var h head
	if safejson.Decode(raw, &h) != nil || h.Schema != 1 || h.ID != id || !v.ValidDigest(h.Revision) {
		return "", conflict
	}
	return h.Revision, nil
}

// Verify the entire immutable tree, including the absence of extra files.
// No path supplied by a receipt is used to read outside this tree.
func readRevision(ctx context.Context, dir, rev string) (receipt, error) {
	var r receipt
	root := filepath.Join(dir, "revisions", rev)
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() {
		return r, conflict
	}
	raw, err := fsx.Read(filepath.Join(root, "receipt.json"), maxReceipt)
	if err != nil || v.Digest(raw) != rev || safejson.Decode(raw, &r) != nil || r.Schema != 1 || r.Scope != scope || r.ValidUntil.IsZero() || len(r.Objects) < 5 || len(r.Objects) > 69 || len(r.Targets) == 0 {
		return r, conflict
	}
	allowed := map[string]string{"receipt.json": rev}
	parents := map[string]bool{".": true}
	for path, digest := range r.Objects {
		if !fs.ValidPath(path) || path == "." || !v.ValidDigest(digest) {
			return r, conflict
		}
		local, err := filepath.Localize("site/" + path)
		if err != nil {
			return r, conflict
		}
		allowed[local] = digest
		for parent := filepath.Dir(local); parent != "."; parent = filepath.Dir(parent) {
			parents[parent] = true
		}
	}
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return conflict
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return conflict
		}
		if d.IsDir() {
			if !parents[rel] {
				return conflict
			}
			return nil
		}
		want, ok := allowed[rel]
		if !ok || !d.Type().IsRegular() {
			return conflict
		}
		delete(allowed, rel)
		if rel == "receipt.json" {
			return nil
		}
		data, err := fsx.Read(path, v.Limit)
		if err != nil || v.Digest(data) != want {
			return conflict
		}
		return nil
	})
	if err != nil {
		return r, err
	}
	if len(allowed) != 0 {
		return r, conflict
	}
	return r, nil
}

func prepare(ctx context.Context, dir string, plan trust.Repository, refs map[string]references, demo bool) (string, error) {
	record := receipt{Schema: 1, Scope: scope, TextDemo: demo, Checkpoint: plan.Checkpoint,
		ValidUntil: plan.ValidUntil, Targets: plan.Assets, References: refs, Objects: map[string]string{}}
	for path, b := range plan.Objects {
		record.Objects[path] = v.Digest(b)
	}
	raw, err := json.Marshal(record)
	if err != nil || len(raw) > maxReceipt {
		return "", invalid
	}
	rev := v.Digest(raw)
	dst := filepath.Join(dir, "revisions", rev)
	if _, err := os.Lstat(dst); errors.Is(err, os.ErrNotExist) {
		err = fsx.FreshDir(dst, func(tmp string) error {
			for _, path := range slices.Sorted(maps.Keys(plan.Objects)) {
				if err := ctx.Err(); err != nil {
					return err
				}
				local, err := filepath.Localize("site/" + path)
				if err != nil {
					return invalid
				}
				if err := fsx.Write(filepath.Join(tmp, local), plan.Objects[path], 0600); err != nil {
					return err
				}
			}
			return fsx.Write(filepath.Join(tmp, "receipt.json"), raw, 0600)
		})
		if err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	// This also validates a revision left behind by an interrupted attempt.
	if _, err = readRevision(ctx, dir, rev); err != nil {
		return "", err
	}
	return rev, nil
}
