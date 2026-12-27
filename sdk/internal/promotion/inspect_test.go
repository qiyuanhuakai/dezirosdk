package promotion

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

func TestReleaseCheckDiagnostics(t *testing.T) {
	f := setup(t)
	for _, test := range []struct {
		stage  string
		err    error
		code   v.Code
		status v.Status
	}{
		{evidence.Snapshot, badSignature, v.BadSignature, v.Deny},
		{"signed_tag", badSignature, v.BadSignature, v.Deny},
		{"attestation_verification", badSignature, v.BadSignature, v.Deny},
		{evidence.Provenance, badSignature, v.BadSignature, v.Deny},
		{evidence.Artifact, offline, v.SourceUnavailable, v.Pending},
	} {
		t.Run(test.stage, func(t *testing.T) {
			requirement := "public_build_evidence"
			err := fmt.Errorf("private-diagnostic: %w", test.err)
			if test.stage == evidence.Snapshot {
				requirement = evidence.Snapshot
			} else {
				err = checkError{test.stage, err}
			}
			d := Rejection(f.p, err, requirement)
			if d.FailedCheck != test.stage || d.Status != test.status || d.Code != test.code {
				t.Fatal(d)
			}
			if d.Status == v.Pending {
				if len(d.Missing) != 1 || d.Missing[0] != requirement {
					t.Fatal("missing proof changed", d)
				}
			} else if len(d.Missing) != 0 {
				t.Fatal("deny with missing proof", d)
			}
			if raw, err := json.Marshal(d); err != nil || strings.Contains(string(raw), "private-diagnostic") {
				t.Fatal("private provider output in decision", err)
			}
		})
	}
}

func TestInventoryOrderIsNotIdentity(t *testing.T) {
	r := v.PublicRelease{Assets: []v.PublicAsset{{ID: 17, Name: "b.zip"}, {ID: 81, Name: "a.zip"}}}
	first, err := canonicalInventory(r)
	if err != nil || r.Assets[0].ID != 17 {
		t.Fatal("inventory mutated or invalid", err)
	}
	r.Assets[0], r.Assets[1] = r.Assets[1], r.Assets[0]
	if again, err := canonicalInventory(r); err != nil || string(again) != string(first) {
		t.Fatal("asset order changed release identity", err)
	}
	r.Assets[0].ID++
	if replaced, err := canonicalInventory(r); err != nil || string(replaced) == string(first) {
		t.Fatal("replacement did not change release identity", err)
	}
}

func TestVerifiedStatementBinding(t *testing.T) {
	sum := []byte("expected checksum subject")
	arch := v.Asset{Name: "canvas.zip", Size: 120, SHA256: v.Digest([]byte("public"))}
	r := observedRelease{repo: "qiyuanhuakai/dezirocanvas", tag: "v0.1.1", revision: strings.Repeat("a", 40), assets: []trust.BoundAsset{{Asset: arch}}}
	source := "https://github.com/" + r.repo
	ref := "refs/tags/" + r.tag
	cert := map[string]string{
		"issuer": "https://token.actions.githubusercontent.com", "runnerEnvironment": "github-hosted", "buildSignerURI": source + "/.github/workflows/release.yml@" + ref, "buildSignerDigest": r.revision, "sourceRepositoryDigest": r.revision, "sourceRepositoryRef": ref, "sourceRepositoryURI": source, "sourceRepositoryOwnerIdentifier": "244143969", "sourceRepositoryIdentifier": "1503332457", "sourceRepositoryVisibilityAtSigning": "public", "runInvocationURI": source + "/actions/runs/1/attempts/1",
	}
	subject := func(name, sha string) map[string]any {
		return map[string]any{"name": name, "digest": map[string]string{"sha256": sha}}
	}
	subjects := []map[string]any{subject(sumsName, v.Digest(sum)), subject(arch.Name, arch.SHA256)}
	raw := func() []byte {
		statement := map[string]any{"predicateType": "https://slsa.dev/provenance/v1", "subject": subjects}
		data, err := json.Marshal([]any{map[string]any{"verificationResult": map[string]any{"statement": statement, "signature": map[string]any{"certificate": cert}}}})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	if receipt, err := r.statement(raw(), sum); err != nil || receipt != cert["runInvocationURI"] {
		t.Fatal(receipt, err)
	}
	for name, original := range cert {
		cert[name] = "another-workflow"
		if _, err := r.statement(raw(), sum); v.CodeOf(err) != v.BadSignature {
			t.Errorf("%s %v", name, err)
		}
		cert[name] = original
	}
	if _, err := r.statement(raw(), []byte("wrong")); v.CodeOf(err) != v.DigestMismatch {
		t.Fatal(err)
	}
	subjects[1] = subjects[0]
	if _, err := r.statement(raw(), sum); v.CodeOf(err) != v.DigestMismatch {
		t.Fatal(err)
	}
	subjects = subjects[:1]
	if _, err := r.statement(raw(), sum); v.CodeOf(err) != v.TargetMismatch {
		t.Fatal(err)
	}
}

func TestDecisionReportCannotAuthorize(t *testing.T) {
	f := setup(t)
	b := f.bundle(t, 1, "v0.1.1", "")
	tx := f.start(t)
	d, files := tx.Review(t.Context(), f.p, f.root, b)
	if d.Status != v.Allow {
		t.Fatal(d)
	}
	raw, err := json.Marshal(map[string]any{"publication": d, "evidence": d.Evidence})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "failedCheck") {
		t.Fatal("unexpected failure on approval")
	}
	q := v.Request{Policy: f.p, Action: v.Publish, Catalog: b.Catalog, Now: f.now}
	if err = json.Unmarshal(raw, &q); err != nil {
		t.Fatal(err)
	}
	out, err := (v.Engine{}).Evaluate(t.Context(), q)
	if err != nil || out.Status != v.Pending || out.FailedCheck != "publication_evidence" || q.Publication != nil {
		t.Fatal(out, err)
	}
	// Public output and caller-owned data cannot mutate the pending write.
	files[trust.CatalogPath(f.p.ID)][0] ^= 1
	b.Catalog[0] ^= 1
	d.Evidence[0].SHA256 = "changed"
	if _, err := tx.Finish(t.Context(), Genesis, f.now); err != nil {
		t.Fatal(err)
	}
	f.expect(t, f.start(t), nil, v.Allow, v.OK)
	f.now = f.now.Add(-6 * time.Minute)
	if _, err = open(t.Context(), f.remote, f.now); v.CodeOf(err) != v.ClockUncertain {
		t.Fatal(err)
	}
}
