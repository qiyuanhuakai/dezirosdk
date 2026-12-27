package rehearsal

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type references struct {
	Matrix string `json:"matrixSHA256"`
	Public string `json:"publicSnapshotSHA256"`
}

// verifyFiles consumes every target in the authenticated catalog, including
// older versions. The JSON report of a prior audit is never accepted as input.
func verifyFiles(ctx context.Context, plan trust.Repository, dir string, demo bool) (map[string]references, error) {
	if len(plan.Assets) == 0 || demo != (plan.Checkpoint.ID == "deziro-offline-demo") {
		return nil, mismatch
	}
	if demo {
		// Only the isolated demo ID can use inert fixtures. No code is run or
		// copied to the static site in either mode.
		for _, a := range plan.Assets {
			b := a.Binding
			if b.Entry != "README.txt" || b.Revision != strings.Repeat("0", 40) || b.Target != "windows-amd64-portable" ||
				a.Asset.Name != "demo-"+b.Version+".zip" {
				return nil, mismatch
			}
			actual, err := artifact.Measure(ctx, filepath.Join(dir, a.Asset.Name))
			if err != nil {
				return nil, err
			}
			if err := compare(actual, a.Asset); err != nil {
				return nil, err
			}
		}
		return nil, nil
	}
	versions := map[string]map[string]trust.BoundAsset{}
	for _, a := range plan.Assets {
		tag := a.Binding.Version
		if versions[tag] == nil {
			versions[tag] = map[string]trust.BoundAsset{}
		}
		versions[tag][a.Binding.Target] = a
	}
	out := map[string]references{}
	for _, tag := range slices.Sorted(maps.Keys(versions)) {
		base := filepath.Join(dir, tag)
		info, err := os.Lstat(base)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, mismatch
		}
		audit, err := release.Audit(ctx, filepath.Join(base, "matrix.json"), base, filepath.Join(base, "github.json"))
		if err != nil {
			return nil, err
		}
		if audit.Status != v.Allow {
			return nil, v.Failure{Code: audit.Code}
		}
		if err := verifyAudit(plan.Checkpoint.ID, tag, versions[tag], audit); err != nil {
			return nil, err
		}
		out[tag] = references{Matrix: audit.MatrixDigest, Public: audit.PublicSnapshot}
	}
	return out, nil
}
func verifyAudit(id, tag string, targets map[string]trust.BoundAsset, audit release.AuditResult) error {
	if audit.ID != id || audit.Version != tag || audit.Matched != len(targets) || len(audit.Assets) != len(targets) {
		return mismatch
	}
	found := map[string]bool{}
	for _, file := range audit.Assets {
		a, ok := targets[file.Target]
		if !ok || found[file.Target] || a.Binding.Entry != file.Binary.Entry || a.Binding.Revision != file.Binary.Revision {
			return mismatch
		}
		if err := compare(file.Asset, a.Asset); err != nil {
			return err
		}
		found[file.Target] = true
	}
	return nil
}
func compare(got, want v.Asset) error {
	if got.Name != want.Name {
		return mismatch
	}
	if got.Size != want.Size {
		return v.Failure{Code: v.SizeMismatch}
	}
	if got.SHA256 != want.SHA256 {
		return v.Failure{Code: v.DigestMismatch}
	}
	return nil
}
