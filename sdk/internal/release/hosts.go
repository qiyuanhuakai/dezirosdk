package release

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

// The host plan is supplied by the reviewer, separately from downloaded
// assets. No artifact gets to choose its own key, variant, or expected version.
type HostPlan struct {
	Schema   int           `json:"schema"`
	Products []HostProduct `json:"products"`
}
type HostProduct struct {
	ID        string       `json:"id"`
	Repo      string       `json:"repo"`
	Tag       string       `json:"tag"`
	Revision  string       `json:"revision"`
	Snapshot  string       `json:"snapshotSHA256"`
	Targets   []HostTarget `json:"targets"`
	Channel   *v.Asset     `json:"channel,omitempty"`
	PublicKey string       `json:"publicKey,omitempty"`
}
type HostTarget struct {
	Component string `json:"component"`
	Variant   string `json:"variant"`
	Target    string `json:"target"`
	Name      string `json:"name"`
	Proof     string `json:"proof"`
}
type HostEvidence struct {
	ID           string           `json:"id"`
	Version      string           `json:"version"`
	Target       HostTarget       `json:"target"`
	Asset        v.Asset          `json:"asset"`
	Verification string           `json:"verification"`
	Channel      string           `json:"channelPlatform,omitempty"`
	Binary       *artifact.Binary `json:"binary,omitempty"`
}
type HostReport struct {
	Schema         int                    `json:"schema"`
	Engine         string                 `json:"engineBuild"`
	Scope          string                 `json:"scope"`
	Status         v.Status               `json:"status"`
	Code           v.Code                 `json:"code"`
	PlanDigest     string                 `json:"planSHA256"`
	Evidence       []HostEvidence         `json:"evidence,omitempty"`
	Files          int                    `json:"releaseFilesMatched"`
	Signed         int                    `json:"minisignVerified"`
	Archived       int                    `json:"cliBinariesInspected"`
	ChannelEntries int                    `json:"channelEntriesVerified"`
	ChannelDigest  string                 `json:"historicalChannelSHA256,omitempty"`
	AppImages      []artifact.ImageUpdate `json:"appImages,omitempty"`
	Failed         string                 `json:"failed,omitempty"`
}

var hostInvalid = v.Failure{Code: v.InvalidSchema}
var hostMismatch = v.Failure{Code: v.TargetMismatch}
var hostMissing = v.Failure{Code: v.ProofMissing}
var hostDigest = v.Failure{Code: v.DigestMismatch}

func HostAudit(ctx context.Context, plan, dir string) (HostReport, error) {
	report := HostReport{Schema: 1, Engine: v.Build, Status: v.Deny, Code: v.InvalidSchema, Scope: "frozen_release_metadata"}
	if dir != "" {
		report.Scope = "frozen_release_and_local_files"
	}
	raw, err := fsx.Read(plan, v.Limit)
	if err != nil {
		return report, err
	}
	report.PlanDigest = v.Digest(raw)
	var set HostPlan
	if safejson.Decode(raw, &set) != nil || set.Schema != 1 || len(set.Products) == 0 {
		return report, errors.New("invalid host evidence plan")
	}
	seen := map[string]bool{}
	for _, p := range set.Products {
		rev, err := hex.DecodeString(p.Revision)
		if err != nil || len(rev) != 20 || !v.ValidTag(p.Tag) || !v.ValidID(p.ID) || p.Repo != v.Owner+p.ID || !v.ValidDigest(p.Snapshot) || len(p.Targets) == 0 || seen[p.ID] {
			return report, nil
		}
		seen[p.ID] = true
		report.Failed = p.ID + "/" + p.Tag
		if err := report.inspect(ctx, p, filepath.Dir(plan), dir); err != nil {
			report.Code = v.CodeOf(err)
			switch {
			case ctx.Err() != nil:
				return report, ctx.Err()
			case errors.Is(err, os.ErrNotExist), report.Code == v.ProofMissing:
				report.Status, report.Code = v.Pending, v.ProofMissing
			case errors.Is(err, fsx.ErrTooLarge):
				report.Code = v.InvalidSchema
			case report.Code == v.ConfigError:
				return report, err
			}
			return report, nil
		}
	}
	report.Failed = ""
	report.Status, report.Code = v.Allow, v.OK
	return report, nil
}

