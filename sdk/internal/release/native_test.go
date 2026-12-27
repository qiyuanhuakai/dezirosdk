package release

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

const nativeDir = "../../testdata/native"

func TestR09ExplicitRoutes(t *testing.T) {
	fat, thin := "darwin-universal", "darwin-arm64"
	b := artifact.Binary{OS: "darwin", Arch: []string{"amd64", "arm64"}}
	plan := NativeProduct{Policy: v.NativePolicy{ID: "dezirotransito"}, Version: "v0.4.10", Targets: []NativeTarget{
		{Platform: fat, Compatible: []string{"darwin-arm64", "darwin-amd64"}}, {Platform: thin},
	}}
	evidence := []NativeEvidence{{Platform: fat, Archive: &artifact.Evidence{Binary: b}}, {Platform: thin, Archive: &artifact.Evidence{}}}
	r := routes(plan, evidence)
	if len(r) != 2 || r[0].Host != "darwin-amd64" || !slices.Equal(r[0].Platforms, []string{fat}) ||
		r[1].Host != thin || !slices.Equal(r[1].Platforms, []string{thin, fat}) {
		t.Fatal(r)
	}
	if r := routes(plan, nil); len(r) != 0 {
		t.Fatal("no archive", r)
	}
	evidence[0].Archive.Binary.Arch = []string{"amd64"}
	if r := routes(plan, evidence); len(r) != 1 || len(r[0].Platforms) != 1 {
		t.Fatal("thin fallback", r)
	}
	evidence[0].Archive.Binary = b
	plan.Targets[0].Compatible = nil
	if r := routes(plan, evidence); len(r) != 1 {
		t.Fatal("implicit fallback", r)
	}
	for _, bad := range []NativeTarget{
		{Platform: fat, Compatible: []string{"linux-arm64"}},
		{Platform: thin, Compatible: []string{"darwin-amd64"}},
		{Platform: fat, Compatible: []string{thin, thin}},
	} {
		if validCompatibility(bad) {
			t.Fatal("unsafe route", bad)
		}
	}
}

func TestS01RealManifests(t *testing.T) {
	path := filepath.Join(nativeDir, "set.json")
	result, err := NativeAudit(context.Background(), path, "")
	if err != nil || result.Status != v.Allow || len(result.Evidence) != 15 {
		t.Fatal(result, err)
	}
	b, err := os.ReadFile(path)
	var set NativeSet
	if err != nil || json.Unmarshal(b, &set) != nil {
		t.Fatal(err)
	}
	for _, p := range set.Products {
		for _, target := range p.Targets {
			data, err := os.ReadFile(filepath.Join(nativeDir, p.Policy.ID, p.Version, "update-"+target.Platform+".json"))
			if err != nil {
				t.Fatal(err)
			}
			m, err := p.Policy.ParseManifest(data, p.Version, target.Platform)
			if err != nil {
				t.Fatal(err)
			}
			a := target.Asset
			a.SHA256 = strings.Repeat("0", 64)
			if err := p.Policy.CheckNativeArchive(data, p.Version, target.Platform, a); err == nil {
				t.Fatal("substituted archive")
			}
			bad := p.Policy
			bad.ArchiveKey = make([]byte, 32)
			if err := bad.CheckNativeArchive(data, p.Version, target.Platform, target.Asset); v.CodeOf(err) != v.BadSignature {
				t.Fatal(err)
			}
			if p.Policy.Profile == "manifest-proof-v1" {
				if _, err := p.Policy.ParseManifest(data, p.Version, "darwin-arm64"); v.CodeOf(err) != v.TargetMismatch {
					t.Fatal(err)
				}
				m.Notes += "!"
				altered, _ := json.Marshal(m)
				if _, err := p.Policy.ParseManifest(altered, p.Version, target.Platform); v.CodeOf(err) != v.BadSignature {
					t.Fatal(err)
				}
				m.Proof = ""
				altered, _ = json.Marshal(m)
				if _, err := p.Policy.ParseManifest(altered, p.Version, target.Platform); v.CodeOf(err) != v.ProofMissing {
					t.Fatal(err)
				}
				downgraded := p.Policy
				downgraded.Profile = "mygo-v1"
				downgraded.ProofKey = nil
				if _, err := downgraded.ParseManifest(data, p.Version, target.Platform); v.CodeOf(err) != v.ProofMissing {
					t.Fatal(err)
				}
			}
			if len(m.LinuxPackages) > 0 {
				pkg := m.LinuxPackages["rpm"]
				pkg.Size++
				m.LinuxPackages["rpm"] = pkg
				altered, _ := json.Marshal(m)
				if _, err := p.Policy.ParseManifest(altered, p.Version, target.Platform); v.CodeOf(err) != v.BadSignature {
					t.Fatal(err)
				}
			}
		}
	}
}
