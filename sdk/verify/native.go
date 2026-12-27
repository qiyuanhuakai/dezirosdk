package verify

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
)

// NativePolicy must be supplied by the trusted host, never selected by a
// downloaded manifest. ProofKey signs the canonical manifest, ArchiveKey signs
// the full archive digest. The host's MyGo verifier remains mandatory.
type NativePolicy struct {
	ID         string            `json:"id"`
	Profile    string            `json:"profile"`
	ArchiveKey ed25519.PublicKey `json:"archiveKey"`
	ProofKey   ed25519.PublicKey `json:"proofKey,omitempty"`
}
type Delta struct {
	From      string `json:"from"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}
type Previous struct {
	Version   string `json:"version"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}
type Note struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
}

// LinuxPackage describes evidence for a system-managed installation. It never
// grants permission to replace package manager files through the app.
type LinuxPackage struct {
	Version   string `json:"version"`
	Arch      string `json:"arch"`
	Format    string `json:"format"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

// The field order up to Proof is the existing manifest-proof-v1 wire contract.
type Manifest struct {
	Target        string                  `json:"target"`
	Version       string                  `json:"version"`
	Date          string                  `json:"date"`
	Notes         string                  `json:"notes"`
	URL           string                  `json:"url"`
	Size          int64                   `json:"size"`
	SHA256        string                  `json:"sha256"`
	Signature     string                  `json:"signature"`
	Proof         string                  `json:"proof,omitempty"`
	Deltas        []Delta                 `json:"deltas,omitempty"`
	Previous      []Previous              `json:"previous,omitempty"`
	Changelog     []Note                  `json:"changelog,omitempty"`
	LinuxPackages map[string]LinuxPackage `json:"linuxPackages,omitempty"`
}

func signatureBytes(s string) []byte {
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || len(b) != ed25519.SignatureSize || base64.StdEncoding.EncodeToString(b) != s {
		return nil
	}
	return b
}

func (p NativePolicy) prefix(version string) string {
	return "https://github.com/" + Owner + p.ID + "/releases/download/" + version + "/"
}

func (p NativePolicy) Validate() error {
	if !ValidID(p.ID) || len(p.ArchiveKey) != ed25519.PublicKeySize {
		return failure(ProofMissing)
	}
	switch p.Profile {
	case "manifest-proof-v1":
		if len(p.ProofKey) != ed25519.PublicKeySize {
			return failure(ProofMissing)
		}
	case "mygo-v1":
		if len(p.ProofKey) != 0 {
			return failure(InvalidSchema)
		}
	default:
		return failure(ProofMissing)
	}
	return nil
}

// ParseManifest checks the authenticated manifest against a specific product,
// version and platform. Generic discovery never authorizes this operation.
func (p NativePolicy) ParseManifest(raw []byte, tag, platform string) (Manifest, error) {
	var m Manifest
	if err := p.Validate(); err != nil {
		return m, err
	}
	if !ValidTag(tag) || !ValidTarget(platform+"-mygo") && platform != "darwin-universal" || len(raw) > Limit || safejson.Decode(raw, &m) != nil {
		return Manifest{}, failure(InvalidSchema)
	}
	if m.Version != strings.TrimPrefix(tag, "v") || m.Target != "" && m.Target != platform {
		return Manifest{}, failure(TargetMismatch)
	}
	if p.Profile == "manifest-proof-v1" {
		if m.Target == "" || m.Proof == "" || m.SHA256 == "" {
			return Manifest{}, failure(ProofMissing)
		}
		if semver.Prerelease(tag) != "" || len(m.Deltas)+len(m.Previous)+len(m.Changelog)+len(m.LinuxPackages) > 0 {
			return Manifest{}, failure(InvalidSchema)
		}
		canonical := m
		canonical.Proof = ""
		encoded, err := json.Marshal(canonical)
		if err != nil || !ed25519.Verify(p.ProofKey, encoded, signatureBytes(m.Proof)) {
			return Manifest{}, failure(BadSignature)
		}
	} else if m.Proof != "" {
		return Manifest{}, failure(ProofMissing)
	}
	for format, pkg := range m.LinuxPackages {
		if format != "deb" && format != "rpm" && format != "arch" || pkg.Format != format || platform != "linux-"+pkg.Arch ||
			pkg.Version != m.Version || pkg.Size < 1 || pkg.Size > 512<<20 || !ValidDigest(pkg.SHA256) {
			return Manifest{}, failure(TargetMismatch)
		}
		data := fmt.Sprintf("%s/linux-package/v1\n%s\n%s\n%s\n%d\n%s\n", p.ID, pkg.Version, pkg.Arch, pkg.Format, pkg.Size, pkg.SHA256)
		if !ed25519.Verify(p.ArchiveKey, []byte(data), signatureBytes(pkg.Signature)) {
			return Manifest{}, failure(BadSignature)
		}
	}
	prefix := p.prefix(tag)
	check := func(address string, size int64, signature string) bool {
		name, ok := strings.CutPrefix(address, prefix)
		return ok && ValidFile(name) && size > 0 && size <= MaxFile && len(signatureBytes(signature)) == ed25519.SignatureSize
	}
	if !check(m.URL, m.Size, m.Signature) {
		return Manifest{}, failure(InvalidSchema)
	}
	if m.SHA256 != "" {
		if !ValidDigest(m.SHA256) {
			return Manifest{}, failure(InvalidSchema)
		}
		digest, _ := hex.DecodeString(m.SHA256)
		if !ed25519.Verify(p.ArchiveKey, digest, signatureBytes(m.Signature)) {
			return Manifest{}, failure(BadSignature)
		}
	}
	names := map[string]bool{m.URL: true}
	from := map[string]bool{}
	for _, d := range m.Deltas {
		if !check(d.URL, d.Size, d.Signature) || names[d.URL] || !ValidVersion(d.From) || semver.Compare(Version(d.From), tag) >= 0 || from[Version(d.From)] {
			return Manifest{}, failure(InvalidSchema)
		}
		names[d.URL] = true
		from[Version(d.From)] = true
	}
	return m, nil
}

// CheckNativeArchive verifies the signature over the actual full file digest.
// The caller must provide the same bytes for the signed manifest and archive
// evidence. The result only covers this evidence, never installation.
func (p NativePolicy) CheckNativeArchive(raw []byte, tag, platform string, a Asset) error {
	_, err := p.MatchNativeArchive(raw, tag, platform, a)
	return err
}

// MatchNativeArchive returns the exact manifest used to validate the archive
// identity. The caller can inspect its Linux package obligations without
// reparsing or rechecking signatures.
func (p NativePolicy) MatchNativeArchive(raw []byte, tag, platform string, a Asset) (Manifest, error) {
	m, err := p.ParseManifest(raw, tag, platform)
	if err != nil {
		return Manifest{}, err
	}
	if !a.Valid() || m.URL != p.prefix(tag)+a.Name {
		return Manifest{}, failure(TargetMismatch)
	}
	if m.Size != a.Size {
		return Manifest{}, failure(SizeMismatch)
	}
	if m.SHA256 != "" {
		// ParseManifest has already verified the signature over this digest.
		if a.SHA256 != m.SHA256 {
			return Manifest{}, failure(DigestMismatch)
		}
		return m, nil
	}
	digest, _ := hex.DecodeString(a.SHA256)
	if !ed25519.Verify(p.ArchiveKey, digest, signatureBytes(m.Signature)) {
		return Manifest{}, failure(BadSignature)
	}
	return m, nil
}
