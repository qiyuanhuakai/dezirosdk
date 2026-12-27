// Package trial replays a previously built portable release in a private
// directory. Input metadata is supplied by the caller, not fetched. There are
// no platform commands or credentials and no way to use a production key.
package trial

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/testrepo"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type Request struct {
	ID, Tag, Current, Artifacts, Out string
	Preview                          bool
	PipeCheck                        bool
	ResumeCheck                      bool
}

type Report struct {
	EvidenceRefs    []v.EvidenceRef `json:"evidenceRefs"`
	Schema          int             `json:"schema"`
	Engine          string          `json:"engineBuild"`
	Scope           string          `json:"scope"`
	ID              string          `json:"id"`
	Tag             string          `json:"tag"`
	Current         string          `json:"current"`
	Preview         bool            `json:"preview"`
	Status          v.Status        `json:"status"`
	Code            v.Code          `json:"code"`
	Matched         int             `json:"archivesMatched"`
	Unclean         []string        `json:"unclean,omitempty"`
	Failed          string          `json:"failedTarget,omitempty"`
	Matrix          string          `json:"matrixSHA256,omitempty"`
	Public          string          `json:"suppliedSnapshotSHA256,omitempty"`
	Root            string          `json:"testRootSHA256,omitempty"`
	Policy          string          `json:"testPolicySHA256,omitempty"`
	Revision        string          `json:"localRevision,omitempty"`
	Catalog         string          `json:"catalogSHA256,omitempty"`
	Until           *time.Time      `json:"validUntil,omitempty"`
	Retry           bool            `json:"idempotentRetry"`
	Staged          []Measurement   `json:"targets,omitempty"`
	Cleaned         bool            `json:"temporaryFilesRemoved"`
	PipeCheck       bool            `json:"pipeCheckRequested"`
	ResumeCheck     bool            `json:"resumeCheckRequested,omitempty"`
	Installed       bool            `json:"installed"`
	ProductionReady bool            `json:"productionReady"`
}

type Measurement struct {
	Target        string         `json:"target"`
	Asset         v.Asset        `json:"asset"`
	Entry         string         `json:"entry"`
	Revision      string         `json:"sourceRevision"`
	ProgramDigest string         `json:"programSHA256"`
	Pipe          *PipeReceipt   `json:"pipe,omitempty"`
	Resume        *ResumeReceipt `json:"resume,omitempty"`
}

var mismatch = v.Failure{Code: v.TargetMismatch}
var missing = v.Failure{Code: v.ProofMissing}
var invalid = v.Failure{Code: v.InvalidSchema}

func (r Report) references() []v.EvidenceRef {
	refs := []v.EvidenceRef{}
	for _, e := range r.Staged {
		refs = append(refs, v.EvidenceRef{Kind: evidence.Trial, Source: r.Scope, ID: r.ID, Version: r.Tag, Target: e.Target, Entry: e.Entry, Revision: e.Revision, Name: e.Asset.Name, Size: e.Asset.Size, SHA256: e.Asset.SHA256})
	}
	if v.ValidDigest(r.Catalog) {
		refs = append(refs, v.EvidenceRef{Kind: evidence.Snapshot, Source: r.Scope, ID: r.ID, Version: r.Tag, SHA256: r.Catalog})
	}
	return refs
}

func Run(ctx context.Context, q Request) (result Report, failure error) {
	defer func() { result.EvidenceRefs = result.references() }()
	r := Report{Schema: 1, Engine: v.Build, Scope: "portable_trial_ephemeral_keys_offline_http", Status: v.Deny, Code: v.InvalidSchema}
	if !v.ValidID(q.ID) || !v.ValidTag(q.Tag) || !v.ValidVersion(q.Current) || q.Out == "" || q.Artifacts == "" {
		return r, nil
	}
	r.Tag, r.ID, r.Current, r.Preview = q.Tag, q.ID, v.Version(q.Current), q.Preview
	r.PipeCheck = q.PipeCheck
	r.ResumeCheck = q.ResumeCheck
	profile := v.Policy{ID: q.ID, Repo: v.Owner + q.ID, Profile: "portable-v1"}
	if err := profile.ValidateMatrix(); err != nil {
		r.Code = v.CodeOf(err)
		return r, nil
	}
	if err := ctx.Err(); err != nil {
		r.Code = v.Cancelled
		return r, err
	}
	err := fsx.FreshDir(filepath.Clean(q.Out), func(tmp string) error {
		if err := r.run(ctx, q, tmp); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		result := r
		result.EvidenceRefs = result.references()
		result.Status, result.Code = v.Allow, v.OK
		return writeJSON(filepath.Join(tmp, "result.json"), result)
	})
	if err == nil {
		r.Status, r.Code = v.Allow, v.OK
		return r, nil
	}
	if ctx.Err() != nil {
		r.Code = v.Cancelled
		return r, ctx.Err()
	}
	r.Code = v.CodeOf(err)
	switch r.Code {
	case v.ProofMissing, v.SourceUnavailable:
		r.Status = v.Pending
	case v.Current, v.WaitForStable:
		r.Status = v.NoChange
	case v.ConfigError:
		return r, err
	}
	return r, nil
}

