package promotion

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/evidence"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/artifact"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

const (
	sumsName      = "SHA256SUMS.txt"
	bundleName    = "provenance.sigstore.json"
	assetFields   = `{name,id,size,state,digest,updated_at}`
	releaseFields = `{id,tag_name,prerelease,draft,published_at,assets:[.assets[]|` + assetFields + `]}`
)

func reference(a trust.BoundAsset, kind, source string) evidence.Reference {
	b := a.Binding
	return evidence.Reference{Kind: kind, ID: b.ID, Version: b.Version, Target: b.Target, Name: a.Asset.Name, Size: a.Asset.Size, SHA256: a.Asset.SHA256, Entry: b.Entry, Revision: b.Revision, Source: source}
}

type observedRelease struct {
	tag, revision, repo string
	assets              []trust.BoundAsset
}

func (github) Inspect(ctx context.Context, p v.Policy, repo trust.Repository) ([]evidence.Reference, error) {
	versions := map[string][]trust.BoundAsset{}
	for _, a := range repo.Assets {
		b := a.Binding
		if !evidence.Revision(b.Revision) || b.Repo != p.Repo || b.ID != p.ID || !v.ValidTag(b.Version) || !a.Asset.Valid() {
			return nil, mismatch
		}
		versions[b.Version] = append(versions[b.Version], a)
	}
	var result []evidence.Reference
	for _, tag := range slices.Sorted(maps.Keys(versions)) {
		set := versions[tag]
		if len(set) != len(p.Targets) {
			return nil, missing
		}
		r := observedRelease{tag, set[0].Binding.Revision, p.Repo, set}
		for _, a := range set {
			if a.Binding.Revision != r.revision {
				return nil, mismatch
			}
		}
		checked, err := r.inspect(ctx)
		if err != nil {
			return nil, err
		}
		result = append(result, checked...)
	}
	return result, nil
}
func (r observedRelease) inventory(ctx context.Context) ([]byte, map[string]v.Asset, error) {
	raw, err := get(ctx, "repos/"+r.repo+"/releases/tags/"+r.tag, releaseFields)
	if err != nil {
		return nil, nil, err
	}
	info, inventory, err := v.Inventory(raw, r.tag)
	if err != nil {
		return nil, nil, err
	}
	if len(inventory) != len(r.assets)+2 {
		return nil, nil, mismatch
	}
	release := v.Release{Schema: 1, ID: r.assets[0].Binding.ID, Version: r.tag, Targets: map[string]v.Asset{}}
	for _, a := range r.assets {
		release.Targets[a.Binding.Target] = a.Asset
	}
	if code := info.Compare(release); code != v.OK {
		return nil, nil, v.Failure{Code: code}
	}
	if inventory[sumsName].Size <= 0 || inventory[bundleName].Size <= 0 {
		return nil, nil, missing
	}
	normalized, err := canonicalInventory(info)
	return normalized, inventory, err
}

// Inventory rejects duplicate names. GitHub can return the same attachments
// in another order, which does not change their signed identities.
func canonicalInventory(info v.PublicRelease) ([]byte, error) {
	info.Assets = slices.Clone(info.Assets)
	slices.SortFunc(info.Assets, func(a, b v.PublicAsset) int {
		return strings.Compare(a.Name, b.Name)
	})
	return json.Marshal(info)
}

func (r observedRelease) checkTag(ctx context.Context) error {
	raw, err := get(ctx, "repos/"+r.repo+"/commits/"+r.tag, signedFields)
	if err != nil {
		return err
	}
	s, err := signed(raw)
	if err != nil {
		return err
	}
	if s.SHA != r.revision {
		return v.Failure{Code: v.VersionConflict}
	}
	return nil
}