func (p HostProduct) metadata(base string) (map[string]v.Asset, error) {
	raw, err := fsx.Read(filepath.Join(base, "github.json"), v.Limit)
	if err != nil {
		return nil, err
	}
	if v.Digest(raw) != p.Snapshot {
		return nil, hostDigest
	}
	info, assets, err := v.Inventory(raw, p.Tag)
	if err != nil {
		return nil, err
	}
	switch p.ID {
	case "dezirclip":
		if p.Channel == nil || !p.Channel.Valid() || !strings.HasPrefix(p.Channel.Name, "stable-previous-") || !strings.HasSuffix(p.Channel.Name, ".json") || !artifact.ValidTauriKey(p.PublicKey) {
			return nil, hostInvalid
		}
		b, err := readBound(base, assets["dezirclip-candidate.json"])
		if err != nil {
			return nil, err
		}
		if err := p.checkCandidate(b, info); err != nil {
			return nil, err
		}
	case "dezirobroso":
		if p.Channel != nil || p.PublicKey != "" || len(p.Targets) != 1 || len(assets) != 2 {
			return nil, hostInvalid
		}
		b, err := readBound(base, assets["SHA256SUMS.txt"])
		if err != nil {
			return nil, err
		}
		if err := oneChecksum(b, assets[p.Targets[0].Name]); err != nil {
			return nil, err
		}
	default:
		return nil, hostInvalid
	}
	return assets, nil
}

func readBound(dir string, a v.Asset) ([]byte, error) {
	if !a.Valid() || a.Size > v.Limit {
		return nil, hostMissing
	}
	b, err := fsx.Read(filepath.Join(dir, a.Name), a.Size)
	if err != nil {
		return nil, err
	}
	if int64(len(b)) != a.Size {
		return nil, v.Failure{Code: v.SizeMismatch}
	}
	if v.Digest(b) != a.SHA256 {
		return nil, hostDigest
	}
	return b, nil
}
func oneChecksum(b []byte, a v.Asset) error {
	m, err := v.ParseChecksums(b)
	if err != nil {
		return err
	}
	if !a.Valid() || len(m) != 1 || m[a.Name] != a.SHA256 {
		return hostDigest
	}
	return nil
}

// A candidate binds the release file IDs and timestamps as well as hashes.
// Its workflow inputs are documentary only. They are not builder attestations.
type candidateInfo struct {
	Schema   int    `json:"schema_version"`
	Policy   string `json:"policy"`
	Repo     string `json:"repository"`
	Tag      string `json:"tag"`
	Revision string `json:"source_revision"`
	Release  int64  `json:"release_id"`
	Run      struct {
		Workflow int64 `json:"workflow_id"`
		ID       int64 `json:"run_id"`
		Attempt  int64 `json:"run_attempt"`
	} `json:"original_run"`
	Cutoffs  map[string]time.Time `json:"product_cutoffs"`
	Products []v.PublicAsset      `json:"products"`
	Inputs   []struct {
		Name    string    `json:"name"`
		ID      int64     `json:"artifact_id"`
		Job     int64     `json:"producer_job_id"`
		Digest  string    `json:"digest"`
		Size    int64     `json:"size_in_bytes"`
		Created time.Time `json:"created_at"`
		Run     int64     `json:"run_id,omitempty"`
		Attempt int64     `json:"run_attempt,omitempty"`
		Report  bool      `json:"report"`
	} `json:"inputs"`
	Channel struct {
		Name   string `json:"name"`
		File   string `json:"asset_name"`
		Digest string `json:"sha256"`
	} `json:"channel"`
}

func (p HostProduct) checkCandidate(b []byte, r v.PublicRelease) error {
	var c candidateInfo
	if safejson.Decode(b, &c) != nil || c.Schema != 1 || c.Policy != "dual-desktop-arch-v1" {
		return hostInvalid
	}
	if c.Repo != p.Repo || c.Tag != p.Tag || c.Revision != p.Revision || c.Release != r.ID || c.Channel.Name != "stable" || c.Channel.File != "stable.json" || c.Channel.Digest != p.Channel.SHA256 || r.Preview == nil || *r.Preview {
		return hostMismatch
	}
	if len(c.Products)+1 != len(r.Assets) || len(c.Inputs) == 0 || c.Run.ID < 1 || c.Run.Workflow < 1 || c.Run.Attempt < 1 {
		return hostMissing
	}
	byName := map[string]v.PublicAsset{}
	for _, a := range r.Assets {
		if a.Name != "dezirclip-candidate.json" {
			byName[a.Name] = a
		}
	}
	for _, item := range c.Products {
		other, ok := byName[item.Name]
		if !ok || other != item {
			return hostMismatch
		}
		kind := "Upload verified desktop assets"
		if strings.HasPrefix(item.Name, "dzc-") {
			kind = "Publish verified standalone archives"
		}
		if item.UpdatedAt.After(c.Cutoffs[kind]) {
			return hostMismatch
		}
		delete(byName, item.Name)
	}
	if len(byName) != 0 {
		return hostMissing
	}
	return nil
}
