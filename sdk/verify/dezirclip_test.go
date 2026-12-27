package verify_test

import (
	"crypto/ed25519"
	"encoding/json"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestClipSignedCatalog(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, target, name string
		legacy, hybrid        v.Code
	}{
		{"v0.3.3", "windows-amd64-setup", "DezirClip_0.3.3_x64-setup.exe", v.OK, v.TargetMismatch},
		{"v0.3.3", "windows-amd64-setup", "DezirClip-v0.3.3-windows-x64-MyGo-setup.exe", v.OK, v.OK},
		{"v0.4.0", "windows-amd64-setup", "DezirClip_0.4.0_x64-setup.exe", v.TargetMismatch, v.TargetMismatch},
		{"v0.4.0", "windows-amd64-setup", "DezirClip-MyGo-fake.exe", v.TargetMismatch, v.TargetMismatch},
		{"v0.4.0", "windows-amd64-setup", "DezirClip-v0.4.0-windows-x64-MyGo-setup.exe", v.OK, v.OK},
		{"v0.4.0", "windows-amd64-portable", "dzc-0.4.0-windows-x86_64.zip", v.OK, v.TargetMismatch},
		{"v0.4.0-beta.1", "linux-arm64-appimage", "DezirClip_0.4.0-beta.1_aarch64.AppImage", v.TargetMismatch, v.TargetMismatch},
	} {
		r := v.Release{Schema: 1, ID: "dezirclip", Version: tc.version, Expires: time.Now().UTC().Add(time.Hour), Targets: map[string]v.Asset{tc.target: {Name: tc.name, Size: 10, SHA256: v.Digest([]byte("test"))}}}
		if _, err := v.Sign(r, priv); v.CodeOf(err) != tc.legacy {
			t.Fatal(tc, err)
		}
		payload, _ := json.Marshal(r)
		raw, _ := json.Marshal(v.Catalog{{Payload: payload, Signature: ed25519.Sign(priv, payload)}})
		p := v.V1(r.ID, pub)
		for _, profile := range []string{"", "hybrid-v1", "portable-v1"} {
			p.Profile = profile
			want := tc.legacy
			if profile == "hybrid-v1" {
				want = tc.hybrid
			} else if profile == "portable-v1" {
				want = v.TargetMismatch
			}
			d, err := (v.Engine{}).Evaluate(t.Context(), v.Request{Policy: p, Catalog: raw, Action: v.Inspect, Now: time.Now()})
			if err != nil || d.Code != want {
				t.Fatal(tc, d, err)
			}
		}
	}
}
