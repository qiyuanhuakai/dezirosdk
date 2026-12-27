package release

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

// This review covers the single published bridge release. A later Native
// candidate must supply its own evidence and cannot reuse these two indexes.
const bridgePlanSHA256 = clipplan.SHA256

type BridgeReport struct {
	HostReport
	Tag             string `json:"tag"`
	Revision        string `json:"revision,omitempty"`
	ReleaseID       int64  `json:"releaseID,omitempty"`
	ReleaseDigest   string `json:"releaseSHA256,omitempty"`
	NativeDigest    string `json:"nativeChannelSHA256,omitempty"`
	NativeMatched   int    `json:"nativeEntriesMatched"`
	MetadataFiles   int    `json:"releaseFiles"`
	Candidates      int    `json:"candidateProducts"`
	Channels        int    `json:"channelFilesMatched"`
	ProductionReady bool   `json:"productionReady"`
}

func Bridge(ctx context.Context, base, dir string) (BridgeReport, error) {
	r := BridgeReport{HostReport: HostReport{Schema: 1, Engine: v.Build, Scope: "bridge_metadata", Status: v.Deny, Code: v.InvalidSchema}, Tag: clip.FinalTauri}
	if dir != "" {
		r.Scope = "bridge_release_files"
	}
	if err := r.inspectBridge(ctx, base, dir); err != nil {
		if ctx.Err() != nil {
			r.Code = v.Cancelled
			return r, ctx.Err()
		}
		r.Code = v.CodeOf(err)
		if errors.Is(err, os.ErrNotExist) || r.Code == v.ProofMissing {
			r.Status, r.Code = v.Pending, v.ProofMissing
		}
		if r.Code == v.ConfigError {
			return r, err
		}
		return r, nil
	}
	r.Failed = ""
	if dir == "" {
		r.Status, r.Code = v.Pending, v.ProofMissing
	} else {
		r.Status, r.Code = v.Allow, v.OK
	}
	return r, nil
}

func (r *BridgeReport) inspectBridge(ctx context.Context, base, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if base == "" {
		return hostInvalid
	}
	p, err := clipplan.Load(func(name string) ([]byte, error) {
		return fsx.Read(filepath.Join(base, name), v.Limit)
	})
	r.PlanDigest = p.PlanDigest
	if err != nil {
		return err
	}
	pub, assets, snap, index, indexes := p.Release, p.Files, p.Inventory, p.Index, p.Channel
	r.Revision, r.ReleaseDigest, r.ReleaseID, r.MetadataFiles = p.Revision, p.Snapshot, p.ReleaseID, len(assets)
	// Check the complete release inventory and both channel projections before
	// reading large files. PROOF_MISSING is expected in this metadata-only call.
	m, err := clip.Check(ctx, clip.Request{Tag: p.Tag, Channel: indexes[0], NativeChannel: indexes[1], GitHubSnapshot: snap})
	if err != nil {
		return err
	}
	if m.Code != v.ProofMissing || !m.ChannelValidated || m.NativeMatches != 6 || len(m.Entries) != 10 {
		if m.Code != v.OK {
			return v.Failure{Code: m.Code}
		}
		return hostInvalid
	}
	host := HostProduct{ID: p.ID, Repo: v.Owner + p.ID, Tag: p.Tag, Revision: p.Revision, Snapshot: p.Snapshot, Channel: &index[0], PublicKey: p.PublicKey}
	raw, err := readBound(base, assets["dezirclip-candidate.json"])
	if err != nil {
		return err
	}
	if err = host.checkCandidate(raw, pub); err != nil {
		return err
	}
	r.Candidates = len(assets) - 1
	r.NativeDigest, r.NativeMatched, r.ChannelDigest = m.NativeDigest, m.NativeMatches, m.ChannelDigest
	add := func(component, variant, target, proof string) {
		host.Targets = append(host.Targets, HostTarget{Component: component, Variant: variant, Target: target, Name: clipprofile.File(p.Tag, variant, target), Proof: proof})
	}
	for _, e := range m.Entries {
		add("app", e.Variant, e.Target, "minisign")
	}
	for _, variant := range []string{clip.MyGo, clip.Tauri} {
		for _, target := range []string{"linux-amd64-deb", "linux-arm64-deb", "linux-amd64-rpm", "linux-arm64-rpm"} {
			add("app", variant, target, "minisign")
		}
		add("app", variant, "linux-amd64-managed", "github")
	}
	for _, target := range []string{"windows-amd64-portable", "windows-arm64-portable", "linux-amd64-portable", "linux-arm64-portable"} {
		add("cli", "dzc", target, "sha256")
	}
	if err := host.matrix(assets); err != nil {
		return err
	}
	if dir != "" {
		// inspectSet independently consumes the exact legacy channel and verifies
		// each distinct payload once. The Native index references six of those.
		if _, err := readBound(dir, index[1]); err != nil {
			return err
		}
	}
	if err := r.inspectSet(ctx, host, assets, dir); err != nil {
		return err
	}
	if dir != "" {
		if r.Files != 53 || r.ChannelEntries != 10 || r.Signed != 18 || r.Archived != 4 || len(r.AppImages) != 4 {
			return hostMissing
		}
		r.Channels = 2
	}
	return ctx.Err()
}
