package release

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
	"golang.org/x/mod/semver"
)

// Use only public fields, in the order used for archived GitHub snapshots.
// The ordinary release verifier remains responsible for artifact policy.
const assetFields = "{name,id,size,state,digest,updated_at}"
const tagFields = "{id,tag_name,prerelease,draft,published_at,assets:[.assets[]|" + assetFields + "]}"
const listFields = "[.[]|" + assetFields + "]"

type publicAsset struct {
	Name    string    `json:"name"`
	ID      int64     `json:"id"`
	Size    int64     `json:"size"`
	State   string    `json:"state"`
	Digest  string    `json:"digest"`
	Updated time.Time `json:"updated_at"`
}
type publicListing struct {
	ID        int64         `json:"id"`
	Tag       string        `json:"tag_name"`
	Preview   *bool         `json:"prerelease"`
	Draft     *bool         `json:"draft"`
	Published time.Time     `json:"published_at"`
	Assets    []publicAsset `json:"assets"`
}

type CaptureReport struct {
	Schema          int           `json:"schema"`
	Engine          string        `json:"engineBuild"`
	Scope           string        `json:"scope"`
	Status          v.Status      `json:"status"`
	Code            v.Code        `json:"code"`
	Failed          string        `json:"failed,omitempty"`
	Tag             string        `json:"tag,omitempty"`
	Observed        *time.Time    `json:"observedAt,omitempty"`
	ReleaseID       int64         `json:"releaseID,omitempty"`
	ReleaseFiles    int           `json:"releaseFiles"`
	ReleaseDigest   string        `json:"releaseSHA256,omitempty"`
	ChannelID       int64         `json:"channelReleaseID,omitempty"`
	ChannelCount    int           `json:"channelAssets"`
	Active          []publicAsset `json:"activeChannels,omitempty"`
	Written         bool          `json:"captured"`
	ProductionReady bool          `json:"productionReady"`
}

// Capture takes an explicit public snapshot with GitHub CLI. A successful
// capture says nothing about the signatures of the installers themselves.
func Capture(ctx context.Context, tag, output string) (CaptureReport, error) {
	return capture(ctx, tag, output, ghPublic)
}

func capture(ctx context.Context, tag, output string, get publicRead) (CaptureReport, error) {
	r := CaptureReport{Schema: 1, Engine: v.Build, Scope: "public_native_inputs", Code: v.InvalidSchema, Status: v.Deny}
	if !v.ValidTag(tag) || semver.Compare(tag, clip.FinalTauri) < 0 || output == "" {
		return r, nil
	}
	r.Tag = tag
	if err := r.collect(ctx, filepath.Clean(output), get); err != nil {
		if ctx.Err() != nil {
			r.Code = v.Cancelled
			return r, ctx.Err()
		}
		r.Code = v.CodeOf(err)
		switch r.Code {
		case v.ProofMissing:
			r.Status = v.Pending
		case v.ConfigError:
			r.Code = v.StorageError
		}
		return r, nil
	}
	now := time.Now().UTC()
	r.Observed = &now
	r.Status, r.Code, r.Written, r.Failed = v.Allow, v.OK, true, ""
	return r, nil
}

func (r *CaptureReport) collect(ctx context.Context, output string, get publicRead) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.Failed = "output"
	if _, err := os.Lstat(output); err == nil {
		return v.Failure{Code: v.CatalogConflict}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info, err := os.Stat(filepath.Dir(output)); err != nil || !info.IsDir() {
		return v.Failure{Code: v.StorageError}
	}
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		return err
	}
	network, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	r.Failed = "github.json"
	release, err := observe(network, r.Tag, get)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(release, "", "  ")
	if err != nil {
		return hostInvalid
	}
	raw = append(raw, '\n')
	if r.Tag == p.Tag {
		if v.Digest(raw) != p.Snapshot {
			return hostDigest
		}
	} else if release.ID == p.ReleaseID || release.ID == p.ChannelRelease || release.Published.Before(p.Published) {
		return hostMismatch
	}
	plan, err := clip.Check(ctx, clip.Request{Tag: r.Tag, GitHubSnapshot: raw})
	if err != nil {
		return err
	}
	if !plan.ReleaseValidated || plan.Status != v.Pending || plan.Code != v.ProofMissing {
		if plan.Code == v.OK {
			return hostInvalid
		}
		return v.Failure{Code: plan.Code}
	}
	r.ReleaseID, r.ReleaseFiles, r.ReleaseDigest = release.ID, len(release.Assets), v.Digest(raw)
	r.Failed = "updater-channels"
	channels, err := observe(network, "updater-channels", get)
	if err != nil {
		return err
	}
	if channels.ID != p.ChannelRelease || !*channels.Preview {
		return hostMismatch
	}
	r.ChannelID, r.ChannelCount = channels.ID, len(channels.Assets)
	active, err := selectChannels(channels.Assets)
	if err != nil {
		return err
	}
	data := map[string][]byte{}
	for _, a := range active {
		r.Failed = a.Name
		b, err := get(network, "assets/"+strconv.FormatInt(a.ID, 10), "")
		if err != nil {
			return err
		}
		if int64(len(b)) != a.Size {
			return v.Failure{Code: v.SizeMismatch}
		}
		if "sha256:"+v.Digest(b) != a.Digest {
			return hostDigest
		}
		data[a.Name] = b
	}
	if err := r.checkCaptured(ctx, p, raw, data); err != nil {
		return err
	}

	// Look up both tags again after reading their channel bytes. Discard
	// the collection if either public release changed during capture.
	for _, before := range []publicListing{release, channels} {
		r.Failed = before.Tag
		after, err := readTag(network, before.Tag, get)
		if err != nil {
			return err
		}
		if after.ID != before.ID || *after.Preview != *before.Preview || !after.Published.Equal(before.Published) || !slices.Equal(after.Assets, before.Assets) {
			return v.Failure{Code: v.CatalogConflict}
		}
	}
	r.Failed = "output"
	if err := fsx.FreshDir(output, func(tmp string) error {
		if err := fsx.Write(filepath.Join(tmp, "github.json"), raw, 0600); err != nil {
			return err
		}
		for _, a := range active {
			if err := fsx.Write(filepath.Join(tmp, "channels", a.Name), data[a.Name], 0600); err != nil {
				return err
			}
		}
		return ctx.Err()
	}); err != nil {
		return err
	}
	r.Active = active
	return nil
}

