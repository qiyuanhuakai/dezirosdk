package release

import (
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

type channelFile struct {
	URL       string `json:"url"`
	Signature string `json:"signature"`
}
type historicalChannel struct {
	Version string                 `json:"version"`
	Notes   string                 `json:"notes"`
	Tauri   map[string]channelFile `json:"platforms"`
	MyGo    map[string]channelFile `json:"mygo_platforms"`
}

func (c *historicalChannel) consume(p HostProduct, t HostTarget, sig string) (string, error) {
	if !strings.HasSuffix(t.Target, "-setup") && !strings.HasSuffix(t.Target, "-appimage") && !strings.HasSuffix(t.Target, "-dmg") {
		return "", nil
	}
	parts := strings.Split(t.Target, "-")
	key := parts[0] + "-" + map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[parts[1]]
	group := c.Tauri
	if t.Variant == "mygo" {
		group = c.MyGo
	}
	data, ok := group[key]
	if !ok || data.URL != "https://github.com/"+p.Repo+"/releases/download/"+p.Tag+"/"+t.Name || data.Signature != sig {
		return "", hostMismatch
	}
	delete(group, key)
	return key, nil
}

// The two archived host profiles are closed sets. In particular, a caller
// cannot silently drop the Minisign requirement or turn a package-manager
// asset into a portable download by changing the matrix.
func (p HostProduct) matrix(assets map[string]v.Asset) error {
	if p.ID == clipprofile.ID {
		// This archived candidate format describes two desktops only. A
		// native-only channel is inspected separately by verify/clip.
		if clipprofile.NativeOnly(p.Tag) {
			return hostMismatch
		}
		if len(p.Targets) != 24 {
			return hostMissing
		}
	}
	seen := map[string]bool{}
	names := map[string]bool{}
	for _, t := range p.Targets {
		key := t.Component + "/" + t.Variant + "/" + t.Target
		a, ok := assets[t.Name]
		if !ok || !a.Valid() || !v.ValidTarget(t.Target) || seen[key] || names[t.Name] {
			return hostMismatch
		}
		seen[key] = true
		names[t.Name] = true
		r := v.Release{Schema: 1, ID: p.ID, Version: p.Tag, Expires: time.Unix(1, 0), Targets: map[string]v.Asset{t.Target: a}}
		if err := r.Validate(); err != nil {
			return err
		}
		if p.ID == "dezirobroso" {
			if t.Component != "app" || t.Variant != "native" || t.Target != "windows-amd64-setup" || t.Proof != "sha256" {
				return hostMismatch
			}
			continue
		}
		if t.Name != clipprofile.File(p.Tag, t.Variant, t.Target) {
			return hostMismatch
		}
		parts := strings.Split(t.Target, "-")
		switch t.Component {
		case "cli":
			if t.Variant != "dzc" || parts[0] == "darwin" || parts[2] != "portable" || t.Proof != "sha256" || !strings.HasPrefix(t.Name, "dzc-") || !assets[t.Name+".sha256"].Valid() {
				return hostMismatch
			}
		case "app":
			if t.Variant != "tauri" && t.Variant != "mygo" || strings.Contains(strings.ToLower(t.Name), "mygo") != (t.Variant == "mygo") {
				return hostMismatch
			}
			if parts[2] == "managed" {
				if t.Target != "linux-amd64-managed" || t.Proof != "github" || !strings.HasSuffix(t.Name, ".pkg.tar.zst") {
					return hostMismatch
				}
				continue
			}
			if t.Proof != "minisign" || !assets[t.Name+".sig"].Valid() {
				return hostMissing
			}
			switch parts[2] {
			case "setup":
				if parts[0] != "windows" || !strings.HasSuffix(t.Name, "-setup.exe") {
					return hostMismatch
				}
			case "appimage":
				if !strings.HasSuffix(t.Name, ".AppImage") {
					return hostMismatch
				}
			case "deb", "rpm":
				if !strings.HasSuffix(t.Name, "."+parts[2]) {
					return hostMismatch
				}
			case "dmg":
				if t.Variant != "mygo" || !strings.HasSuffix(t.Name, ".dmg") {
					return hostMismatch
				}
			default:
				return hostMismatch
			}
		default:
			return hostMismatch
		}
	}
	return nil
}

func (r *HostReport) inspect(ctx context.Context, p HostProduct, base, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	assets, err := p.metadata(filepath.Join(base, p.ID, p.Tag))
	if err != nil {
		return err
	}
	if err = p.matrix(assets); err != nil {
		return err
	}
	if dir != "" {
		dir = filepath.Join(dir, p.ID, p.Tag)
	}
	return r.inspectSet(ctx, p, assets, dir)
}

func (r *HostReport) inspectSet(ctx context.Context, p HostProduct, assets map[string]v.Asset, dir string) error {
	var channel historicalChannel
	if dir != "" {
		if p.Channel != nil {
			b, err := readBound(dir, *p.Channel)
			if err != nil {
				return err
			}
			if safejson.Decode(b, &channel) != nil || channel.Version != strings.TrimPrefix(p.Tag, "v") || len(channel.MyGo) != 6 || len(channel.Tauri) != 4 {
				return hostMismatch
			}
			r.ChannelDigest = v.Digest(b)
		}
	}
	return r.inspectFiles(ctx, p, assets, dir, channel)
}

// inspectFiles consumes exactly the validated target set once. The caller
// owns the channel maps and has already verified the intended projection.
func (r *HostReport) inspectFiles(ctx context.Context, p HostProduct, assets map[string]v.Asset, dir string, channel historicalChannel) error {
	var err error
	remaining := maps.Clone(assets)
	for _, t := range p.Targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		r.Failed = p.ID + "/" + t.Variant + "/" + t.Target
		e := HostEvidence{ID: p.ID, Version: p.Tag, Target: t, Asset: assets[t.Name], Verification: "metadata_only"}
		if dir != "" {
			path := filepath.Join(dir, t.Name)
			var actual v.Asset
			switch t.Proof {
			case "minisign":
				sigName := t.Name + ".sig"
				raw, err := readBound(dir, assets[sigName])
				if err != nil {
					return err
				}
				sig := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
				if p.ID == clipprofile.ID && (p.Tag == clipprofile.FinalTauri || clipprofile.NativeOnly(p.Tag)) && strings.HasSuffix(t.Target, "-appimage") {
					controlName := t.Name + ".zsync"
					control, err := readBound(dir, assets[controlName])
					if err != nil {
						return err
					}
					arch := strings.Split(t.Target, "-")[1]
					route, url := clipprofile.ImageRoute(p.Tag, t.Variant, t.Target)
					image, err := artifact.InspectAppImage(ctx, path, p.Tag, p.PublicKey, sig, arch, route, url, control)
					if err != nil {
						return err
					}
					if image.Control != assets[controlName] {
						return hostDigest
					}
					actual = image.Asset
					r.AppImages = append(r.AppImages, image)
					delete(remaining, controlName)
					r.Files++
				} else {
					actual, err = artifact.MeasureTauri(ctx, path, p.Tag, p.PublicKey, sig)
				}
				if err != nil {
					return err
				}
				e.Channel, err = channel.consume(p, t, sig)
				if err != nil {
					return err
				}
				if e.Channel != "" {
					r.ChannelEntries++
				}
				e.Verification = "minisign_and_sha256"
				delete(remaining, sigName)
				r.Files++
				r.Signed++
			case "sha256":
				checkFile := "SHA256SUMS.txt"
				if t.Component == "cli" {
					checkFile = t.Name + ".sha256"
				}
				raw, err := readBound(dir, assets[checkFile])
				if err != nil {
					return err
				}
				if err := oneChecksum(raw, e.Asset); err != nil {
					return err
				}
				if t.Component == "cli" {
					a, err := artifact.Inspect(ctx, path, t.Target)
					if err != nil {
						return err
					}
					want := "dzc"
					if a.Binary.OS == "windows" {
						want += ".exe"
					}
					if a.Binary.Entry != want {
						return hostMismatch
					}
					e.Binary = &a.Binary
					actual = a.Asset
					r.Archived++
				} else {
					actual, err = artifact.Measure(ctx, path)
					if err != nil {
						return err
					}
				}
				e.Verification = "checksum_and_sha256"
				delete(remaining, checkFile)
				r.Files++
			case "github":
				actual, err = artifact.Measure(ctx, path)
				if err != nil {
					return err
				}
				e.Verification = "public_sha256_only"
			default:
				return hostInvalid
			}
			if actual != e.Asset {
				return hostDigest
			}
			delete(remaining, t.Name)
			r.Files++
		}
		r.Evidence = append(r.Evidence, e)
	}
	if dir == "" {
		return nil
	}
	if len(channel.MyGo)+len(channel.Tauri) != 0 {
		return hostMissing
	}
	for _, name := range slices.Sorted(maps.Keys(remaining)) {
		r.Failed = p.ID + "/" + name
		if p.ID != "dezirclip" || name != "dezirclip-candidate.json" && !strings.HasSuffix(name, ".src.tar.gz") {
			return hostMismatch
		}
		a, err := artifact.Measure(ctx, filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if a != remaining[name] {
			return hostDigest
		}
		r.Files++
	}
	return ctx.Err()
}
