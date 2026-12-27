// Package clip supplies a read-only DezirClip host adapter. It never launches a
// helper, selects a cross-desktop installer, or creates an installation permit.
package clip

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
	"golang.org/x/mod/semver"
)

const (
	FinalTauri = clipprofile.FinalTauri
	MyGo       = clipprofile.MyGo
	Tauri      = clipprofile.Tauri
)

// Request.Tag is an independently expected release tag. An optional installed
// tuple enables migration advice. The channel is untrusted, even with signed
// files. PublicKey must be pinned by the host, never taken from the channel.
type Request struct {
	Tag                      string
	Current, Variant, Target string
	Preview                  bool
	Channel                  []byte
	NativeChannel            []byte
	GitHubSnapshot           []byte
	Artifacts, PublicKey     string
}

type Entry struct {
	Variant  string   `json:"variant"`
	Target   string   `json:"target"`
	Platform string   `json:"platform"`
	Name     string   `json:"name"`
	Verified *v.Asset `json:"verified,omitempty"`
}

type Report struct {
	Schema           int      `json:"schema"`
	Engine           string   `json:"engineBuild"`
	Scope            string   `json:"scope"`
	Tag              string   `json:"tag"`
	LastTauri        string   `json:"lastTauri"`
	Phase            string   `json:"phase,omitempty"`
	Status           v.Status `json:"status"`
	Code             v.Code   `json:"code"`
	Current          string   `json:"current,omitempty"`
	Variant          string   `json:"installedVariant,omitempty"`
	Target           string   `json:"target,omitempty"`
	Advice           string   `json:"advice,omitempty"`
	Bridge           string   `json:"requiredBridge,omitempty"`
	Indexes          []string `json:"clientIndexes,omitempty"`
	ChannelDigest    string   `json:"channelSHA256,omitempty"`
	ChannelValidated bool     `json:"channelValidated,omitempty"`
	NativeDigest     string   `json:"nativeChannelSHA256,omitempty"`
	NativeMatches    int      `json:"nativeEntriesMatched,omitempty"`
	ReleaseDigest    string   `json:"releaseSHA256,omitempty"`
	ReleaseID        int64    `json:"releaseID,omitempty"`
	ReleaseFiles     int      `json:"releaseFiles,omitempty"`
	ReleaseValidated bool     `json:"releaseValidated,omitempty"`
	Entries          []Entry  `json:"expected,omitempty"`
	Checked          int      `json:"minisignVerified"`
	ProductionReady  bool     `json:"productionReady"`
}

type channelEntry struct {
	URL       string `json:"url"`
	Signature string `json:"signature"`
}
type channel struct {
	Version string                  `json:"version"`
	Notes   string                  `json:"notes"`
	Legacy  map[string]channelEntry `json:"platforms"`
	Native  map[string]channelEntry `json:"mygo_platforms"`
}

func matrix(tag string) []Entry {
	var entries []Entry
	for _, variant := range []string{MyGo, Tauri} {
		for _, p := range []struct{ os, kind string }{{"windows", "setup"}, {"linux", "appimage"}, {"darwin", "dmg"}} {
			for _, arch := range []string{"amd64", "arm64"} {
				target := p.os + "-" + arch + "-" + p.kind
				name := clipprofile.File(tag, variant, target)
				if name == "" {
					continue
				}
				machine := "x86_64"
				if arch == "arm64" {
					machine = "aarch64"
				}
				entries = append(entries, Entry{Variant: variant, Target: target, Platform: p.os + "-" + machine, Name: name})
			}
		}
	}
	return entries
}

