// Package packaging builds local, unsigned portable archives from a generated
// project's checked descriptor. Candidate mode requires a clean tagged module.
package packaging

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/project"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/scaffold"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
	"golang.org/x/mod/modfile"
)

type Options struct {
	Project, Out, Profile string
	Targets               []string
	DryRun                bool
}

type Package struct {
	Target string `json:"target"`
	Name   string `json:"name"`
	Entry  string `json:"entry"`
}

type Report struct {
	Schema          int                 `json:"schema"`
	Engine          string              `json:"engineBuild"`
	Scope           string              `json:"scope"`
	DryRun          bool                `json:"dryRun"`
	ID              string              `json:"id"`
	Version         string              `json:"version"`
	Program         string              `json:"program"`
	ConfigDigest    string              `json:"projectSHA256"`
	ModuleDigest    string              `json:"goModSHA256"`
	Profile         string              `json:"profile"`
	Targets         []Package           `json:"targets"`
	Omitted         []string            `json:"omittedTargets,omitempty"`
	Revision        string              `json:"revision,omitempty"`
	Go              string              `json:"go,omitempty"`
	Archives        []artifact.Evidence `json:"archives,omitempty"`
	Matrix          bool                `json:"auditMatrix"`
	ProductionReady bool                `json:"productionReady"`
}

var invalid = errors.New("invalid portable project configuration")

func validateProject(p project.Project, mod *modfile.File) error {
	ident, err := scaffold.Read(p.ID, p.Repo, p.Module, p.InstallID)
	if err != nil || p.Schema != 1 || !v.ValidName(p.Name) ||
		!v.ValidVersion(p.Version) || strings.HasPrefix(p.Version, "v") || p.Component != "app" ||
		p.Variant != "native" || p.Kind != "portable" || !v.ValidVersion(p.TemplateVersion) ||
		len(p.Targets) == 0 || mod == nil || mod.Module == nil || mod.Module.Mod.Path != p.Module {
		return invalid
	}
	if !project.ValidPortableTargets(p) {
		return invalid
	}
	sdk := ""
	for _, dep := range mod.Require {
		if dep.Mod.Path == project.SDK {
			sdk = dep.Mod.Version
		}
	}
	switch p.Preset {
	case "minimal":
		if p.Policy != "disabled" || p.SDKVersion != "" || p.PublicKey != "" || len(p.TrustRoot) > 0 || p.UpdateProtocol != "" || sdk != "" {
			return invalid
		}
	case "desktop", "resident", "overlay", "workbench", "hybrid":
		if !v.ValidTag(p.SDKVersion) || sdk != p.SDKVersion {
			return invalid
		}
		if !ident.Deziro {
			if p.Policy != "disabled" || p.PublicKey != "" || p.UpdateProtocol != "" || p.TrustRoot != nil || slices.Contains(p.Capabilities, "updates") {
				return invalid
			}
			return nil
		}
		if p.Policy != "portable-v1" {
			return invalid
		}
		if p.PublicKey != "" {
			if _, err := v.PublicKey(p.PublicKey); err != nil {
				return invalid
			}
		}
		switch p.UpdateProtocol {
		case "v1":
			if len(p.TrustRoot) != 0 {
				return invalid
			}
		case "v2":
			if p.PublicKey == "" || trust.ValidateAnchor(p.TrustRoot) != nil {
				return invalid
			}
		default:
			return invalid
		}
	default:
		return invalid
	}
	return nil
}

func plan(o Options) (Report, error) {
	r := Report{Schema: 1, Engine: v.Build, Scope: "local_unsigned_portable", DryRun: o.DryRun, Profile: o.Profile}
	if r.Profile == "" {
		r.Profile = "dev"
	}
	if r.Profile != "dev" && r.Profile != "candidate" || o.Project == "" || !o.DryRun && o.Out == "" {
		return r, errors.New("supply a project, a fresh output directory and profile dev or candidate")
	}
	raw, err := fsx.Read(filepath.Join(o.Project, "deziro.project.json"), v.Limit)
	if err != nil {
		return r, err
	}
	goMod, err := fsx.Read(filepath.Join(o.Project, "go.mod"), v.Limit)
	if err != nil {
		return r, err
	}
	m, err := modfile.Parse("go.mod", goMod, nil)
	if err != nil {
		return r, invalid
	}
	var p project.Project
	if safejson.Decode(raw, &p) != nil || validateProject(p, m) != nil {
		return r, invalid
	}
	if r.Profile == "candidate" && len(m.Replace) > 0 {
		return r, errors.New("candidate build requires versioned modules without replace directives")
	}
	r.ID, r.Version, r.Program = p.ID, v.Version(p.Version), p.Module
	r.ConfigDigest, r.ModuleDigest = v.Digest(raw), v.Digest(goMod)
	include := map[string]bool{}
	for _, t := range o.Targets {
		if include[t] || !slices.Contains(p.Targets, t) {
			return r, errors.New("unknown or repeated project target")
		}
		include[t] = true
	}
	for _, t := range p.Targets {
		if len(include) > 0 && !include[t] {
			r.Omitted = append(r.Omitted, t)
			continue
		}
		parts := strings.Split(t, "-")
		entry, ext := p.ID, ".zip"
		switch parts[0] {
		case "windows":
			entry += ".exe"
		case "linux":
			ext = ".tar.gz"
		}
		name := p.ID + "_" + p.Version + "_" + parts[0] + "_" + parts[1] + ext
		if !v.ValidFile(entry) || !v.ValidFile(name) {
			return r, invalid
		}
		r.Targets = append(r.Targets, Package{Target: t, Name: name, Entry: entry})
	}
	return r, nil
}
