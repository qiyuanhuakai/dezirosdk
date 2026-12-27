package promotion

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
	"golang.org/x/mod/semver"
)

// PrepareCanvas reviews a complete attested Actions bundle before signing.
// Publication still requires a separate public read-back in Transaction.Review.
func PrepareCanvas(ctx context.Context, p v.Policy, tag, dir string) ([]trust.BoundAsset, error) {
	if p.ID != "dezirocanvas" || p.Validate() != nil || p.Profile != "portable-v1" || !v.ValidTag(tag) || semver.Prerelease(tag) != "" || len(p.Targets) != 6 {
		return nil, invalid
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	if len(files) != len(p.Targets)+2 {
		return nil, mismatch
	}
	for _, file := range files {
		if !file.Type().IsRegular() {
			return nil, mismatch
		}
	}
	raw, err := get(ctx, "repos/"+p.Repo+"/commits/"+tag, signedFields)
	if err != nil {
		return nil, err
	}
	commit, err := signed(raw)
	if err != nil {
		return nil, err
	}
	r := observedRelease{repo: p.Repo, tag: tag, revision: commit.SHA}
	sums, err := fsx.Read(filepath.Join(dir, sumsName), v.Limit)
	if err != nil {
		return nil, err
	}
	checks, err := v.ParseChecksums(sums)
	if err != nil || len(checks) != len(p.Targets) {
		return nil, invalid
	}
	proof, err := fsx.Read(filepath.Join(dir, bundleName), v.Limit)
	if err != nil {
		return nil, err
	}
	for _, target := range p.Targets {
		osArch := strings.TrimSuffix(target, "-portable")
		entry, ext := "deziro-canvas", ".tar.gz"
		if strings.HasPrefix(osArch, "windows-") {
			entry += ".exe"
			ext = ".zip"
		}
		name := "deziro-canvas_" + strings.TrimPrefix(tag, "v") + "_" + strings.ReplaceAll(osArch, "-", "_") + ext
		a, err := artifact.Inspect(ctx, filepath.Join(dir, name), target)
		if err != nil {
			return nil, err
		}
		if checks[name] != a.Asset.SHA256 || a.Asset.Name != name || a.Target != target || len(a.Helpers) != 0 {
			return nil, v.Failure{Code: v.DigestMismatch}
		}
		if err = a.Binary.CheckPortableBuild(p.ID, tag, r.revision, entry, v.ModulePrefix+p.ID+"/cmd/deziro-canvas"); err != nil {
			return nil, err
		}
		r.assets = append(r.assets, trust.BoundAsset{Asset: a.Asset, Binding: trust.Binding{Schema: 1, ID: p.ID, Repo: p.Repo, Component: "app", Variant: "native", Owner: "user", Version: tag, Revision: r.revision, Target: target, Entry: entry}})
	}
	if _, err = r.provenance(ctx, sums, proof); err != nil {
		return nil, err
	}
	if err = r.checkTag(ctx); err != nil {
		return nil, err
	}
	return r.assets, nil
}

// SigningHistory is read-only with respect to the transaction. It is used to
// sign against the same protected lineage that will later be checked live.
func (t *Transaction) SigningHistory(id string) *trust.Prior {
	old, ok := t.before.Products[id]
	if !ok {
		return nil
	}
	x := old.Prior
	x.Checkpoint.Identities = maps.Clone(x.Checkpoint.Identities)
	x.Roots = slices.Clone(x.Roots)
	for i := range x.Roots {
		x.Roots[i] = slices.Clone(x.Roots[i])
	}
	return &x
}