func writeJSON(name string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return fsx.Write(name, append(raw, '\n'), 0600)
}

func (r *Report) run(ctx context.Context, q Request, dir string) error {
	base := filepath.Join(q.Artifacts, q.Tag)
	for _, folder := range []string{q.Artifacts, base} {
		st, err := os.Lstat(folder)
		if os.IsNotExist(err) {
			return missing
		}
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return invalid
		}
	}
	audit, err := release.Audit(ctx, filepath.Join(base, "matrix.json"), base, filepath.Join(base, "github.json"))
	if errors.Is(err, os.ErrNotExist) {
		return missing
	}
	if err != nil {
		return err
	}
	if audit.ID != q.ID || audit.Version != q.Tag {
		return mismatch
	}
	r.Matrix, r.Public, r.Matched = audit.MatrixDigest, audit.PublicSnapshot, audit.Matched
	r.Unclean, r.Failed = audit.Unclean, audit.FailedTarget
	if audit.Status != v.Allow {
		return v.Failure{Code: audit.Code}
	}
	if audit.Matched == 0 || audit.Matched != len(audit.Assets) {
		return missing
	}
	names := make([]string, 0, audit.Matched)
	assets := make([]trust.BoundAsset, 0, audit.Matched)
	for _, e := range audit.Assets {
		names = append(names, e.Target)
		assets = append(assets, trust.BoundAsset{Asset: e.Asset, Binding: trust.Binding{
			Schema: 1, ID: q.ID, Repo: v.Owner + q.ID, Component: "app", Variant: "native", Owner: "user", Version: q.Tag, Target: e.Target, Revision: e.Binary.Revision, Entry: e.Binary.Entry,
		}})
	}
	exercise, err := testrepo.New(q.ID, names, time.Now())
	if err != nil {
		return err
	}
	defer exercise.Close()
	root, err := exercise.Anchor()
	if err != nil {
		return err
	}
	bundle, err := exercise.Snapshot(1, assets)
	if err != nil {
		return err
	}
	policy := exercise.Policy()
	exercise.Close()
	r.Root, r.Policy, r.Catalog = v.Digest(root), policy.Digest(), v.Digest(bundle.Catalog)
	request := rehearsal.Request{Root: filepath.Join(dir, "root.json"), Policy: filepath.Join(dir, "policy.json"), Bundle: filepath.Join(dir, "bundle"),
		Artifacts: q.Artifacts, Store: filepath.Join(dir, "repository"), Expect: rehearsal.Empty}
	if err := writeJSON(request.Policy, policy); err != nil {
		return err
	}
	if err := fsx.Write(request.Root, root, 0600); err != nil {
		return err
	}
	for name, b := range map[string][]byte{"catalog.json": bundle.Catalog, "timestamp.json": bundle.Timestamp, "snapshot.json": bundle.Snapshot, "targets.json": bundle.Targets} {
		if err := fsx.Write(filepath.Join(request.Bundle, name), b, 0600); err != nil {
			return err
		}
	}
	published, err := rehearsal.Run(ctx, request)
	if err != nil {
		return err
	}
	if published.Status != v.Allow {
		return v.Failure{Code: published.Code}
	}
	if published.Matched != r.Matched || !published.Changed || published.ProductionReady || published.TextDemo {
		return mismatch
	}
	r.Revision, r.Until = published.Revision, published.ValidUntil
	request.Expect = published.Revision
	replay, err := rehearsal.Run(ctx, request)
	if err != nil {
		return err
	}
	if replay.Code != v.Current || replay.Changed || replay.Revision != published.Revision {
		if replay.Status == v.Deny || replay.Status == v.Pending {
			return v.Failure{Code: replay.Code}
		}
		return mismatch
	}
	r.Retry = true
	site := filepath.Join(request.Store, filepath.FromSlash(published.Site))
	return r.consume(ctx, request, site, audit)
}
