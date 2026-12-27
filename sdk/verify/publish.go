package verify

import (
	"maps"
	"slices"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
)

// EvidenceRef records which data the core consumed, never a publish permit.
type EvidenceRef = evidence.Reference

// publish checks global coverage, then consumes every per-target observation.
// The signed target, clean executable, GitHub object and verified builder must
// agree on the exact same product, tag, target, bytes, revision and entry point.
func publish(q Request, d Decision, records []Release) Decision {
	d.FailedCheck = "publication_evidence"
	pending := func(missing ...string) Decision {
		d.Status, d.Code, d.Missing = Pending, ProofMissing, missing
		if len(missing) == 1 {
			d.FailedCheck = missing[0]
		}
		return d
	}
	reject := func(code Code) Decision { d.Status, d.Code = Deny, code; return d }
	if q.Publication == nil {
		return pending(evidence.Snapshot, evidence.Ledger, evidence.Artifact, evidence.Public, evidence.Provenance)
	}
	if q.Policy.Profile != "portable-v1" || len(q.Policy.Targets) == 0 || q.Policy.ID == "deziro-offline-demo" {
		return pending("production_provider")
	}
	scope, refs := q.Publication.Read()
	if scope.Product != q.Policy.ID || scope.Repo != q.Policy.Repo || scope.Catalog != d.CatalogDigest {
		return reject(TargetMismatch)
	}
	if scope.Policy != d.PolicyDigest {
		return reject(PolicyChanged)
	}
	if scope.Observed.IsZero() || q.Now.Before(scope.Observed) {
		return reject(ClockUncertain)
	}
	if !q.Now.Before(scope.Until) {
		return reject(Expired)
	}
	if scope.Until.Before(*d.ValidUntil) {
		end := scope.Until.UTC()
		d.ValidUntil = &end
	}
	type key struct{ kind, tag, target string }
	observed := map[key]EvidenceRef{}
	for _, ref := range refs {
		k := key{ref.Kind, ref.Version, ref.Target}
		if _, dup := observed[k]; dup || !ValidDigest(ref.SHA256) || ref.ID != scope.Product || ref.Source == "" {
			return reject(InvalidSchema)
		}
		observed[k] = ref
	}
	consume := func(k key) (EvidenceRef, bool) {
		ref, ok := observed[k]
		if ok {
			delete(observed, k)
			d.Evidence = append(d.Evidence, ref)
		}
		return ref, ok
	}
	for _, kind := range []string{evidence.Snapshot, evidence.Ledger} {
		d.FailedCheck = kind
		ref, ok := consume(key{kind, "", ""})
		if !ok {
			return pending(kind)
		}
		if ref.Size != 0 || ref.Name != "" || ref.Entry != "" || kind == evidence.Ledger && !evidence.Revision(ref.Revision) {
			return reject(InvalidSchema)
		}
	}
	for _, r := range records {
		d.FailedCheck = "catalog"
		if len(r.Targets) != len(q.Policy.Targets) {
			return pending("complete_target_matrix")
		}
		if !q.Now.Before(r.Expires) {
			return reject(Expired)
		}
		if r.Expires.Before(*d.ValidUntil) {
			end := r.Expires.UTC()
			d.ValidUntil = &end
		}
		revision := ""
		for _, target := range slices.Sorted(maps.Keys(r.Targets)) {
			a := r.Targets[target]
			entry := ""
			for _, kind := range []string{evidence.Snapshot, evidence.Artifact, evidence.Public, evidence.Provenance} {
				d.FailedCheck = kind
				ref, ok := consume(key{kind, r.Version, target})
				if !ok {
					return pending(kind)
				}
				if !strings.HasSuffix(target, "-portable") || ref.Name != a.Name || !ValidFile(ref.Entry) || !evidence.Revision(ref.Revision) {
					return reject(TargetMismatch)
				}
				if ref.Size != a.Size {
					return reject(SizeMismatch)
				}
				if ref.SHA256 != a.SHA256 {
					return reject(DigestMismatch)
				}
				if revision != "" && revision != ref.Revision || entry != "" && entry != ref.Entry {
					return reject(TargetMismatch)
				}
				revision, entry = ref.Revision, ref.Entry
			}
		}
	}
	if len(observed) != 0 {
		d.FailedCheck = "publication_evidence"
		return reject(TargetMismatch)
	}
	d.Status, d.Code, d.FailedCheck = Allow, OK, ""
	return d
}
