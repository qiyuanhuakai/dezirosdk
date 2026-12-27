package release

import (
	"context"
	"encoding/hex"
	"errors"
	"maps"
	"path/filepath"
	"slices"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
)

type NativeTarget struct {
	Platform       string            `json:"platform"`
	Compatible     []string          `json:"compatible,omitempty"`
	ManifestSHA256 string            `json:"manifestSHA256"`
	Entry          string            `json:"entry"`
	Helpers        []string          `json:"helpers,omitempty"`
	Asset          verify.Asset      `json:"asset"`
	Packages       map[string]string `json:"packages,omitempty"`
}
type NativeProduct struct {
	Policy   verify.NativePolicy `json:"policy"`
	Version  string              `json:"version"`
	Revision string              `json:"revision,omitempty"`
	Targets  []NativeTarget      `json:"targets"`
}
type NativeSet struct {
	Schema   int             `json:"schema"`
	Products []NativeProduct `json:"products"`
}
type NativeEvidence struct {
	ID             string             `json:"id"`
	Profile        string             `json:"profile"`
	Version        string             `json:"version"`
	Platform       string             `json:"platform"`
	ManifestDigest string             `json:"manifestSHA256"`
	Archive        *artifact.Evidence `json:"archive,omitempty"`
	Packages       []verify.Asset     `json:"packages,omitempty"`
}
type NativeReport struct {
	Schema      int              `json:"schema"`
	EngineBuild string           `json:"engineBuild"`
	Scope       string           `json:"scope"`
	Status      verify.Status    `json:"status"`
	Code        verify.Code      `json:"code"`
	Evidence    []NativeEvidence `json:"evidence"`
	Failed      string           `json:"failed,omitempty"`
	Routes      []NativeRoute    `json:"routes,omitempty"`
}

// These describe platform compatibility observed in this audit, never an
// installer authorization. Only inspected local binaries can produce a route.
type NativeRoute struct {
	ID        string   `json:"id"`
	Version   string   `json:"version"`
	Host      string   `json:"host"`
	Platforms []string `json:"platforms"`
}

func validCompatibility(t NativeTarget) bool {
	if t.Platform != "darwin-universal" {
		return len(t.Compatible) == 0
	}
	seen := map[string]bool{}
	for _, host := range t.Compatible {
		if host != "darwin-arm64" && host != "darwin-amd64" || seen[host] {
			return false
		}
		seen[host] = true
	}
	return true
}

func routes(product NativeProduct, inspected []NativeEvidence) []NativeRoute {
	byHost := map[string][]string{}
	for i, target := range product.Targets {
		if i >= len(inspected) || inspected[i].Archive == nil || inspected[i].Platform != target.Platform {
			continue
		}
		if target.Platform != "darwin-universal" {
			byHost[target.Platform] = append([]string{target.Platform}, byHost[target.Platform]...)
			continue
		}
		b := inspected[i].Archive.Binary
		if b.OS != "darwin" || !slices.Equal(b.Arch, []string{"amd64", "arm64"}) {
			continue
		}
		for _, host := range target.Compatible {
			byHost[host] = append(byHost[host], target.Platform)
		}
	}
	var result []NativeRoute
	for _, host := range slices.Sorted(maps.Keys(byHost)) {
		result = append(result, NativeRoute{ID: product.Policy.ID, Version: product.Version, Host: host, Platforms: byHost[host]})
	}
	return result
}

