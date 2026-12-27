package verify

import (
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"golang.org/x/mod/semver"
)

// PublicRelease is a reduced public metadata snapshot. The dates and checksums
// describe a release. None of these fields is a source provenance signature.
type PublicRelease struct {
	ID        int64         `json:"id,omitempty"`
	Tag       string        `json:"tag_name"`
	Draft     *bool         `json:"draft"`
	Published *time.Time    `json:"published_at"`
	Preview   *bool         `json:"prerelease"`
	Assets    []PublicAsset `json:"assets"`
}

type PublicAsset struct {
	ID        int64     `json:"id,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
	Name      string    `json:"name"`
	State     string    `json:"state"`
	Size      int64     `json:"size"`
	Digest    string    `json:"digest"`
}

func (info PublicRelease) MatchesVersion(tag string) bool {
	return ValidTag(tag) && info.Draft != nil && !*info.Draft && info.Published != nil && !info.Published.IsZero() && info.Tag == tag && info.Preview != nil && *info.Preview == (semver.Prerelease(tag) != "")
}

// Inventory decodes the reduced release schema used for host audits. IDs,
// times and the complete list are mandatory in this format, including assets
// the client does not download. The result remains public metadata only.
func Inventory(raw []byte, tag string) (PublicRelease, map[string]Asset, error) {
	var info PublicRelease
	if len(raw) > Limit || safejson.Decode(raw, &info) != nil || !info.MatchesVersion(tag) || info.ID < 1 || len(info.Assets) == 0 {
		return PublicRelease{}, nil, failure(InvalidSchema)
	}
	assets := map[string]Asset{}
	ids := map[int64]bool{}
	names := map[string]bool{}
	for _, a := range info.Assets {
		sha, ok := strings.CutPrefix(a.Digest, "sha256:")
		file := Asset{Name: a.Name, Size: a.Size, SHA256: sha}
		key := strings.ToLower(a.Name)
		if !ok || !file.Valid() || names[key] || a.State != "uploaded" || a.ID < 1 || ids[a.ID] || a.UpdatedAt.IsZero() {
			return PublicRelease{}, nil, failure(InvalidSchema)
		}
		assets[a.Name] = file
		ids[a.ID] = true
		names[key] = true
	}
	return info, assets, nil
}

func (info PublicRelease) Compare(r Release) Code {
	if !info.MatchesVersion(r.Version) {
		return InvalidSchema
	}
	for _, a := range r.Targets {
		found := false
		for _, remote := range info.Assets {
			if remote.Name != a.Name {
				continue
			}
			if found || remote.State != "uploaded" {
				return InvalidSchema
			}
			if remote.Size != a.Size {
				return SizeMismatch
			}
			if remote.Digest == "" {
				return ProofMissing
			}
			if remote.Digest != "sha256:"+a.SHA256 {
				return DigestMismatch
			}
			found = true
		}
		if !found {
			return ProofMissing
		}
	}
	return OK
}
