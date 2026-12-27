package clip

import (
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Check every declared file, not merely the ones the updater can install.
// The channel's desktop packages and matching .sig assets are required.
// Known optional Linux and standalone CLI packages must have their partners.
// A new naming convention or file type requires explicit review.
func (r *Report) inventory(raw []byte) (map[string]v.Asset, error) {
	info, files, err := v.Inventory(raw, r.Tag)
	if err != nil {
		return nil, err
	}
	r.ReleaseID = info.ID
	r.ReleaseFiles = len(files)
	r.ReleaseDigest = v.Digest(raw)
	pairs := map[string]string{"dezirclip-candidate.json": ""}
	pair := func(name, sidecar string) {
		if name != "" {
			pairs[name] = sidecar
			pairs[sidecar] = name
		}
	}
	for _, e := range r.Entries {
		pair(e.Name, e.Name+".sig")
		if _, ok := files[e.Name]; !ok {
			return nil, v.Failure{Code: v.ProofMissing}
		}
		if strings.HasSuffix(e.Target, "-appimage") && (r.Tag == FinalTauri || clipprofile.NativeOnly(r.Tag)) {
			pairs[e.Name+".zsync"] = e.Name
			if !files[e.Name+".zsync"].Valid() {
				return nil, v.Failure{Code: v.ProofMissing}
			}
		}
	}
	for _, variant := range []string{MyGo, Tauri} {
		for _, target := range []string{"linux-amd64-deb", "linux-arm64-deb", "linux-amd64-rpm", "linux-arm64-rpm"} {
			name := clipprofile.File(r.Tag, variant, target)
			pair(name, name+".sig")
		}
		name := clipprofile.File(r.Tag, variant, "linux-amd64-managed")
		pair(name, strings.TrimSuffix(name, "-x86_64.pkg.tar.zst")+".src.tar.gz")
	}
	for _, target := range []string{"windows-amd64-portable", "windows-arm64-portable", "linux-amd64-portable", "linux-arm64-portable"} {
		name := clipprofile.File(r.Tag, "dzc", target)
		pair(name, name+".sha256")
	}
	// Reject unexpected assets first, independent of iteration order.
	for name := range files {
		if _, ok := pairs[name]; !ok {
			return nil, v.Failure{Code: v.TargetMismatch}
		}
	}
	for name := range files {
		if other := pairs[name]; other != "" && !files[other].Valid() {
			return nil, v.Failure{Code: v.ProofMissing}
		}
	}
	return files, nil
}
