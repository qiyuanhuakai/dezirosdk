package promotion

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

// A check name is fixed by the provider. Keep the underlying failure for
// classification without returning process output, local paths or signed URLs.
type checkError struct {
	check string
	cause error
}

func (e checkError) Error() string { return e.check }
func (e checkError) Unwrap() error { return e.cause }

func Rejection(p v.Policy, err error, requirement string) v.Decision {
	code := trust.FailureCode(err)
	d := v.Decision{EngineBuild: v.Build, Action: v.Publish, PolicyDigest: p.Digest(), Subject: v.Subject{ID: p.ID, Repo: p.Repo}, Code: code, Status: v.Deny}
	d.FailedCheck, _, _ = strings.Cut(requirement, ":")
	var detail checkError
	if errors.As(err, &detail) {
		d.FailedCheck = detail.check
	}
	switch code {
	case v.ProofMissing, v.SourceUnavailable, v.RateLimited, v.RecoveryRequired:
		d.Status = v.Pending
		d.Missing = []string{requirement}
	}
	return d
}
func ordered(assets []trust.BoundAsset) bool {
	tags := map[string]map[string]bool{}
	for _, a := range assets {
		v := a.Binding.Version
		if tags[v] == nil {
			tags[v] = map[string]bool{}
		}
		name := strings.ToLower(a.Asset.Name)
		if tags[v][name] {
			return false
		}
		tags[v][name] = true
	}
	return len(tags) > 0
}

// Review may approve either an incoming signed bundle or the last committed
// product. Both go through identical validation, including public downloads.
func (t *Transaction) Review(ctx context.Context, p v.Policy, anchor []byte, candidate *trust.Bundle) (v.Decision, map[string][]byte) {
	fail := func(err error, requirement string) (v.Decision, map[string][]byte) {
		return Rejection(p, err, requirement), nil
	}
	if err := ctx.Err(); err != nil {
		return fail(err, "context")
	}
	if p.Profile != "portable-v1" {
		return fail(missing, "production_provider:"+p.Profile)
	}
	if _, used := t.deadlines[p.ID]; used {
		return fail(conflict, evidence.Ledger)
	}
	old, ok := t.before.Products[p.ID]
	var prior *trust.Prior
	if ok {
		prior = &old.Prior
	}
	var b trust.Bundle
	if candidate == nil {
		if !ok {
			return fail(missing, evidence.Snapshot)
		}
		b = old.bundle()
	} else {
		b = *candidate
	}
	plan, err := trust.Publication(ctx, p, anchor, b, prior, t.engineTime)
	if err != nil {
		return fail(err, evidence.Snapshot)
	}
	if !ordered(plan.Assets) {
		return fail(mismatch, evidence.Artifact)
	}
	history := plan.Checkpoint.History
	source := strconv.FormatInt(history.Snapshot.Version, 10) + ".snapshot.json"
	refs := []evidence.Reference{
		{Kind: evidence.Snapshot, ID: p.ID, SHA256: history.Snapshot.SHA256, Source: source},
		{Kind: evidence.Ledger, ID: p.ID, Revision: t.base.SHA, SHA256: t.digest, Source: Repository},
	}
	for _, a := range plan.Assets {
		refs = append(refs, reference(a, evidence.Snapshot, "sha256:"+history.Targets.SHA256))
	}
	collected, err := t.src.Inspect(ctx, p, plan)
	if err != nil {
		return fail(err, "public_build_evidence")
	}
	refs = append(refs, collected...)
	proof := evidence.Collect(evidence.Scope{Product: p.ID, Repo: p.Repo, Policy: plan.Checkpoint.Policy, Catalog: v.Digest(b.Catalog), Observed: t.engineTime, Until: plan.ValidUntil}, refs)
	d, err := (v.Engine{}).Evaluate(ctx, v.Request{Action: v.Publish, Policy: p, Catalog: b.Catalog, Now: t.engineTime, Publication: proof})
	if err != nil {
		return fail(err, "context")
	}
	if d.Status != v.Allow {
		return d, nil
	}
	// Hold the complete chain, including any rotations not repeated by a
	// previously trusted publisher. Never copy an arbitrary input directory.
	roots := make([][]byte, 0)
	prefix := "updates/v2/" + p.ID + "/roots/"
	for name, raw := range plan.Objects {
		if strings.HasPrefix(name, prefix) {
			roots = append(roots, raw)
		}
	}
	rootVersion := func(raw []byte) int64 {
		var r struct{ Signed struct{ Version int64 } }
		_ = json.Unmarshal(raw, &r)
		return r.Signed.Version
	}
	sort.Slice(roots, func(i, j int) bool { return rootVersion(roots[i]) < rootVersion(roots[j]) })
	b.Roots = roots
	content, _ := json.Marshal(collected)
	digest := v.Digest(content)
	if ok && old.same(b) {
		if !maps.Equal(plan.Checkpoint.Identities, old.Prior.Checkpoint.Identities) || history != old.Prior.Checkpoint.History || old.Evidence != digest {
			return fail(conflict, evidence.Ledger)
		}
	} else {
		if candidate == nil {
			return fail(conflict, evidence.Ledger)
		}
		observed := t.engineTime
		if ok && old.Prior.Observed.After(observed) {
			observed = old.Prior.Observed
		}
		t.next.Products[p.ID] = product{Prior: trust.Prior{Checkpoint: plan.Checkpoint, Observed: observed, Roots: roots}, Timestamp: slices.Clone(b.Timestamp), Snapshot: slices.Clone(b.Snapshot), Targets: slices.Clone(b.Targets), Catalog: slices.Clone(b.Catalog), Evidence: digest}
		t.changed = true
	}
	t.deadlines[p.ID] = *d.ValidUntil
	return d, plan.Objects
}