// Download through the public URL, without credentials. Redirected signed
// URLs are never reported or followed to another origin.
func (r observedRelease) open(ctx context.Context, a v.Asset) (io.ReadCloser, error) {
	if !a.Valid() {
		return nil, invalid
	}
	u := "https://github.com/" + r.repo + "/releases/download/" + r.tag + "/" + a.Name
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, invalid
	}
	req.Header.Set("Accept-Encoding", "identity")
	client := http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(next *http.Request, via []*http.Request) error {
		u := next.URL
		if len(via) != 1 || via[0].URL.Host != "github.com" || u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Host != "release-assets.githubusercontent.com" && u.Host != "objects.githubusercontent.com") {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, offline
	}
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Encoding") != "" && res.Header.Get("Content-Encoding") != "identity" {
		res.Body.Close()
		if res.StatusCode == 429 {
			return nil, v.Failure{Code: v.RateLimited}
		}
		return nil, offline
	}
	if res.ContentLength >= 0 && res.ContentLength != a.Size {
		res.Body.Close()
		return nil, v.Failure{Code: v.SizeMismatch}
	}
	return res.Body, nil
}
func (r observedRelease) small(ctx context.Context, a v.Asset) ([]byte, error) {
	if a.Size > v.Limit {
		return nil, v.Failure{Code: v.SizeMismatch}
	}
	body, err := r.open(ctx, a)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, a.Size+1))
	if err != nil {
		return nil, offline
	}
	if int64(len(raw)) != a.Size {
		return nil, v.Failure{Code: v.SizeMismatch}
	}
	if v.Digest(raw) != a.SHA256 {
		return nil, v.Failure{Code: v.DigestMismatch}
	}
	return raw, nil
}
func (r observedRelease) archive(ctx context.Context, a trust.BoundAsset) (evidence.Reference, error) {
	body, err := r.open(ctx, a.Asset)
	if err != nil {
		return evidence.Reference{}, err
	}
	defer body.Close()
	file, err := artifact.InspectStream(ctx, body, a.Asset, a.Binding.Target)
	if err != nil {
		if v.CodeOf(err) == v.ConfigError {
			return evidence.Reference{}, offline
		}
		return evidence.Reference{}, err
	}
	b := a.Binding
	program := ""
	if b.ID == "dezirocanvas" {
		program = v.ModulePrefix + b.ID + "/cmd/deziro-canvas"
	}
	if err = file.Binary.CheckPortableBuild(b.ID, b.Version, b.Revision, b.Entry, program); err != nil {
		return evidence.Reference{}, err
	}
	if file.Asset != a.Asset || file.Target != b.Target || len(file.Helpers) != 0 {
		return evidence.Reference{}, mismatch
	}
	return reference(a, evidence.Artifact, "sha256:"+file.Binary.SHA256), nil
}
func (r observedRelease) inspect(ctx context.Context) ([]evidence.Reference, error) {
	if err := r.checkTag(ctx); err != nil {
		return nil, checkError{"signed_tag", err}
	}
	raw, inventory, err := r.inventory(ctx)
	if err != nil {
		return nil, checkError{evidence.Public, err}
	}
	sums, err := r.small(ctx, inventory[sumsName])
	if err != nil {
		return nil, checkError{"checksums", err}
	}
	checks, err := v.ParseChecksums(sums)
	if err != nil {
		return nil, checkError{"checksums", err}
	}
	if len(checks) != len(r.assets) {
		return nil, checkError{"checksums", mismatch}
	}
	for _, a := range r.assets {
		if checks[a.Asset.Name] != a.Asset.SHA256 {
			return nil, checkError{"checksums", v.Failure{Code: v.DigestMismatch}}
		}
	}
	proof, err := r.small(ctx, inventory[bundleName])
	if err != nil {
		return nil, checkError{"provenance_bundle", err}
	}
	if !safejson.UniqueNullable(proof) {
		return nil, checkError{"provenance_bundle", badSignature}
	}
	workflow, err := r.provenance(ctx, sums, proof)
	if err != nil {
		return nil, err
	}
	var refs []evidence.Reference
	for _, a := range r.assets {
		measured, err := r.archive(ctx, a)
		if err != nil {
			return nil, checkError{evidence.Artifact, err}
		}
		refs = append(refs, measured, reference(a, evidence.Public, "github:"+v.Digest(raw)), reference(a, evidence.Provenance, workflow+"#sha256="+v.Digest(proof)))
	}
	after, _, err := r.inventory(ctx)
	if err != nil {
		return nil, checkError{"public_release_recheck", err}
	}
	if v.Digest(raw) != v.Digest(after) {
		return nil, checkError{"public_release_recheck", conflict}
	}
	if err = r.checkTag(ctx); err != nil {
		return nil, checkError{"signed_tag_recheck", err}
	}
	return refs, nil
}

