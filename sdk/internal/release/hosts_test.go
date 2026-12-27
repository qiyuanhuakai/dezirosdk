package release

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const hostDir = "../../testdata/hosts"

func TestHostScope(t *testing.T) {
	file := filepath.Join(hostDir, "set.json")
	report, err := HostAudit(t.Context(), file, "")
	if err != nil || len(report.Evidence) != 25 || report.Signed+report.Files+report.ChannelEntries+report.Archived != 0 || report.Status != v.Allow {
		t.Fatal(report.Status, report.Code, err)
	}
	for _, e := range report.Evidence {
		if e.Verification != "metadata_only" || e.Binary != nil || e.Channel != "" {
			t.Fatal("metadata overstated")
		}
	}
	report, err = HostAudit(t.Context(), file, t.TempDir())
	if err != nil || report.Status != v.Pending || report.Code != v.ProofMissing {
		t.Fatal(report.Status, report.Code, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := HostAudit(ctx, file, ""); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestHostPolicyCannotDropProof(t *testing.T) {
	var plan HostPlan
	raw, err := os.ReadFile(filepath.Join(hostDir, "set.json"))
	if err != nil || json.Unmarshal(raw, &plan) != nil {
		t.Fatal("plan", err)
	}
	p := plan.Products[1]
	base := filepath.Join(hostDir, p.ID, p.Tag)
	assets, err := p.metadata(base)
	if err != nil || p.matrix(assets) != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*HostProduct){
		func(p *HostProduct) { p.Targets = p.Targets[1:] },
		func(p *HostProduct) { p.Targets[0].Proof = "github" },
		func(p *HostProduct) { p.Targets[0].Variant = "mygo" },
		func(p *HostProduct) { p.Targets[1].Name = p.Targets[0].Name },
		func(p *HostProduct) { p.Targets[0].Target = "windows-arm64-setup" },
		func(p *HostProduct) { p.Targets[0].Component = "cli" },
		func(p *HostProduct) { p.Targets[0].Name = "../other" },
	} {
		other := p
		other.Targets = slices.Clone(p.Targets)
		edit(&other)
		if other.matrix(assets) == nil {
			t.Fatal("unsafe host variant accepted")
		}
	}
	for _, edit := range []func(*HostProduct){
		func(p *HostProduct) { p.Revision = strings.Repeat("a", 40) },
		func(p *HostProduct) { p.Snapshot = strings.Repeat("0", 64) },
		func(p *HostProduct) { p.Channel = nil },
		func(p *HostProduct) { p.PublicKey = "invalid" },
	} {
		other := p
		edit(&other)
		if _, err := other.metadata(base); err == nil {
			t.Fatal("identity change")
		}
	}
	raw, err = os.ReadFile(filepath.Join(base, "github.json"))
	var public v.PublicRelease
	if err != nil || json.Unmarshal(raw, &public) != nil {
		t.Fatal("metadata", err)
	}
	public.Assets[0].ID++
	b, err := os.ReadFile(filepath.Join(base, "dezirclip-candidate.json"))
	if err != nil {
		t.Fatal(err)
	}
	if p.checkCandidate(b, public) == nil {
		t.Fatal("accepted replacement asset ID")
	}
}
func TestHostChannelBinding(t *testing.T) {
	const platform = "windows-x86_64"
	p := HostProduct{Repo: "qiyuanhuakai/dezirclip", Tag: "v0.3.0"}
	target := HostTarget{Variant: "mygo", Target: "windows-amd64-setup", Name: "native.exe"}
	c := historicalChannel{MyGo: map[string]channelFile{platform: {"https://github.com/qiyuanhuakai/dezirclip/releases/download/v0.3.0/native.exe", "signature"}}}
	if _, err := c.consume(p, target, "bad"); err == nil {
		t.Fatal("substituted signature")
	}
	other := target
	other.Variant = "tauri"
	if _, err := c.consume(p, other, "signature"); err == nil {
		t.Fatal("cross-variant fallback")
	}
	if name, err := c.consume(p, target, "signature"); err != nil || name != platform {
		t.Fatal(name, err)
	}
	if _, err := c.consume(p, target, "signature"); err == nil {
		t.Fatal("duplicate platform admitted")
	}
}
