// Package sigproof checks the signed GitHub Actions release-set evidence used
// by DeziroMenu. It has no network fallback, installer or credential store.
package sigproof

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"

	"github.com/sigstore/sigstore-go/pkg/bundle"
	"github.com/sigstore/sigstore-go/pkg/root"
	sig "github.com/sigstore/sigstore-go/pkg/verify"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// The host-provided public trust material is independent of release assets.
//
//go:embed roots/sigstore-public-root.json
var trustedRoot []byte

const (
	rootDigest = "3c2cc7f357dc064ec527fdcd78da6e9245c21a381e1abaa0f2b62b186bcac1a1"
	issuer     = "https://token.actions.githubusercontent.com"
	workflow   = ".github/workflows/ci.yml"
	checksums  = "SHA256SUMS.txt"
	maxBundle  = 2 << 20
)

type Policy struct {
	ID       string `json:"id"`
	Repo     string `json:"repo"`
	RepoID   string `json:"repositoryID"`
	OwnerID  string `json:"ownerID"`
	Tag      string `json:"tag"`
	Revision string `json:"revision"`
}

func Menu(tag, revision string) Policy {
	return Policy{ID: "deziromenu", Repo: v.Owner + "deziromenu", RepoID: "1493728278", OwnerID: "244143969", Tag: tag, Revision: revision}
}

func (p Policy) valid() bool {
	rev, err := hex.DecodeString(p.Revision)
	return err == nil && len(rev) == 20 && v.ValidTag(p.Tag) && p == Menu(p.Tag, p.Revision)
}

func (p Policy) Identity() string {
	return "https://github.com/" + p.Repo + "/" + workflow + "@refs/tags/" + p.Tag
}
func (p Policy) Digest() string {
	b, _ := json.Marshal(p)
	return v.Digest(append([]byte("sigstore-v1\n"+rootDigest+"\n"+issuer+"\n"+workflow+"\n"), b...))
}

// Evidence can only be populated by verifying a complete, signed statement.
// The signature authenticates name and SHA-256 together. Size and platform
// still need an independent check against the release matrix and local bytes.
type Evidence struct {
	policy   Policy
	subjects map[string]string
}

func (e *Evidence) Covers(p Policy, name, digest string) bool {
	return e != nil && e.policy == p && v.ValidDigest(digest) && e.subjects[name] == digest
}

var invalid = v.Failure{Code: v.InvalidSchema}
var missing = v.Failure{Code: v.ProofMissing}
var bad = v.Failure{Code: v.BadSignature}
var mismatch = v.Failure{Code: v.TargetMismatch}
var digestMismatch = v.Failure{Code: v.DigestMismatch}

// Verify binds the attestation to the actual checksum file, the repository's
// numeric identity, the workflow ref, the push event and the expected commit.
func Verify(ctx context.Context, p Policy, raw, sums []byte) (*Evidence, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !p.valid() || v.Digest(trustedRoot) != rootDigest {
		return nil, v.Failure{Code: v.ConfigError}
	}
	if len(raw) == 0 || len(sums) == 0 {
		return nil, missing
	}
	if len(raw) > maxBundle || len(sums) > v.Limit || !safejson.Unique(raw) {
		return nil, invalid
	}
	var b bundle.Bundle
	if json.Unmarshal(raw, &b) != nil {
		return nil, invalid
	}
	roots, err := root.NewTrustedRootFromJSON(trustedRoot)
	if err != nil {
		return nil, v.Failure{Code: v.ConfigError}
	}
	verifier, err := sig.NewVerifier(roots, sig.WithTransparencyLog(1), sig.WithObserverTimestamps(1), sig.WithSignedCertificateTimestamps(1))
	if err != nil {
		return nil, v.Failure{Code: v.ConfigError}
	}
	id, err := sig.NewShortCertificateIdentity(issuer, "", p.Identity(), "")
	if err != nil {
		return nil, invalid
	}
	digest := sha256.Sum256(sums)
	res, err := verifier.Verify(&b, sig.NewPolicy(sig.WithArtifactDigest("sha256", digest[:]), sig.WithCertificateIdentity(id)))
	if err != nil {
		return nil, bad
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if res == nil || res.Signature == nil || res.Signature.Certificate == nil || res.Statement == nil || res.Statement.PredicateType != "https://slsa.dev/provenance/v1" || res.Statement.Predicate == nil {
		return nil, missing
	}
	repo := "https://github.com/" + p.Repo
	ref := "refs/tags/" + p.Tag
	cert := res.Signature.Certificate
	if cert.SourceRepositoryURI != repo || cert.SourceRepositoryRef != ref ||
		cert.SourceRepositoryIdentifier != p.RepoID || cert.SourceRepositoryOwnerIdentifier != p.OwnerID ||
		cert.SourceRepositoryDigest != p.Revision || cert.RunnerEnvironment != "github-hosted" || cert.BuildTrigger != "push" {
		return nil, mismatch
	}
	pred, err := json.Marshal(res.Statement.Predicate)
	if err != nil {
		return nil, invalid
	}
	var provenance struct {
		BuildDefinition struct {
			BuildType          string
			ExternalParameters struct {
				Workflow struct{ Path, Ref, Repository string }
			}
			ResolvedDependencies []struct {
				URI    string
				Digest map[string]string
			}
		}
	}
	if json.Unmarshal(pred, &provenance) != nil {
		return nil, invalid
	}
	bd := provenance.BuildDefinition
	w := bd.ExternalParameters.Workflow
	if bd.BuildType != "https://actions.github.io/buildtypes/workflow/v1" || w.Path != workflow || w.Repository != repo || w.Ref != ref {
		return nil, mismatch
	}
	found := false
	for _, dep := range bd.ResolvedDependencies {
		if dep.URI == "git+"+repo+"@"+ref {
			if found || dep.Digest["gitCommit"] != p.Revision {
				return nil, mismatch
			}
			found = true
		}
	}
	if !found {
		return nil, missing
	}
	names := map[string]string{}
	for _, s := range res.Statement.Subject {
		name, digest := s.GetName(), s.GetDigest()["sha256"]
		if !v.ValidFile(name) || !v.ValidDigest(digest) || names[name] != "" {
			return nil, invalid
		}
		names[name] = digest
	}
	if names[checksums] != v.Digest(sums) {
		return nil, digestMismatch
	}
	expected, err := v.ParseChecksums(sums)
	if err != nil {
		return nil, err
	}
	if len(expected)+1 != len(names) {
		return nil, missing
	}
	for name, digest := range expected {
		if names[name] != digest {
			return nil, digestMismatch
		}
	}
	return &Evidence{policy: p, subjects: names}, nil
}
