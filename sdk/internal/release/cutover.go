package release

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
	"golang.org/x/mod/semver"
)

// CutoverReport covers the supplied legacy stable index and one selected
// Native release. No decision about publication or installation is made.
type CutoverReport struct {
	HostReport
	Tag              string         `json:"tag,omitempty"`
	LegacyTag        string         `json:"legacyTag"`
	Index            string         `json:"selectedIndex,omitempty"`
	LegacyPinned     bool           `json:"legacyStablePinned"`
	LegacyPreview    string         `json:"legacyPreviewSHA256,omitempty"`
	StableDigest     string         `json:"nativeStableSHA256,omitempty"`
	PreviewDigest    string         `json:"nativePreviewSHA256,omitempty"`
	PreviewAliases   int            `json:"previewAliasesMatched"`
	ReleaseID        int64          `json:"releaseID,omitempty"`
	ReleaseDigest    string         `json:"releaseSHA256,omitempty"`
	ChannelValidated bool           `json:"channelValidated"`
	Prepared         []v.Asset      `json:"preparedFiles,omitempty"`
	Previous         *PreviewRecord `json:"previousPreview,omitempty"`
	ProductionReady  bool           `json:"productionReady"`
}

// CutoverRequest describes local release inputs. With a new Output directory
// it prepares just the Native channel files. Otherwise it is read-only.
type CutoverRequest struct {
	Tag, Channels, Inventory, Artifacts string
	Output, Notes, Previous             string
}

// Cutover checks the published bridge or a Native-only successor before the
// first stable switch. Previews leave both published stable files untouched.
func Cutover(ctx context.Context, q CutoverRequest) (CutoverReport, error) {
	r := CutoverReport{HostReport: HostReport{Schema: 1, Engine: v.Build, Scope: "native_cutover_metadata", Status: v.Deny, Code: v.InvalidSchema}, LegacyTag: clip.FinalTauri}
	if q.Output != "" {
		r.Scope = "native_local_staging"
	} else if q.Artifacts != "" {
		r.Scope = "native_cutover_desktop_files"
	}
	if err := r.inspectCutover(ctx, q); err != nil {
		r.Prepared = nil
		if ctx.Err() != nil {
			r.Code = v.Cancelled
			return r, ctx.Err()
		}
		r.Code = v.CodeOf(err)
		switch {
		case errors.Is(err, os.ErrNotExist) || r.Code == v.ProofMissing:
			r.Status, r.Code = v.Pending, v.ProofMissing
		case errors.Is(err, fsx.ErrTooLarge):
			r.Code = v.SizeMismatch
		case r.Code == v.ConfigError:
			r.Code = v.StorageError
		}
		return r, nil
	}
	r.Failed = ""
	r.Status, r.Code = v.Pending, v.ProofMissing
	if q.Artifacts != "" {
		r.Status, r.Code = v.Allow, v.OK
	}
	return r, nil
}

func (r *CutoverReport) inspectCutover(ctx context.Context, q CutoverRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if q.Channels == "" || !v.ValidTag(q.Tag) || semver.Compare(q.Tag, clip.FinalTauri) < 0 ||
		q.Output != "" && q.Artifacts == "" || (q.Notes != "" || q.Previous != "") && (q.Output == "" || q.Tag == clip.FinalTauri) {
		return hostInvalid
	}
	r.Tag = q.Tag
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		return err
	}
	if q.Output != "" {
		return r.prepareNative(ctx, p, q)
	}
	return r.inspectIndexes(ctx, p, q.Channels, q.Channels, q.Inventory, q.Artifacts)
}

