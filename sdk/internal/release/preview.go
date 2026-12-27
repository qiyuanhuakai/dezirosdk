package release

import (
	"context"
	"path/filepath"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/mod/semver"
)

// PreviewRecord describes the existing Native preview only. Counts for the
// proposed release stay separate so that a partial check cannot borrow them.
type PreviewRecord struct {
	Tag       string    `json:"tag"`
	ReleaseID int64     `json:"releaseID"`
	Inventory v.Asset   `json:"inventory"`
	Index     v.Asset   `json:"index"`
	Aliases   []v.Asset `json:"aliases"`
	Files     int       `json:"releaseFilesMatched"`
	Signed    int       `json:"minisignVerified"`
}

func previewNames() []string {
	return []string{"native-preview.json", "DezirClip-MyGo-preview-amd64.AppImage.zsync", "DezirClip-MyGo-preview-aarch64.AppImage.zsync"}
}

func channelAsset(name string, b []byte) v.Asset {
	return v.Asset{Name: name, Size: int64(len(b)), SHA256: v.Digest(b)}
}

// Review the previous capture with the same pinned key and full desktop
// checks as the next release. No supplied report is trusted as evidence.
func (r *CutoverReport) priorPreview(ctx context.Context, p clipplan.Metadata, q CutoverRequest) (*PreviewRecord, error) {
	dir := filepath.Join(q.Previous, "channels")
	const index = "native-preview.json"
	r.Failed = "previous/" + index
	raw, err := fsx.Read(filepath.Join(dir, index), clipprofile.IndexLimit)
	if err != nil {
		return nil, err
	}
	var c historicalChannel
	if safejson.Decode(raw, &c) != nil {
		return nil, hostInvalid
	}
	tag := "v" + c.Version
	if !v.ValidTag(tag) || semver.Prerelease(tag) == "" || semver.Compare(tag, p.Tag) <= 0 {
		return nil, hostMismatch
	}
	if semver.Compare(q.Tag, tag) <= 0 {
		return nil, v.Failure{Code: v.CatalogRollback}
	}
	prev := CutoverReport{Tag: tag}
	inventory := filepath.Join(q.Previous, "github.json")
	if err := prev.inspectIndexes(ctx, p, dir, dir, inventory, filepath.Join(q.Previous, "files")); err != nil {
		r.Failed = "previous/" + prev.Failed
		return nil, err
	}
	if prev.PreviewDigest != v.Digest(raw) {
		return nil, hostDigest
	}
	r.Failed = "previous/preview.json"
	if prev.LegacyPreview != clipplan.LegacyPreview().SHA256 {
		return nil, hostMissing
	}
	if prev.Signed != 6 || prev.Files != 14 || prev.PreviewAliases != 2 || len(prev.AppImages) != 2 || !prev.ChannelValidated {
		return nil, hostMissing
	}
	r.Failed = "previous/github.json"
	snapshot, err := fsx.Read(inventory, v.Limit)
	if err != nil {
		return nil, err
	}
	if prev.ReleaseDigest != v.Digest(snapshot) {
		return nil, hostDigest
	}
	record := &PreviewRecord{Tag: tag, ReleaseID: prev.ReleaseID, Inventory: channelAsset("github.json", snapshot), Index: channelAsset(index, raw), Files: prev.Files, Signed: prev.Signed}
	for _, image := range prev.AppImages {
		control := image.Control
		control.Name = filepath.Base(image.Route)
		record.Aliases = append(record.Aliases, control)
	}
	return record, nil
}

// Re-read both sets of six active files, including the two pinned legacy
// indexes. A change between separate captures or during staging blocks output.
func (r *CutoverReport) checkPrevious(p clipplan.Metadata, q CutoverRequest) error {
	old := r.Previous
	channels := []v.Asset{p.Index[0], clipplan.LegacyPreview(), p.Index[1], old.Index}
	channels = append(channels, old.Aliases...)
	for _, a := range channels {
		r.Failed = "previous/" + a.Name
		if _, err := readBound(filepath.Join(q.Previous, "channels"), a); err != nil {
			return err
		}
		r.Failed = a.Name
		if _, err := readBound(q.Channels, a); err != nil {
			return err
		}
	}
	r.Failed = "previous/github.json"
	original, err := readBound(q.Previous, old.Inventory)
	if err != nil {
		return err
	}
	before, _, err := v.Inventory(original, old.Tag)
	if err != nil {
		return err
	}
	r.Failed = "github.json"
	proposed, err := fsx.Read(q.Inventory, v.Limit)
	if err != nil {
		return err
	}
	if r.ReleaseDigest != "" && r.ReleaseDigest != v.Digest(proposed) {
		return hostDigest
	}
	after, _, err := v.Inventory(proposed, q.Tag)
	if err != nil {
		return err
	}
	if after.ID == before.ID {
		return hostMismatch
	}
	if !after.Published.After(*before.Published) {
		return v.Failure{Code: v.CatalogRollback}
	}
	seen := map[int64]bool{}
	for _, a := range before.Assets {
		seen[a.ID] = true
	}
	for _, a := range after.Assets {
		if seen[a.ID] {
			return hostMismatch
		}
	}
	return nil
}
