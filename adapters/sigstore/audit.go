package sigproof

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

// Report is descriptive. It cannot be deserialized into Evidence.
type Report struct {
	Schema         int       `json:"schema"`
	EngineBuild    string    `json:"engineBuild"`
	Scope          string    `json:"scope"`
	Status         v.Status  `json:"status"`
	Code           v.Code    `json:"code"`
	Policy         Policy    `json:"policy"`
	PolicyDigest   string    `json:"policySHA256"`
	Identity       string    `json:"workflowIdentity"`
	RootDigest     string    `json:"rootSHA256"`
	SnapshotDigest string    `json:"publicSnapshotSHA256,omitempty"`
	Bundle         string    `json:"bundle"`
	SignedSubjects int       `json:"signedSubjects"`
	Matched        int       `json:"localFilesMatched"`
	Assets         []v.Asset `json:"assets,omitempty"`
}

// Audit checks the complete release set. Only the bundle itself is excluded
// from the signed subjects. It is authenticated by the independent public root.
func Audit(ctx context.Context, p Policy, dir, artifacts string) Report {
	r := Report{Schema: 1, EngineBuild: v.Build, Scope: "sigstore_and_frozen_metadata", Status: v.Deny, Code: v.ConfigError, RootDigest: rootDigest}
	if !p.valid() || dir == "" {
		return r
	}
	r.Policy = p
	r.PolicyDigest = p.Digest()
	r.Identity = p.Identity()
	r.Bundle = p.ID + "-" + strings.TrimPrefix(p.Tag, "v") + ".sigstore.json"
	if artifacts != "" {
		r.Scope = "sigstore_frozen_metadata_and_local_files"
	}
	if err := r.check(ctx, dir, artifacts); err != nil {
		r.Code = v.CodeOf(err)
		switch {
		case errors.Is(err, os.ErrNotExist), r.Code == v.ProofMissing:
			r.Status, r.Code = v.Pending, v.ProofMissing
		case errors.Is(err, fsx.ErrTooLarge):
			r.Code = v.InvalidSchema
		}
		return r
	}
	r.Status, r.Code = v.Allow, v.OK
	return r
}

func (r *Report) check(ctx context.Context, dir, artifacts string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw, err := fsx.Read(filepath.Join(dir, "github.json"), v.Limit)
	if err != nil {
		return err
	}
	r.SnapshotDigest = v.Digest(raw)
	var release v.PublicRelease
	if safejson.Decode(raw, &release) != nil || !release.MatchesVersion(r.Policy.Tag) {
		return invalid
	}
	blob, err := fsx.Read(filepath.Join(dir, r.Bundle), maxBundle)
	if err != nil {
		return err
	}
	sums, err := fsx.Read(filepath.Join(dir, checksums), v.Limit)
	if err != nil {
		return err
	}
	proof, err := Verify(ctx, r.Policy, blob, sums)
	if err != nil {
		return err
	}
	r.SignedSubjects = len(proof.subjects)
	if len(release.Assets) != r.SignedSubjects+1 {
		return missing
	}
	seen := map[string]bool{}
	for _, entry := range release.Assets {
		digest, ok := strings.CutPrefix(entry.Digest, "sha256:")
		a := v.Asset{Name: entry.Name, Size: entry.Size, SHA256: digest}
		k := strings.ToLower(a.Name)
		if !ok || !a.Valid() || seen[k] || entry.State != "uploaded" {
			return invalid
		}
		seen[k] = true
		if a.Name == r.Bundle {
			if digest != v.Digest(blob) || entry.Size != int64(len(blob)) {
				return digestMismatch
			}
		} else {
			if !proof.Covers(r.Policy, a.Name, digest) {
				return digestMismatch
			}
			if a.Name == checksums && entry.Size != int64(len(sums)) {
				return v.Failure{Code: v.SizeMismatch}
			}
		}
		r.Assets = append(r.Assets, a)
	}
	if artifacts == "" {
		return ctx.Err()
	}
	for _, a := range r.Assets {
		measured, err := artifact.Measure(ctx, filepath.Join(artifacts, a.Name))
		if err != nil {
			return err
		}
		if measured.Size != a.Size {
			return v.Failure{Code: v.SizeMismatch}
		}
		if measured != a {
			return digestMismatch
		}
		r.Matched++
	}
	return ctx.Err()
}
