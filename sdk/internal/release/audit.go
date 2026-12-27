// Package release assembles build evidence and serializes signing transactions.
package release

import (
	"context"
	"encoding/hex"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/module"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

type Package struct {
	Name  string `json:"name"`
	Entry string `json:"entry"`
}
type Matrix struct {
	Schema   int                `json:"schema"`
	ID       string             `json:"id"`
	Repo     string             `json:"repo"`
	Version  string             `json:"version"`
	Program  string             `json:"program"`
	Revision string             `json:"revision"`
	Targets  map[string]Package `json:"targets"`
}
type AuditResult struct {
	Schema         int                 `json:"schema"`
	EngineBuild    string              `json:"engineBuild"`
	ID             string              `json:"id"`
	Version        string              `json:"version"`
	Action         string              `json:"action"`
	Scope          string              `json:"scope"`
	Status         verify.Status       `json:"status"`
	Code           verify.Code         `json:"code"`
	Assets         []artifact.Evidence `json:"assets"`
	Matched        int                 `json:"matched"`
	FailedTarget   string              `json:"failedTarget,omitempty"`
	Unclean        []string            `json:"unclean,omitempty"`
	PublicSnapshot string              `json:"publicSnapshotSHA256"`
	MatrixDigest   string              `json:"matrixSHA256"`
}

func Audit(ctx context.Context, matrix, dir, github string) (AuditResult, error) {
	a := AuditResult{Schema: 1, EngineBuild: verify.Build, Action: "audit", Scope: "local_archives_and_frozen_metadata", Status: verify.Deny, Code: verify.InvalidSchema}
	mraw, err := fsx.Read(matrix, verify.Limit)
	if err != nil {
		return a, err
	}
	graw, err := fsx.Read(github, verify.Limit)
	if err != nil {
		return a, err
	}
	a.PublicSnapshot, a.MatrixDigest = verify.Digest(graw), verify.Digest(mraw)
	var m Matrix
	var info verify.PublicRelease
	if safejson.Decode(mraw, &m) != nil || safejson.Decode(graw, &info) != nil {
		return a, errors.New("invalid build matrix or GitHub snapshot")
	}
	a.ID, a.Version = m.ID, m.Version
	rev, err := hex.DecodeString(m.Revision)
	root := verify.ModulePrefix + m.ID
	if err != nil || len(rev) != 20 || m.Revision != strings.ToLower(m.Revision) || !verify.ValidID(m.ID) || m.Schema != 1 || !verify.ValidTag(m.Version) || m.Repo != verify.Owner+m.ID ||
		module.CheckImportPath(m.Program) != nil || m.Program != root && !strings.HasPrefix(m.Program, root+"/") || len(m.Targets) == 0 {
		return a, nil
	}
	r := verify.Release{Schema: 1, ID: m.ID, Version: m.Version, Expires: time.Now().UTC(), Targets: map[string]verify.Asset{}}
	for _, target := range slices.Sorted(maps.Keys(m.Targets)) {
		pkg := m.Targets[target]
		a.FailedTarget = target
		if !verify.ValidFile(pkg.Name) || pkg.Entry == "" || !verify.ValidTarget(target) {
			return a, nil
		}
		e, err := artifact.Inspect(ctx, filepath.Join(dir, pkg.Name), target)
		if err != nil {
			a.Code = verify.CodeOf(err)
			if a.Code == verify.ConfigError || ctx.Err() != nil {
				return a, err
			}
			return a, nil
		}
		a.Assets = append(a.Assets, e)
		if err := e.Binary.CheckPortableBuild(m.ID, m.Version, m.Revision, pkg.Entry, m.Program); err != nil {
			if verify.CodeOf(err) != verify.ProofMissing {
				a.Code = verify.CodeOf(err)
				return a, nil
			}
			a.Unclean = append(a.Unclean, target)
		}
		r.Targets[target] = e.Asset
		if err := r.Validate(); err != nil {
			a.Code = verify.CodeOf(err)
			return a, nil
		}
		if code := info.Compare(r); code != verify.OK {
			a.Code = code
			return a, nil
		}
		a.Matched++
	}
	a.FailedTarget = ""
	a.Status, a.Code = verify.Allow, verify.OK
	if len(a.Unclean) > 0 {
		a.Status, a.Code = verify.Pending, verify.ProofMissing
	}
	return a, nil
}