func readTag(ctx context.Context, tag string, get publicRead) (publicListing, error) {
	var rel publicListing
	raw, err := get(ctx, "tags/"+tag, tagFields)
	if err != nil {
		return rel, err
	}
	if len(raw) > v.Limit || safejson.Decode(raw, &rel) != nil || rel.Tag != tag || rel.ID < 1 || rel.Preview == nil || rel.Draft == nil || *rel.Draft || rel.Published.IsZero() || len(rel.Assets) == 0 || len(rel.Assets) > 800 {
		return publicListing{}, hostInvalid
	}
	return rel, nil
}

// Account for every advertised attachment, including prior and pending
// names. A second endpoint supplies the independently paginated list.
func observe(ctx context.Context, tag string, get publicRead) (publicListing, error) {
	rel, err := readTag(ctx, tag, get)
	if err != nil {
		return rel, err
	}
	base := strconv.FormatInt(rel.ID, 10) + "/assets?per_page=100&page="
	count := 0
	for page := 1; ; page++ {
		b, err := get(ctx, base+strconv.Itoa(page), listFields)
		if err != nil {
			return rel, err
		}
		var listed []publicAsset
		if len(b) > v.Limit || safejson.Decode(b, &listed) != nil || len(listed) > 100 {
			return rel, hostInvalid
		}
		end := count + len(listed)
		if end > len(rel.Assets) || !slices.Equal(listed, rel.Assets[count:end]) {
			return rel, v.Failure{Code: v.CatalogConflict}
		}
		count = end
		if len(listed) < 100 {
			break
		}
	}
	if count != len(rel.Assets) {
		return rel, hostMissing
	}
	return rel, nil
}

func selectChannels(all []publicAsset) ([]publicAsset, error) {
	names := append([]string{"stable.json", "preview.json", "native-stable.json"}, previewNames()...)
	byName := map[string]publicAsset{}
	ids := map[int64]bool{}
	for _, a := range all {
		key := strings.ToLower(a.Name)
		if a.ID < 1 || ids[a.ID] || byName[key].ID != 0 || !v.ValidFile(a.Name) || a.State != "uploaded" || a.Updated.IsZero() {
			return nil, hostInvalid
		}
		if strings.Contains(key, "-pending-") {
			return nil, v.Failure{Code: v.CatalogConflict}
		}
		ids[a.ID] = true
		byName[key] = a
	}
	var active []publicAsset
	for i, name := range names {
		a, ok := byName[strings.ToLower(name)]
		if !ok {
			if i < 3 {
				return nil, hostMissing
			}
			continue
		}
		if a.Name != name || a.Size < 1 || a.Size > v.Limit || strings.HasSuffix(name, ".json") && a.Size > clipprofile.IndexLimit || !strings.HasPrefix(a.Digest, "sha256:") {
			return nil, hostInvalid
		}
		active = append(active, a)
	}
	if len(active) != 3 && len(active) != 6 {
		return nil, hostMissing
	}
	return active, nil
}

func (r *CaptureReport) checkCaptured(ctx context.Context, p clipplan.Metadata, inventory []byte, files map[string][]byte) error {
	for _, a := range []v.Asset{p.Index[0], clipplan.LegacyPreview()} {
		r.Failed = a.Name
		if v.Digest(files[a.Name]) != a.SHA256 {
			return hostDigest
		}
	}
	for _, name := range []string{"native-stable.json", "native-preview.json"} {
		b, ok := files[name]
		if !ok {
			continue
		}
		r.Failed = name
		if name == p.Index[1].Name && v.Digest(b) == p.Index[1].SHA256 {
			continue
		}
		var index historicalChannel
		if safejson.Decode(b, &index) != nil {
			return hostInvalid
		}
		tag := "v" + index.Version
		if !v.ValidTag(tag) || semver.Compare(tag, p.Tag) <= 0 || (semver.Prerelease(tag) != "") != (name == "native-preview.json") {
			return hostMismatch
		}
		q := clip.Request{Tag: tag, Channel: b}
		if tag == r.Tag {
			q.GitHubSnapshot = inventory
		}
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
		// The release and active preview can be observed at different
		// stages. Only bind aliases to this inventory for the same tag.
		if tag == r.Tag && name == "native-preview.json" {
			_, assets, err := v.Inventory(inventory, tag)
			if err != nil {
				return err
			}
			for _, e := range review.Entries {
				if !strings.HasSuffix(e.Target, "-appimage") {
					continue
				}
				route, _ := clipprofile.ImageRoute(tag, e.Variant, e.Target)
				r.Failed = filepath.Base(route)
				if v.Digest(files[r.Failed]) != assets[e.Name+".zsync"].SHA256 {
					return hostDigest
				}
			}
		}
	}
	return nil
}