// Check returns a planning report without a channel, a pending structural
// review with just a channel, or package measurements given files and a key.
// An OK result is scoped to that operation. It cannot authorize publication.
func Check(ctx context.Context, q Request) (Report, error) {
	r := Report{Schema: 1, Engine: v.Build, Scope: "release_plan", LastTauri: FinalTauri, Status: v.Deny, Code: v.InvalidSchema}
	if err := ctx.Err(); err != nil {
		r.Code = v.Cancelled
		return r, err
	}
	if !v.ValidTag(q.Tag) || semver.Compare(q.Tag, "v0.3.0") < 0 || (q.Artifacts == "") != (q.PublicKey == "") || q.Artifacts != "" && (q.Channel == nil || !artifact.ValidTauriKey(q.PublicKey)) {
		return r, nil
	}
	if q.NativeChannel != nil && (q.Tag != FinalTauri || q.Channel == nil) {
		return r, nil
	}
	r.Tag = q.Tag
	r.Phase = "dual"
	if q.Tag == FinalTauri {
		r.Phase = "final-tauri"
	}
	if clipprofile.NativeOnly(q.Tag) {
		r.Phase = "mygo-only"
	}
	r.Entries = matrix(q.Tag)
	installed := q.Current != "" || q.Variant != "" || q.Target != "" || q.Preview
	if installed {
		if !v.ValidVersion(q.Current) || q.Variant != MyGo && q.Variant != Tauri || !v.ValidTarget(q.Target) {
			return r, nil
		}
		r.Current, r.Variant, r.Target = v.Version(q.Current), q.Variant, q.Target
		if q.Variant == Tauri && (clipprofile.NativeOnly(r.Current) || strings.HasPrefix(q.Target, "darwin-")) {
			r.Code = v.TargetMismatch
			return r, nil
		}
		switch q.Target {
		case "windows-amd64-setup", "windows-arm64-setup", "linux-amd64-appimage", "linux-arm64-appimage", "darwin-amd64-dmg", "darwin-arm64-dmg":
		default:
			r.Code = v.NoTarget
			return r, nil
		}
		prefix := ""
		if q.Variant == MyGo && semver.Compare(r.Current, FinalTauri) >= 0 {
			prefix = "native-"
		}
		r.Indexes = []string{prefix + "stable.json"}
		if q.Preview {
			r.Indexes = append(r.Indexes, prefix+"preview.json")
		}
	}
	var files map[string]v.Asset
	if q.GitHubSnapshot != nil {
		r.Scope = "release_inventory"
		var err error
		files, err = r.inventory(q.GitHubSnapshot)
		if err != nil {
			r.Code = v.CodeOf(err)
			if r.Code == v.ProofMissing {
				r.Status = v.Pending
			}
			return r, nil
		}
		r.ReleaseValidated = true
	}
	if q.Channel != nil {
		r.Scope = "channel_structure"
		if len(q.Channel) > clipprofile.IndexLimit {
			return r, nil
		}
		r.ChannelDigest = v.Digest(q.Channel)
		if q.Artifacts != "" {
			r.Scope = "channel_and_signed_files"
		}
		if files != nil {
			r.Scope = "inventory_and_" + r.Scope
		}
		if err := r.inspect(ctx, q, files); err != nil {
			r.Code = v.CodeOf(err)
			if ctx.Err() != nil {
				r.Code = v.Cancelled
				return r, ctx.Err()
			}
			if errors.Is(err, os.ErrNotExist) || r.Code == v.ProofMissing {
				r.Status, r.Code = v.Pending, v.ProofMissing
			} else if r.Code == v.ConfigError {
				return r, err
			}
			return r, nil
		}
	}
	r.ChannelValidated = q.Channel != nil
	r.Status, r.Code = v.Allow, v.OK
	if installed {
		switch {
		case semver.Compare(q.Tag, r.Current) <= 0:
			r.Status, r.Code = v.NoChange, v.Current
		case !q.Preview && semver.Prerelease(q.Tag) != "":
			r.Status, r.Code = v.NoChange, v.WaitForStable
		case q.Variant == Tauri && clipprofile.NativeOnly(q.Tag):
			r.Status, r.Code, r.Advice = v.Pending, v.ManualMigration, "manual_migration_to_mygo"
		case q.Variant == MyGo && clipprofile.NativeOnly(q.Tag) && semver.Compare(r.Current, FinalTauri) < 0:
			r.Status, r.Code, r.Advice, r.Bridge = v.Pending, v.BridgeRequired, "upgrade_mygo_bridge_first", FinalTauri
		case q.Variant == MyGo && q.Tag == FinalTauri:
			r.Advice = "switch_to_native_channels"
		case q.Variant == Tauri && q.Tag == FinalTauri:
			r.Advice = "final_tauri_release"
		default:
			r.Advice = "same_desktop_only"
		}
	}
	if (q.Channel != nil || q.GitHubSnapshot != nil) && q.Artifacts == "" && r.Status == v.Allow {
		r.Status, r.Code = v.Pending, v.ProofMissing
	}
	return r, nil
}