func NativeAudit(ctx context.Context, plan, artifacts string) (NativeReport, error) {
	result := NativeReport{Schema: 1, EngineBuild: verify.Build, Scope: "metadata_and_signatures", Status: verify.Deny, Code: verify.InvalidSchema}
	raw, err := fsx.Read(plan, verify.Limit)
	if err != nil {
		return result, err
	}
	var set NativeSet
	if safejson.Decode(raw, &set) != nil || (set.Schema != 1 && set.Schema != 2) || len(set.Products) == 0 {
		return result, errors.New("invalid native audit plan")
	}
	if artifacts != "" {
		result.Scope = "metadata_signatures_and_local_archives"
	}
	seen := map[string]bool{}
	var resolved []NativeRoute
	for _, p := range set.Products {
		revision, err := hex.DecodeString(p.Revision)
		key := p.Policy.ID + "/" + p.Version
		if seen[key] || p.Policy.Validate() != nil || !verify.ValidTag(p.Version) || len(p.Targets) == 0 ||
			(set.Schema == 2 || p.Revision != "") && (err != nil || len(revision) != 20) {
			return result, nil
		}
		seen[key] = true
		start := len(result.Evidence)
		for _, target := range p.Targets {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			id := p.Policy.ID + "/" + p.Version + "/" + target.Platform
			if seen[id] || !validCompatibility(target) || !verify.ValidTarget(target.Platform+"-mygo") && target.Platform != "darwin-universal" {
				return result, nil
			}
			seen[id] = true
			result.Failed = id
			root := filepath.Join(filepath.Dir(plan), p.Policy.ID)
			if set.Schema == 2 {
				root = filepath.Join(root, p.Version)
			}
			evidence, err := inspectNative(ctx, p, target, root, artifacts)
			if err != nil {
				result.Code = verify.CodeOf(err)
				if result.Code == verify.ConfigError || ctx.Err() != nil {
					return result, err
				}
				return result, nil
			}
			result.Evidence = append(result.Evidence, evidence)
		}
		if artifacts != "" {
			resolved = append(resolved, routes(p, result.Evidence[start:])...)
		}
	}
	result.Routes = resolved
	result.Failed = ""
	result.Status, result.Code = verify.Allow, verify.OK
	return result, nil
}
func inspectNative(ctx context.Context, p NativeProduct, t NativeTarget, root, artifacts string) (NativeEvidence, error) {
	e := NativeEvidence{ID: p.Policy.ID, Profile: p.Policy.Profile, Version: p.Version, Platform: t.Platform}
	raw, err := fsx.Read(filepath.Join(root, "update-"+t.Platform+".json"), verify.Limit)
	if err != nil {
		return e, err
	}
	e.ManifestDigest = verify.Digest(raw)
	if e.ManifestDigest != t.ManifestSHA256 {
		return e, verify.Failure{Code: verify.DigestMismatch}
	}
	m, err := p.Policy.MatchNativeArchive(raw, p.Version, t.Platform, t.Asset)
	if err != nil {
		return e, err
	}
	if len(m.LinuxPackages) != len(t.Packages) {
		return e, verify.Failure{Code: verify.ProofMissing}
	}
	for format, name := range t.Packages {
		if _, ok := m.LinuxPackages[format]; !ok || !verify.ValidFile(name) {
			return e, verify.Failure{Code: verify.TargetMismatch}
		}
	}
	if artifacts == "" {
		return e, nil
	}
	ev, err := artifact.InspectNative(ctx, filepath.Join(artifacts, t.Asset.Name), t.Platform, t.Entry, t.Helpers)
	if err != nil {
		return e, err
	}
	if ev.Asset != t.Asset {
		return e, verify.Failure{Code: verify.DigestMismatch}
	}
	if p.Revision != "" {
		for _, b := range append([]artifact.Binary{ev.Binary}, ev.Helpers...) {
			if b.Module != verify.ModulePrefix+p.Policy.ID || b.Program != b.Module || b.Version != p.Version || b.Revision != p.Revision {
				return e, verify.Failure{Code: verify.TargetMismatch}
			}
			if b.Modified == nil || *b.Modified {
				return e, verify.Failure{Code: verify.ProofMissing}
			}
		}
	}
	e.Archive = &ev
	for _, format := range slices.Sorted(maps.Keys(t.Packages)) {
		name := t.Packages[format]
		pkg := m.LinuxPackages[format]
		file, err := artifact.Measure(ctx, filepath.Join(artifacts, name))
		if err != nil {
			return e, err
		}
		if file.Size != pkg.Size || file.SHA256 != pkg.SHA256 {
			return e, verify.Failure{Code: verify.DigestMismatch}
		}
		e.Packages = append(e.Packages, file)
	}
	return e, nil
}
