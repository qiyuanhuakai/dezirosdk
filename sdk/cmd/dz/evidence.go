package main

import (
	"encoding/json"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/release"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/clip"
)

// All diagnostics use the same reference shape as a publish decision. These
// describe individual observations, including partial work on failure. Never
// turn saved JSON back into a live evidence.Session.
func references(value any) ([]v.EvidenceRef, bool) {
	refs := []v.EvidenceRef{}
	add := func(kind, source, id, version, target, entry, revision string, a v.Asset) {
		if !v.ValidDigest(a.SHA256) || id == "" {
			return
		}
		refs = append(refs, v.EvidenceRef{Kind: kind, ID: id, Version: version, Target: target, Entry: entry, Revision: revision, Name: a.Name, SHA256: a.SHA256, Size: a.Size, Source: source})
	}
	host := func(r release.HostReport) {
		for _, e := range r.Evidence {
			revision, entry := "", ""
			if e.Binary != nil {
				revision, entry = e.Binary.Revision, e.Binary.Entry
			}
			add(evidence.Host, r.Scope, e.ID, e.Version, e.Target.Target, entry, revision, e.Asset)
		}
	}
	switch r := value.(type) {
	case release.AuditResult:
		for _, e := range r.Assets {
			add(evidence.Artifact, r.Scope, r.ID, r.Version, e.Target, e.Binary.Entry, e.Binary.Revision, e.Asset)
		}
	case rehearsal.Report:
		add(evidence.Snapshot, r.Scope, r.ID, "", "", "", "", v.Asset{SHA256: r.Revision})
	case release.NativeReport:
		for _, e := range r.Evidence {
			add(evidence.Native, r.Scope, e.ID, e.Version, e.Platform, "", "", v.Asset{SHA256: e.ManifestDigest})
			if a := e.Archive; a != nil {
				add(evidence.Artifact, r.Scope, e.ID, e.Version, e.Platform, a.Binary.Entry, a.Binary.Revision, a.Asset)
			}
			for _, a := range e.Packages {
				add(evidence.Artifact, r.Scope, e.ID, e.Version, e.Platform, "", "", a)
			}
		}
	case release.HostReport:
		host(r)
	case release.BridgeReport:
		host(r.HostReport)
		add(evidence.Bridge, r.Scope, "dezirclip", r.Tag, "", "", r.Revision, v.Asset{SHA256: r.ReleaseDigest})
	case release.CutoverReport:
		host(r.HostReport)
		add(evidence.Bridge, r.Scope, "dezirclip", r.Tag, "", "", "", v.Asset{SHA256: r.ReleaseDigest})
		for _, a := range r.Prepared {
			add(evidence.Bridge, r.Scope, "dezirclip", r.Tag, "", "", "", a)
		}
	case release.CaptureReport:
		add(evidence.Public, r.Scope, "dezirclip", r.Tag, "", "", "", v.Asset{SHA256: r.ReleaseDigest})
	case clip.DownloadReport:
		if r.Verified != nil {
			add(evidence.Artifact, r.Scope, "dezirclip", r.Tag, r.Target, "", "", *r.Verified)
		}
	case clip.Report:
		add(evidence.Bridge, r.Scope, "dezirclip", r.Tag, "", "", "", v.Asset{SHA256: r.ReleaseDigest})
		for _, e := range r.Entries {
			if e.Verified != nil {
				add(evidence.Artifact, r.Scope, "dezirclip", r.Tag, e.Target, "", "", *e.Verified)
			}
		}
	default:
		return nil, false
	}
	return refs, true
}
func marshalReport(value any) ([]byte, error) {
	refs, ok := references(value)
	if !ok {
		return json.MarshalIndent(value, "", "  ")
	}
	b, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(b, &fields); err != nil {
		return nil, err
	}
	if fields["evidenceRefs"], err = json.Marshal(refs); err != nil {
		return nil, err
	}
	return json.MarshalIndent(fields, "", "  ")
}