func (r *Report) inspect(ctx context.Context, q Request, files map[string]v.Asset) error {
	var c channel
	if safejson.Decode(q.Channel, &c) != nil {
		return v.Failure{Code: v.InvalidSchema}
	}
	if c.Version != strings.TrimPrefix(q.Tag, "v") {
		return v.Failure{Code: v.VersionConflict}
	}
	if clipprofile.NativeOnly(q.Tag) {
		// v0.3.3 passes raw JSON to the Rust host. Its ManualManifest
		// requires a platforms object even when only MyGo is selected.
		if c.Legacy == nil {
			return v.Failure{Code: v.InvalidSchema}
		}
		if len(c.Legacy) > 0 {
			return v.Failure{Code: v.TargetMismatch}
		}
	}
	if q.NativeChannel != nil {
		// Both indexes must lead to the very same signed Native packages.
		// The independent index cannot carry even one legacy target.
		var n channel
		if len(q.NativeChannel) > clipprofile.IndexLimit || safejson.Decode(q.NativeChannel, &n) != nil || n.Legacy == nil {
			return v.Failure{Code: v.InvalidSchema}
		}
		if n.Version != c.Version {
			return v.Failure{Code: v.VersionConflict}
		}
		if len(n.Legacy) != 0 || len(n.Native) != 6 || !maps.Equal(c.Native, n.Native) {
			return v.Failure{Code: v.TargetMismatch}
		}
		r.NativeDigest = v.Digest(q.NativeChannel)
		r.NativeMatches = len(n.Native)
	}
	// Check all keys and exact URLs before opening any package. The required
	// legacy map must never point at a MyGo executable.
	signatures := make([]string, len(r.Entries))
	for i, entry := range r.Entries {
		m := c.Native
		if entry.Variant == Tauri {
			m = c.Legacy
		}
		file, ok := m[entry.Platform]
		if !ok || file.Signature == "" {
			return v.Failure{Code: v.ProofMissing}
		}
		if len(file.Signature) > 8192 || file.URL != clipprofile.DownloadURL(q.Tag, entry.Name) {
			return v.Failure{Code: v.TargetMismatch}
		}
		// The observed release sidecars contain exactly the Base64 packet,
		// with no newline. Tie each advertised packet to the release asset.
		if files != nil {
			sig := files[entry.Name+".sig"]
			if int64(len(file.Signature)) != sig.Size || v.Digest([]byte(file.Signature)) != sig.SHA256 {
				return v.Failure{Code: v.DigestMismatch}
			}
		}
		delete(m, entry.Platform)
		signatures[i] = file.Signature
	}
	if len(c.Native)+len(c.Legacy) > 0 {
		return v.Failure{Code: v.TargetMismatch}
	}
	if q.Artifacts == "" {
		return ctx.Err()
	}
	for i, entry := range r.Entries {
		a, err := artifact.MeasureTauri(ctx, filepath.Join(q.Artifacts, entry.Name), q.Tag, q.PublicKey, signatures[i])
		if err != nil {
			return err
		}
		if files != nil {
			if a.Size != files[entry.Name].Size {
				return v.Failure{Code: v.SizeMismatch}
			}
			if a != files[entry.Name] {
				return v.Failure{Code: v.DigestMismatch}
			}
		}
		r.Entries[i].Verified = &a
		r.Checked++
	}
	return ctx.Err()
}
