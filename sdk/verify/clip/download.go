package clip

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

// DownloadReport covers the bytes read during this operation. Even on success
// it does not authorize a subsequent open, install, or a desktop migration.
type DownloadReport struct {
	Schema          int      `json:"schema"`
	Engine          string   `json:"engineBuild"`
	Scope           string   `json:"scope"`
	Status          v.Status `json:"status"`
	Code            v.Code   `json:"code"`
	Tag             string   `json:"tag"`
	Variant         string   `json:"variant"`
	Target          string   `json:"target,omitempty"`
	ReleaseID       int64    `json:"releaseID,omitempty"`
	PlanDigest      string   `json:"planSHA256,omitempty"`
	Expected        *v.Asset `json:"expected,omitempty"`
	Verified        *v.Asset `json:"verified,omitempty"`
	Signed          bool     `json:"minisignVerified"`
	ProductionReady bool     `json:"productionReady"`
}

// CheckDownload inspects exactly one local v0.3.3 MyGo desktop package.
// It trusts no metadata next to the selected file. The target must be supplied
// separately and must be one of the six published Native channel entries.
func CheckDownload(ctx context.Context, target, path string) (DownloadReport, error) {
	r := DownloadReport{Schema: 1, Engine: v.Build, Scope: "native_bridge_download", Status: v.Deny, Code: v.InvalidSchema, Tag: FinalTauri, Variant: MyGo}
	if err := ctx.Err(); err != nil {
		r.Code = v.Cancelled
		return r, err
	}
	var entry Entry
	for _, e := range matrix(FinalTauri) {
		if e.Variant == MyGo && target == e.Target {
			entry = e
			break
		}
	}
	if entry.Name == "" {
		r.Code = v.NoTarget
		return r, nil
	}
	r.Target = entry.Target
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		r.Code = v.CodeOf(err)
		return r, nil
	}
	m, err := Check(ctx, Request{Tag: FinalTauri, Channel: p.Channel[0], NativeChannel: p.Channel[1], GitHubSnapshot: p.Inventory})
	if err != nil {
		r.Code = v.Cancelled
		return r, err
	}
	var native channel
	if m.Status != v.Pending || m.Code != v.ProofMissing || !m.ChannelValidated || m.NativeMatches != 6 || len(m.Entries) != 10 || safejson.Decode(p.Channel[1], &native) != nil {
		return r, nil
	}
	r.ReleaseID, r.PlanDigest = p.ReleaseID, p.PlanDigest
	expected := p.Files[entry.Name]
	if !expected.Valid() || expected.Name != entry.Name {
		return r, nil
	}
	r.Expected = &expected
	verified, err := verifyFile(ctx, path, expected, p.PublicKey, native.Native[entry.Platform].Signature)
	if err != nil {
		if ctx.Err() != nil {
			r.Code = v.Cancelled
			return r, ctx.Err()
		}
		r.Code = v.CodeOf(err)
		if errors.Is(err, os.ErrNotExist) {
			r.Status, r.Code = v.Pending, v.ProofMissing
		} else if r.Code == v.ConfigError {
			// Do not include an OS error or the selected path in a report.
			r.Code = v.StorageError
		}
		return r, nil
	}
	r.Verified, r.Signed = &verified, true
	r.Status, r.Code = v.Allow, v.OK
	return r, nil
}

func verifyFile(ctx context.Context, path string, expected v.Asset, key, signature string) (v.Asset, error) {
	if err := ctx.Err(); err != nil {
		return v.Asset{}, err
	}
	// Refuse a mismatched basename before touching the filesystem, including
	// browser-renamed duplicates and a different architecture or desktop.
	if filepath.Base(path) != expected.Name || strings.HasPrefix(filepath.ToSlash(path), "//") || len(filepath.VolumeName(path)) > 2 {
		return v.Asset{}, v.Failure{Code: v.TargetMismatch}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return v.Asset{}, err
	}
	if !info.Mode().IsRegular() {
		return v.Asset{}, v.Failure{Code: v.InvalidSchema}
	}
	if info.Size() != expected.Size {
		return v.Asset{}, v.Failure{Code: v.SizeMismatch}
	}
	// MeasureTauri checks the signed filename and version and streams the
	// bytes through both signature verification and SHA-256 in one pass.
	got, err := artifact.MeasureTauri(ctx, path, FinalTauri, key, signature)
	if err != nil {
		return v.Asset{}, err
	}
	if got.Size != expected.Size {
		return v.Asset{}, v.Failure{Code: v.SizeMismatch}
	}
	if got != expected {
		return v.Asset{}, v.Failure{Code: v.DigestMismatch}
	}
	return got, ctx.Err()
}