func (r *CutoverReport) inspectIndexes(ctx context.Context, p clipplan.Metadata, channels, candidate, inventory, dir string) error {
	tag := r.Tag
	r.PlanDigest = p.PlanDigest
	// Read the actual supplied index, never substitute the embedded baseline
	// when the operator omitted a channel or a file went missing.
	r.Failed = "stable.json"
	legacy, err := readBound(channels, p.Index[0])
	if err != nil {
		return err
	}
	r.LegacyPinned, r.ChannelDigest = true, v.Digest(legacy)
	r.Failed = "preview.json"
	if prior, err := readBound(channels, clipplan.LegacyPreview()); err == nil {
		r.LegacyPreview = v.Digest(prior)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	preview := semver.Prerelease(tag) != ""
	r.Index = "native-stable.json"
	r.Failed = r.Index
	var stable []byte
	if preview {
		stable, err = readBound(channels, p.Index[1])
	} else if tag == clip.FinalTauri {
		stable, err = readBound(candidate, p.Index[1])
	} else {
		stable, err = fsx.Read(filepath.Join(candidate, r.Index), clipprofile.IndexLimit)
	}
	if err != nil {
		return err
	}
	r.StableDigest = v.Digest(stable)
	selected := stable
	if preview {
		r.Index = "native-preview.json"
		r.Failed = r.Index
		selected, err = fsx.Read(filepath.Join(candidate, r.Index), clipprofile.IndexLimit)
		if err != nil {
			return err
		}
		r.PreviewDigest = v.Digest(selected)
	}
	r.Failed = "github.json"
	raw := p.Inventory
	if tag != clip.FinalTauri || inventory != "" {
		if inventory == "" {
			return hostMissing
		}
		raw, err = fsx.Read(inventory, v.Limit)
		if err != nil {
			return err
		}
		if tag == clip.FinalTauri && v.Digest(raw) != p.Snapshot {
			return hostDigest
		}
	}
	pub, files, err := v.Inventory(raw, tag)
	if err != nil {
		return err
	}
	if tag != clip.FinalTauri && (pub.ID == p.ReleaseID || pub.ID == p.ChannelRelease || pub.Published.Before(p.Published)) {
		return hostMismatch
	}
	r.ReleaseID, r.ReleaseDigest = pub.ID, v.Digest(raw)
	q := clip.Request{Tag: tag, Channel: selected, GitHubSnapshot: raw}
	if tag == clip.FinalTauri {
		q.Channel, q.NativeChannel = legacy, stable
	}
	r.Failed = r.Index
	review, err := clip.Check(ctx, q)
	if err != nil {
		return err
	}
	if !review.ChannelValidated || review.Status != v.Pending || review.Code != v.ProofMissing {
		if review.Code == v.OK {
			return hostInvalid
		}
		return v.Failure{Code: review.Code}
	}
	var c historicalChannel
	if safejson.Decode(selected, &c) != nil || len(c.Tauri) != 0 || len(c.MyGo) != 6 {
		return hostMismatch
	}
	product := HostProduct{ID: p.ID, Repo: v.Owner + p.ID, Tag: tag, PublicKey: p.PublicKey, Snapshot: r.ReleaseDigest}
	// Only the six desktop channel payloads, six signatures and two zsync
	// files belong to this check. CLI and managed packages have their own gates.
	subset := map[string]v.Asset{}
	for _, e := range review.Entries {
		if e.Variant != clip.MyGo {
			continue
		}
		product.Targets = append(product.Targets, HostTarget{Component: "app", Variant: e.Variant, Target: e.Target, Name: e.Name, Proof: "minisign"})
		for _, name := range []string{e.Name, e.Name + ".sig"} {
			subset[name] = files[name]
		}
		if strings.HasSuffix(e.Target, "-appimage") {
			subset[e.Name+".zsync"] = files[e.Name+".zsync"]
		}
	}
	if len(product.Targets) != 6 || len(subset) != 14 {
		return hostMissing
	}
	r.ChannelValidated = true
	if err := r.inspectFiles(ctx, product, subset, dir, c); err != nil {
		return err
	}
	if dir == "" {
		return ctx.Err()
	}
	if r.Signed != 6 || r.ChannelEntries != 6 || r.Files != 14 || len(r.AppImages) != 2 {
		return hostMissing
	}
	if preview {
		for _, image := range r.AppImages {
			alias := image.Control
			alias.Name = filepath.Base(image.Route)
			r.Failed = alias.Name
			if _, err := readBound(candidate, alias); err != nil {
				return err
			}
			r.PreviewAliases++
		}
	}
	return ctx.Err()
}
