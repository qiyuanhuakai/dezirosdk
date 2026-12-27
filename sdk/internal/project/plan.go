// Package project creates independent native starter projects from validated data.
package project

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/scaffold"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

const SDK = verify.ModulePrefix + "dezirosdk/sdk"

type Project struct {
	Schema           int      `json:"schema"`
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Module           string   `json:"module"`
	Repo             string   `json:"repo"`
	InstallID        string   `json:"installId"`
	Version          string   `json:"version"`
	Preset           string   `json:"preset"`
	Component        string   `json:"component"`
	Variant          string   `json:"variant"`
	Kind             string   `json:"kind"`
	Policy           string   `json:"policy"`
	TemplateVersion  string   `json:"templateVersion"`
	SDKVersion       string   `json:"sdkVersion,omitempty"`
	PublicKey        string   `json:"publicKey,omitempty"`
	UpdateProtocol   string   `json:"updateProtocol,omitempty"`
	TrustRoot        []byte   `json:"trustRoot,omitempty"`
	Capabilities     []string `json:"capabilities"`
	HostRequirements []string `json:"hostRequirements,omitempty"`
	Targets          []string `json:"targets"`
	Docs             string   `json:"docs"`
}

type Options struct {
	Owner                                                   string
	ID, Name, Dest, Kit, Preset, Key, SDKVersion, TrustRoot string
	With                                                    []string
}

type Plan struct {
	Project        Project `json:"project"`
	Destination    string  `json:"destination"`
	DependencyMode string  `json:"dependencyMode"`
	CI             string  `json:"ci"`
	Kit            string  `json:"-"`
	DryRun         bool    `json:"dryRun"`
}

var presets = map[string][]string{
	"minimal": nil, "desktop": nil,
	"resident":  {"single-instance", "tray", "background-scheduler"},
	"overlay":   {"window-position", "pass-through", "hotkeys"},
	"workbench": {"document-lifecycle", "multi-window", "recovery"},
	"hybrid":    {"ipc", "host-health", "host-shutdown"},
}

func Prepare(o Options) (Plan, error) {
	if !verify.ValidID(o.ID) || !verify.ValidName(o.Name) {
		return Plan{}, errors.New("invalid or reserved product ID or display name")
	}
	identity, err := scaffold.GitHub(o.Owner, o.ID)
	if err != nil {
		return Plan{}, errors.New("invalid GitHub owner")
	}
	if !identity.Deziro && (o.Key != "" || o.TrustRoot != "") {
		return Plan{}, errors.New("external projects cannot use the Deziro update service")
	}
	if o.Preset == "" {
		o.Preset = "desktop"
	}
	requirements, ok := presets[o.Preset]
	if !ok {
		return Plan{}, errors.New("unknown preset")
	}
	if o.Dest == "" {
		o.Dest = o.ID
	}
	dst, err := filepath.Abs(o.Dest)
	if err != nil {
		return Plan{}, err
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		return Plan{}, errors.New("destination must not exist")
	}
	if info, err := os.Stat(filepath.Dir(dst)); err != nil || !info.IsDir() {
		return Plan{}, errors.New("parent directory does not exist")
	}
	base := filepath.Base(dst)
	if !filepath.IsLocal(base) || strings.HasSuffix(base, ".") || strings.HasSuffix(base, " ") || strings.ContainsAny(base, "<>:\"|?*\x00") {
		return Plan{}, errors.New("invalid destination name")
	}
	kit, err := filepath.Abs(o.Kit)
	if err != nil {
		return Plan{}, err
	}
	if o.Key != "" {
		if _, err := verify.PublicKey(o.Key); err != nil {
			return Plan{}, errors.New("invalid public key")
		}
	}
	if o.SDKVersion != "" && !verify.ValidTag(o.SDKVersion) {
		return Plan{}, errors.New("expected exact SDK tag vX.Y.Z")
	}
	p := Project{Schema: 1, ID: o.ID, Name: o.Name, Repo: identity.Repo, Module: identity.Module, InstallID: identity.InstallID, Version: "0.1.0",
		Preset: o.Preset, Component: "app", Variant: "native", Kind: "portable", TemplateVersion: verify.Build, PublicKey: o.Key,
		Capabilities: []string{"window"}, HostRequirements: slices.Clone(requirements), Docs: "https://github.com/" + identity.Repo + "#readme"}
	for _, sys := range []string{"windows", "linux", "darwin"} {
		for _, arch := range []string{"amd64", "arm64"} {
			p.Targets = append(p.Targets, sys+"-"+arch+"-"+p.Kind)
		}
	}
	if !ValidPortableTargets(p) {
		return Plan{}, errors.New("this product does not use generic portable apps. For DezirClip, use dz clip to check the MyGo channel")
	}
	mode, ci := "none", "enabled"
	if o.Preset == "minimal" {
		if o.Key != "" || o.SDKVersion != "" || o.TrustRoot != "" {
			return Plan{}, errors.New("minimal does not include the update SDK")
		}
		p.Policy = "disabled"
	} else {
		p.Capabilities = append(p.Capabilities, "settings")
		p.Policy = "disabled"
		if identity.Deziro {
			p.Capabilities = append(p.Capabilities, "updates")
			p.Policy = "portable-v1"
			p.UpdateProtocol = "v1"
		}
		p.Capabilities = append(p.Capabilities, "about")
		if o.TrustRoot != "" {
			if o.Key == "" {
				return Plan{}, errors.New("v2 requires --public-key as well as --trust-root")
			}
			raw, err := fsx.Read(o.TrustRoot, 128<<10)
			if err != nil || trust.ValidateAnchor(raw) != nil {
				return Plan{}, errors.New("invalid initial trust root")
			}
			p.TrustRoot = raw
			p.UpdateProtocol = "v2"
		}
		mode, p.SDKVersion = "module", o.SDKVersion
		if o.SDKVersion == "" {
			mode, p.SDKVersion, ci = "workspace", "v"+verify.Build, "pending-sdk-module"
		}
	}
	for _, extra := range o.With {
		switch extra {
		case "cli":
			if slices.Contains(p.Capabilities, extra) {
				return Plan{}, errors.New("duplicate capability")
			}
			p.Capabilities = append(p.Capabilities, extra)
		case "resident", "hybrid":
			if o.Preset == "minimal" || slices.Contains(p.HostRequirements, presets[extra][0]) {
				return Plan{}, errors.New("conflicting preset")
			}
			p.HostRequirements = append(p.HostRequirements, presets[extra]...)
		default:
			return Plan{}, errors.New("unsupported capability")
		}
	}
	for _, feature := range []string{"resident", "overlay", "workbench", "hybrid"} {
		if slices.Contains(p.HostRequirements, presets[feature][0]) {
			p.Capabilities = append(p.Capabilities, feature)
		}
	}
	return Plan{Project: p, Destination: dst, DependencyMode: mode, CI: ci, Kit: kit}, nil
}

// Local projects share the target syntax, never the Deziro repository
// identity or authorization policy.
func ValidPortableTargets(p Project) bool {
	if p.Repo == verify.Owner+p.ID {
		matrix := verify.Policy{ID: p.ID, Repo: p.Repo, Profile: "portable-v1", Targets: p.Targets}
		return matrix.ValidateMatrix() == nil
	}
	seen := map[string]bool{}
	for _, target := range p.Targets {
		if seen[target] || !verify.ValidTarget(target) || !strings.HasSuffix(target, "-portable") {
			return false
		}
		seen[target] = true
	}
	return len(seen) > 0
}
