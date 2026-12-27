// Package clipplan pins the published DezirClip transition, independently of
// the path used to supply its metadata. These pins only apply to v0.3.3.
package clipplan

import (
	"encoding/hex"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipprofile"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

const SHA256 = "6bf1d12d9e9e2c2e67c8fc699416f714617b92153d36245ee3f20b0b91d7cdb4"

// LegacyPreview was still active alongside v0.3.3 on 2026-12-26. It points
// to v0.3.0-rc.4. This pin only covers its bytes, not the old installers.
func LegacyPreview() v.Asset {
	return v.Asset{Name: "preview.json", Size: 8331, SHA256: "c88204701cdb8ed6a58511498e8ffaa6623e289a74b862697225bb357a36de2a"}
}

type plan struct {
	Schema         int             `json:"schema"`
	ID             string          `json:"id"`
	Tag            string          `json:"tag"`
	ReleaseID      int64           `json:"releaseID"`
	Published      time.Time       `json:"publishedAt"`
	Revision       string          `json:"revision"`
	Snapshot       string          `json:"snapshotSHA256"`
	ChannelRelease int64           `json:"channelReleaseID"`
	Channels       []v.PublicAsset `json:"channels"`
	PublicKey      string          `json:"publicKey"`
}

type Metadata struct {
	plan
	PlanDigest string
	Inventory  []byte
	Release    v.PublicRelease
	Files      map[string]v.Asset
	Index      [2]v.Asset
	Channel    [2][]byte
}

// Load verifies the frozen metadata before trusting a URL, digest or public
// key. An external reader must reject non-regular and oversized inputs.
func Load(read func(name string) ([]byte, error)) (m Metadata, err error) {
	invalid := v.Failure{Code: v.InvalidSchema}
	mismatch := v.Failure{Code: v.TargetMismatch}
	digest := v.Failure{Code: v.DigestMismatch}
	b, err := read("plan.json")
	if err != nil {
		return m, err
	}
	m.PlanDigest = v.Digest(b)
	if m.PlanDigest != SHA256 {
		return m, digest
	}
	if safejson.Decode(b, &m.plan) != nil || m.Schema != 1 || m.ID != clipprofile.ID || m.Tag != clipprofile.FinalTauri || len(m.Channels) != 2 || !artifact.ValidTauriKey(m.PublicKey) {
		return m, invalid
	}
	rev, err := hex.DecodeString(m.Revision)
	if err != nil || len(rev) != 20 || hex.EncodeToString(rev) != m.Revision || m.ChannelRelease <= 0 || m.ReleaseID == m.ChannelRelease || m.Channels[0].ID == m.Channels[1].ID {
		return m, invalid
	}
	m.Inventory, err = read("github.json")
	if err != nil {
		return m, err
	}
	if v.Digest(m.Inventory) != m.Snapshot {
		return m, digest
	}
	m.Release, m.Files, err = v.Inventory(m.Inventory, m.Tag)
	if err != nil {
		return m, err
	}
	if m.Release.ID != m.ReleaseID || !m.Published.Equal(*m.Release.Published) {
		return m, mismatch
	}
	if len(m.Files) != 53 {
		return m, v.Failure{Code: v.ProofMissing}
	}
	for i, name := range []string{"stable.json", "native-stable.json"} {
		a := m.Channels[i]
		if a.ID <= 0 || a.Name != name || a.State != "uploaded" || a.UpdatedAt.IsZero() || !strings.HasPrefix(a.Digest, "sha256:") {
			return m, mismatch
		}
		expected := v.Asset{Name: name, Size: a.Size, SHA256: strings.TrimPrefix(a.Digest, "sha256:")}
		if !expected.Valid() || expected.Size > v.Limit {
			return m, invalid
		}
		b, err = read(name)
		if err != nil {
			return m, err
		}
		if int64(len(b)) != expected.Size {
			return m, v.Failure{Code: v.SizeMismatch}
		}
		if v.Digest(b) != expected.SHA256 {
			return m, digest
		}
		m.Index[i], m.Channel[i] = expected, b
	}
	return m, nil
}
