package clip

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestDesktopChannelReadLimit(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/clip-v0.3.3/stable.json")
	if err != nil {
		t.Fatal(err)
	}
	native, err := os.ReadFile("../../testdata/clip-v0.3.3/native-stable.json")
	if err != nil {
		t.Fatal(err)
	}
	pad := func(b []byte) []byte { return append(b, strings.Repeat(" ", 256*1024-len(b))...) }
	q := Request{Tag: FinalTauri, Channel: pad(raw), NativeChannel: pad(native)}
	if r, err := Check(t.Context(), q); err != nil || !r.ChannelValidated || r.Code != v.ProofMissing {
		t.Fatal(r, err)
	}
	for _, oversize := range []Request{{Tag: FinalTauri, Channel: append(q.Channel, ' ')}, {Tag: FinalTauri, Channel: raw, NativeChannel: append(q.NativeChannel, ' ')}} {
		if r, err := Check(t.Context(), oversize); err != nil || r.Code != v.InvalidSchema || r.ChannelValidated {
			t.Fatal(r, err)
		}
	}
}

func TestReleaseInventory(t *testing.T) {
	q, c := signedChannel(t, "v0.4.0")
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	no := false
	info := v.PublicRelease{ID: 100, Tag: q.Tag, Draft: &no, Published: &when, Preview: &no}
	add := func(name, body string) {
		info.Assets = append(info.Assets, v.PublicAsset{ID: int64(len(info.Assets) + 1), UpdatedAt: when, Name: name, State: "uploaded", Size: int64(len(body)), Digest: "sha256:" + v.Digest([]byte(body))})
	}
	for _, e := range matrix(q.Tag) {
		add(e.Name, "test fixture "+e.Name)
		add(e.Name+".sig", c.Native[e.Platform].Signature)
		if strings.HasSuffix(e.Name, ".AppImage") {
			add(e.Name+".zsync", "control")
		}
	}
	add("dzc-0.4.0-windows-x86_64.zip", "cli")
	add("dzc-0.4.0-windows-x86_64.zip.sha256", "sum")
	add("dezirclip-mygo-bin-0.4.0-1-x86_64.pkg.tar.zst", "arch")
	add("dezirclip-mygo-bin-0.4.0-1.src.tar.gz", "arch source")
	add("DezirClip-MyGo_0.4.0_arm64.deb", "deb")
	add("DezirClip-MyGo_0.4.0_arm64.deb.sig", "sig")
	check := func(code v.Code) {
		t.Helper()
		raw, err := json.Marshal(info)
		if err != nil {
			t.Fatal(err)
		}
		q.GitHubSnapshot = raw
		r, err := Check(t.Context(), q)
		if err != nil || r.Code != code || r.ProductionReady || (r.Status == v.Allow) != (code == v.OK) {
			t.Fatal(code, r, err)
		}
		if code == v.OK && (r.ReleaseID != info.ID || r.ReleaseFiles != len(info.Assets) || r.ReleaseDigest != v.Digest(raw) || r.Checked != 6) {
			t.Fatal(r)
		}
	}
	check(v.OK)
	assets := append([]v.PublicAsset(nil), info.Assets...)
	restore := func() { info.Assets = append([]v.PublicAsset(nil), assets...) }
	for i, a := range assets {
		if strings.HasSuffix(a.Name, ".AppImage.zsync") {
			info.Assets = append(info.Assets[:i], info.Assets[i+1:]...)
			check(v.ProofMissing)
			restore()
		}
	}
	for _, legacy := range []string{"DezirClip_0.4.0_x64-setup.exe", "DezirClip_0.4.0_arm64.deb", "DezirClip_0.4.0_amd64.AppImage.sig", "dezirclip-bin-0.4.0-1.src.tar.gz", "new.exe"} {
		add(legacy, "unlisted")
		check(v.TargetMismatch)
		restore()
	}
	info.Assets[0].Digest = "sha256:" + strings.Repeat("1", 64)
	check(v.DigestMismatch)
	restore()
	info.Assets[0].Size++
	check(v.SizeMismatch)
	restore()
	info.Assets[1].Digest = "sha256:" + strings.Repeat("2", 64)
	check(v.DigestMismatch)
	restore()
	info.Assets[0].ID = info.Assets[1].ID
	check(v.InvalidSchema)
	restore()
	info.Assets[0].Name = strings.ToUpper(info.Assets[1].Name)
	check(v.InvalidSchema)
	restore()
	info.Assets = info.Assets[1:]
	check(v.ProofMissing)
	restore()
	info.Assets = info.Assets[:len(assets)-1]
	check(v.ProofMissing)
	restore()
	q.Channel = nil
	q.PublicKey, q.Artifacts = "", ""
	check(v.ProofMissing)
}

func TestFrozenInventory(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/clip-v0.3.2-github.json")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := os.ReadFile("../../testdata/clip-v0.3.2.json")
	var pin struct {
		Snapshot string `json:"snapshotSHA256"`
		Release  int64  `json:"releaseID"`
	}
	if err != nil || json.Unmarshal(plan, &pin) != nil || v.Digest(raw) != pin.Snapshot {
		t.Fatal("snapshot drift", err)
	}
	r, err := Check(t.Context(), Request{Tag: "v0.3.2", GitHubSnapshot: raw})
	if err != nil || r.Status != v.Pending || r.Code != v.ProofMissing || r.ReleaseID != pin.Release || r.ReleaseFiles != 49 || r.Checked != 0 || r.ProductionReady {
		t.Fatal(r, err)
	}
}