type signedStatement struct {
	Verification struct {
		Statement struct {
			Predicate string `json:"predicateType"`
			Subjects  []struct {
				Name   string
				Digest map[string]string
			} `json:"subject"`
		} `json:"statement"`
		Signature struct {
			Certificate struct {
				Issuer, RunnerEnvironment, BuildSignerURI, BuildSignerDigest, SourceRepositoryURI, SourceRepositoryDigest, SourceRepositoryRef, SourceRepositoryIdentifier, SourceRepositoryOwnerIdentifier, RunInvocationURI, SourceRepositoryVisibilityAtSigning string
			} `json:"certificate"`
		} `json:"signature"`
	} `json:"verificationResult"`
}

func (r observedRelease) statement(data []byte, sums []byte) (string, error) {
	var list []signedStatement
	if !safejson.UniqueNullable(data) || json.Unmarshal(data, &list) != nil || len(list) != 1 {
		return "", badSignature
	}
	s := list[0].Verification
	c := s.Signature.Certificate
	source := "https://github.com/" + r.repo
	ref := "refs/tags/" + r.tag
	if s.Statement.Predicate != "https://slsa.dev/provenance/v1" || c.Issuer != "https://token.actions.githubusercontent.com" || c.RunnerEnvironment != "github-hosted" ||
		c.SourceRepositoryRef != ref || c.SourceRepositoryURI != source || c.SourceRepositoryDigest != r.revision ||
		c.BuildSignerURI != source+"/.github/workflows/release.yml@"+ref || c.BuildSignerDigest != r.revision ||
		c.SourceRepositoryOwnerIdentifier != "244143969" || c.SourceRepositoryVisibilityAtSigning != "public" ||
		r.repo == v.Owner+"dezirocanvas" && c.SourceRepositoryIdentifier != "1503332457" ||
		!strings.HasPrefix(c.RunInvocationURI, source+"/actions/runs/") {
		return "", badSignature
	}
	expected := map[string]string{sumsName: v.Digest(sums)}
	for _, a := range r.assets {
		expected[a.Asset.Name] = a.Asset.SHA256
	}
	if len(expected) != len(r.assets)+1 || len(s.Statement.Subjects) != len(expected) {
		return "", mismatch
	}
	for _, sub := range s.Statement.Subjects {
		hash, ok := expected[sub.Name]
		if !ok || sub.Digest["sha256"] != hash {
			return "", v.Failure{Code: v.DigestMismatch}
		}
		delete(expected, sub.Name)
	}
	return c.RunInvocationURI, nil
}
func (r observedRelease) provenance(ctx context.Context, sums, proof []byte) (string, error) {
	folder, err := os.MkdirTemp("", "dz-evidence-*")
	if err != nil {
		return "", v.Failure{Code: v.StorageError}
	}
	defer os.RemoveAll(folder)
	path := filepath.Join(folder, sumsName)
	bundle := filepath.Join(folder, bundleName)
	if os.WriteFile(path, sums, 0600) != nil || os.WriteFile(bundle, proof, 0600) != nil {
		return "", v.Failure{Code: v.StorageError}
	}
	// Verify the signed checksums subject, then bind the other six subjects
	// from that SAME verified SLSA statement to the full matrix.
	data, err := gh(ctx, nil, "attestation", "verify", path, "--bundle", bundle, "--repo", r.repo,
		"--signer-workflow", r.repo+"/.github/workflows/release.yml", "--source-ref", "refs/tags/"+r.tag, "--source-digest", r.revision,
		"--deny-self-hosted-runners", "--format", "json")
	if err != nil {
		return "", checkError{"attestation_verification", err}
	}
	workflow, err := r.statement(data, sums)
	if err != nil {
		return "", checkError{evidence.Provenance, err}
	}
	return workflow, nil
}
