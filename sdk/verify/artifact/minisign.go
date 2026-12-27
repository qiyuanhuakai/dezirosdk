package artifact

import (
	"context"
	"encoding/base64"
	"io"
	"path/filepath"
	"strings"

	"aead.dev/minisign"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// The DezirClip host uses Tauri's outer Base64 encoding of a Minisign public
// key and detached signature. Only the streamed ED profile was observed and
// tested. Never silently switch to a legacy algorithm.
type minisignProof struct {
	key       minisign.PublicKey
	signature []byte
	stream    *minisign.Reader
}

func (p *minisignProof) wrap(r io.Reader) io.Reader {
	p.stream = minisign.NewReader(r)
	return p.stream
}
func (p *minisignProof) valid() bool { return p.stream != nil && p.stream.Verify(p.key, p.signature) }

func decodePacket(s string) ([]byte, error) {
	if len(s) == 0 || len(s) > 8192 {
		return nil, errFormat
	}
	b, err := base64.StdEncoding.Strict().DecodeString(s)
	if err != nil || base64.StdEncoding.EncodeToString(b) != s {
		return nil, errFormat
	}
	return b, nil
}

func readKey(publicKey string) (minisign.PublicKey, error) {
	var key minisign.PublicKey
	packet, err := decodePacket(publicKey)
	if err != nil || key.UnmarshalText(packet) != nil || key.Algorithm() != minisign.EdDSA {
		return key, errFormat
	}
	return key, nil
}
func ValidTauriKey(publicKey string) bool {
	_, err := readKey(publicKey)
	return err == nil
}

// MeasureTauri verifies both signatures, the exact name and version, and
// computes the release SHA-256 from the same read. The caller supplies a
// trusted host key and compares the result to its build and release evidence.
func MeasureTauri(ctx context.Context, path, tag, publicKey, encodedSignature string) (verify.Asset, error) {
	return measureSigned(ctx, path, tag, publicKey, encodedSignature, nil)
}

func measureSigned(ctx context.Context, path, tag, publicKey, encodedSignature string, copyTo io.Writer) (verify.Asset, error) {
	if err := ctx.Err(); err != nil {
		return verify.Asset{}, err
	}
	if !verify.ValidTag(tag) {
		return verify.Asset{}, errFormat
	}
	key, err := readKey(publicKey)
	if err != nil {
		return verify.Asset{}, err
	}
	packet, err := decodePacket(encodedSignature)
	var sig minisign.Signature
	if err != nil || sig.UnmarshalText(packet) != nil || sig.Algorithm != minisign.HashEdDSA {
		return verify.Asset{}, errFormat
	}
	if sig.KeyID != key.ID() {
		return verify.Asset{}, verify.Failure{Code: verify.BadSignature}
	}
	var files, versions int
	for _, part := range strings.Split(sig.TrustedComment, "\t") {
		field, value, _ := strings.Cut(part, ":")
		switch field {
		case "file":
			files++
			if value != filepath.Base(path) {
				return verify.Asset{}, errTarget
			}
		case "version":
			versions++
			if value != strings.TrimPrefix(tag, "v") {
				return verify.Asset{}, errTarget
			}
		}
	}
	if files != 1 || versions != 1 {
		return verify.Asset{}, errTarget
	}
	return measure(ctx, path, copyTo, &minisignProof{key: key, signature: packet})
}
