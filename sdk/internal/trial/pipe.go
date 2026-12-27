package trial

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

// This protocol only counts and hashes a stream. It never accepts a path,
// looks up a product, writes an archive, or grants install authority.
const (
	pipeSchema = 1
	maxMessage = 2048
	timeout    = 3 * time.Minute
)

type header struct {
	Schema  int    `json:"schema"`
	Nonce   string `json:"nonce"`
	Subject string `json:"subject"`
	Until   int64  `json:"until"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
}

type observed struct {
	Schema  int    `json:"schema"`
	Nonce   string `json:"nonce"`
	Subject string `json:"subject"`
	Bytes   int64  `json:"bytes"`
	SHA256  string `json:"sha256"`
}

// PipeReceipt is a diagnostic only. The request nonce is never persisted.
type PipeReceipt struct {
	Scope  string `json:"scope"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

func (h header) validate(now time.Time) error {
	if h.Schema != pipeSchema || !v.ValidDigest(h.Nonce) || !v.ValidDigest(h.Subject) || !v.ValidDigest(h.SHA256) || h.Size < 1 || h.Size > v.MaxFile {
		return invalid
	}
	if h.Until <= now.UnixMilli() {
		return v.Failure{Code: v.Expired}
	}
	if h.Until > now.Add(timeout).UnixMilli() {
		return v.Failure{Code: v.ClockUncertain}
	}
	return nil
}

func (h header) frame() ([]byte, error) {
	raw, err := json.Marshal(h)
	if err != nil || len(raw) > maxMessage {
		return nil, invalid
	}
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(raw))), raw...), nil
}

// ReadPipe is invoked only by the isolated diagnostic mode of this CLI.
// Failure, including trailing data, is silent and yields no receipt.
func ReadPipe(in io.Reader, out io.Writer) error {
	var size uint32
	if binary.Read(in, binary.BigEndian, &size) != nil || size == 0 || size > maxMessage {
		return invalid
	}
	raw := make([]byte, size)
	if _, err := io.ReadFull(in, raw); err != nil {
		return invalid
	}
	var h header
	if safejson.Decode(raw, &h) != nil {
		return invalid
	}
	if err := h.validate(time.Now()); err != nil {
		return err
	}
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(in, h.Size+1))
	if err != nil || n != h.Size {
		return v.Failure{Code: v.SizeMismatch}
	}
	got := hex.EncodeToString(digest.Sum(nil))
	if got != h.SHA256 {
		return v.Failure{Code: v.DigestMismatch}
	}
	if err := h.validate(time.Now()); err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(observed{pipeSchema, h.Nonce, h.Subject, n, got})
}

// Do not embed bytes.Buffer. Its ReaderFrom could bypass the size check.
type boundedWriter struct{ buf *bytes.Buffer }

func (w boundedWriter) Write(b []byte) (int, error) {
	if len(b) > maxMessage-w.buf.Len() {
		return 0, invalid
	}
	return w.buf.Write(b)
}

func (h header) receipt(raw []byte, now time.Time) (*PipeReceipt, error) {
	if err := h.validate(now); err != nil {
		return nil, err
	}
	var r observed
	if len(raw) > maxMessage || safejson.Decode(raw, &r) != nil {
		return nil, invalid
	}
	if r.Schema != pipeSchema || !v.ValidDigest(r.Nonce) || !v.ValidDigest(r.Subject) || !v.ValidDigest(r.SHA256) || r.Bytes < 1 || r.Bytes > v.MaxFile {
		return nil, invalid
	}
	if r.Nonce != h.Nonce || r.Subject != h.Subject {
		return nil, v.Failure{Code: v.SessionStale}
	}
	if r.Bytes != h.Size {
		return nil, v.Failure{Code: v.SizeMismatch}
	}
	if r.SHA256 != h.SHA256 {
		return nil, v.Failure{Code: v.DigestMismatch}
	}
	return &PipeReceipt{Scope: "read_only_pipe", Size: r.Bytes, SHA256: r.SHA256}, nil
}

func pipeCheck(ctx context.Context, snap *trust.Verified, d v.Decision, current string, preview bool, reader io.Reader) (*PipeReceipt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if snap == nil || reader == nil || d.ValidUntil == nil || d.Subject.Asset == nil || d.Action != v.Discover || d.Status != v.Allow || d.Code != v.OK {
		return nil, invalid
	}
	now := time.Now()
	b, err := snap.Bound(d.Subject.Version, d.Subject.Target, now)
	if err != nil {
		return nil, err
	}
	if b.Asset != *d.Subject.Asset || b.Binding.ID != d.Subject.ID || b.Binding.Repo != d.Subject.Repo || b.Binding.Owner != "user" {
		return nil, mismatch
	}
	identity, err := json.Marshal(struct {
		Bound                            trust.BoundAsset
		Roles                            trust.History
		Engine, Policy, Catalog, Current string
		Preview                          bool
	}{b, snap.History(), d.EngineBuild, d.PolicyDigest, d.CatalogDigest, current, preview})
	if err != nil {
		return nil, err
	}
	deadline := now.Add(timeout)
	for _, limit := range []time.Time{*d.ValidUntil, snap.ValidUntil()} {
		if limit.Before(deadline) {
			deadline = limit
		}
	}
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	h := header{pipeSchema, hex.EncodeToString(nonce[:]), v.Digest(identity), deadline.UnixMilli(), b.Asset.Size, b.Asset.SHA256}
	if err := h.validate(now); err != nil {
		return nil, err
	}
	prefix, err := h.frame()
	if err != nil {
		return nil, err
	}
	return send(ctx, h, io.MultiReader(bytes.NewReader(prefix), reader))
}

func send(ctx context.Context, h header, body io.Reader) (*PipeReceipt, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithDeadline(ctx, time.UnixMilli(h.Until))
	defer cancel()
	var response bytes.Buffer
	cmd := exec.CommandContext(ctx, self, "__trial-read-pipe")
	cmd.Env = []string{}
	cmd.Stdin = body
	cmd.Stdout = boundedWriter{&response}
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, missing
	}
	return h.receipt(response.Bytes(), time.Now())
}
