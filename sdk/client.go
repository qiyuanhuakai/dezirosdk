package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Client's zero value uses the official site. A fallback must pin both the
// promoted commit and the exact approved catalog. Mutable branches are never used.
// Transport can supply the operating system's proxy settings.
type Client struct {
	Transport      http.RoundTripper
	RawFallback    bool
	FallbackCommit string
	FallbackSHA256 string
	// Optional full-file mirror. Nil uses GitHub. Errors do not silently switch providers.
	Mirror Mirror
	// A trusted host must explicitly select the native proof profile.
	NativePolicy *verify.NativePolicy
}

func allowed(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" {
		return false
	}
	switch u.Host {
	case "deziro.qiyuaner.moe", "raw.githubusercontent.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	return false
}
func (c Client) get(ctx context.Context, addr string, timeout time.Duration) (io.ReadCloser, error) {
	resp, _, err := c.request(ctx, addr, timeout, nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// Only an initial GitHub request may redirect to an approved attachment host.
// A continuation must use the exact in-memory URL of the previous response.
func (c Client) request(ctx context.Context, addr string, timeout time.Duration, part *continuation) (*http.Response, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", addr, nil)
	if err != nil || !allowed(req.URL) {
		return nil, "", ErrInvalid
	}
	if part != nil {
		req.Header.Set("Accept-Encoding", "identity")
		if part.offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", part.offset))
			req.Header.Set("If-Range", part.etag)
		}
	}
	final := addr
	hc := http.Client{Transport: c.Transport, Timeout: timeout, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if part != nil && part.offset > 0 || len(via) >= 5 || !allowed(r.URL) || !assetRedirect(via[0].URL, r.URL) {
			return ErrInvalid
		}
		r.Header.Del("Referer")
		final = r.URL.String()
		return nil
	}}
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
		if errors.Is(err, ErrInvalid) {
			return nil, "", ErrInvalid
		}
		return nil, "", ErrUnavailable
	}
	expected := http.StatusOK
	if part != nil && part.offset > 0 {
		expected = http.StatusPartialContent
	}
	if resp.StatusCode != expected {
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, "", verify.Failure{Code: verify.RateLimited}
		}
		return nil, "", fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	return resp, final, nil
}
func assetRedirect(from, to *url.URL) bool {
	return from.Host == "github.com" && (to.Host == "release-assets.githubusercontent.com" || to.Host == "objects.githubusercontent.com")
}
func (c Client) Check(ctx context.Context, q Request) (*Offer, error) {
	o, _, err := c.CheckWithDecision(ctx, q)
	return o, err
}

// CheckWithDecision adds the precise reason for a no-change result without
// changing Check's 0.1 error behavior. No response bytes are trusted on error.
func (c Client) CheckWithDecision(ctx context.Context, q Request) (*Offer, verify.Decision, error) {
	b, err := c.catalog(ctx, q)
	if err != nil {
		p := verify.V1(q.ID, q.Key)
		d := verify.Decision{EngineBuild: verify.Build, Action: verify.Discover, Status: verify.Deny,
			Code: verify.CodeOf(err), PolicyDigest: p.Digest(), Subject: verify.Subject{ID: p.ID, Repo: p.Repo, Target: q.Target}}
		return nil, d, err
	}
	return Evaluate(ctx, b, q, time.Now())
}

func (c Client) catalog(ctx context.Context, q Request) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := q.validate(); err != nil {
		return nil, err
	}
	tail := "/updates/v1/" + q.ID + ".json"
	body, err := c.get(ctx, "https://deziro.qiyuaner.moe"+tail, 12*time.Second)
	fallback := false
	if errors.Is(err, ErrUnavailable) && c.RawFallback && ctx.Err() == nil {
		commit, decodeErr := hex.DecodeString(c.FallbackCommit)
		if decodeErr != nil || len(commit) != 20 || !verify.ValidDigest(c.FallbackSHA256) {
			return nil, err
		}
		fallback = true
		body, err = c.get(ctx, "https://raw.githubusercontent.com/qiyuanhuakai/deziro/"+c.FallbackCommit+tail, 12*time.Second)
	}
	if err != nil {
		return nil, err
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, Limit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrUnavailable
	}
	if fallback && verify.Digest(b) != c.FallbackSHA256 {
		return nil, verify.Failure{Code: verify.CatalogConflict}
	}
	return b, nil
}
func (c Client) fetch(ctx context.Context, o Offer, w io.Writer) error {
	return c.transfer(ctx, o, w, false)
}
func (c Client) transfer(ctx context.Context, o Offer, w io.Writer, resume bool) error {
	if o.r.Validate() != nil || o.r.Targets[o.target] != o.a {
		return ErrInvalid
	}
	if !time.Now().Before(o.r.Expires) {
		return ErrExpired
	}
	mirror := c.Mirror != nil && !strings.HasSuffix(o.target, "-mygo")
	resume = resume && !mirror && !strings.HasSuffix(o.target, "-mygo")
	h := sha256.New()
	sink := &trackedWriter{w: w}
	var part continuation
	if resume {
		// A retry does not buy more time, disk space, or trust.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		part.addr = o.URL()
	}
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !time.Now().Before(o.r.Expires) {
			return ErrExpired
		}
		var body io.ReadCloser
		var err error
		switch {
		case mirror:
			body, err = c.Mirror.Open(ctx, o)
		case resume:
			body, err = part.open(ctx, c, o.a.Size)
		default:
			body, err = c.get(ctx, o.URL(), 15*time.Minute)
		}
		if err != nil {
			return err
		}
		remaining := o.a.Size - part.offset
		n, err := copyPart(ctx, body, io.MultiWriter(sink, h), remaining)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if sink.err != nil {
			return verify.Failure{Code: verify.StorageError}
		}
		if resume && n > 0 && n < remaining && part.etag != "" && attempt < maxContinuations {
			part.offset += n
			continue
		}
		if err != nil {
			if mirror {
				return ErrMirror
			}
			return ErrUnavailable
		}
		if n != remaining {
			return verify.Failure{Code: verify.SizeMismatch}
		}
		break
	}
	approved, _ := hex.DecodeString(o.a.SHA256)
	if subtle.ConstantTimeCompare(h.Sum(nil), approved) != 1 {
		return verify.Failure{Code: verify.DigestMismatch}
	}
	if !time.Now().Before(o.r.Expires) {
		return ErrExpired
	}
	return ctx.Err()
}

// Distinguish local write failures from an interrupted network transfer.
type trackedWriter struct {
	w   io.Writer
	err error
}

func (w *trackedWriter) Write(b []byte) (int, error) {
	n, err := w.w.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	w.err = err
	return n, err
}

// NativeSource implements mygo.UpdateSource without importing a renderer.
// Create one per check. MyGo still verifies archive and delta signatures.
type NativeSource struct {
	Client Client
	Offer  Offer
}

func (s NativeSource) Manifest(ctx context.Context, preview bool) (io.ReadCloser, error) {
	o := s.Offer
	if !strings.HasSuffix(o.target, "-mygo") || o.a.Size > Limit || (!preview && strings.Contains(o.Version(), "-")) {
		return nil, ErrInvalid
	}
	if o.native == nil {
		return nil, ErrInvalid
	}
	generation := o.native.begin()
	p := s.Client.NativePolicy
	if p == nil || p.ID != o.r.ID || p.Validate() != nil {
		return nil, verify.Failure{Code: verify.ProofMissing}
	}
	var b bytes.Buffer
	if err := s.Client.fetch(ctx, o, &b); err != nil {
		return nil, err
	}
	m, err := p.ParseManifest(b.Bytes(), o.Version(), strings.TrimSuffix(o.target, "-mygo"))
	if err != nil {
		return nil, err
	}
	if err := o.native.bind(generation, m, p); err != nil {
		return nil, err
	}
	return io.NopCloser(&b), nil
}
func (s NativeSource) Open(ctx context.Context, addr string) (io.ReadCloser, error) {
	if !strings.HasSuffix(s.Offer.target, "-mygo") || s.Offer.native == nil || !time.Now().Before(s.Offer.r.Expires) {
		return nil, ErrInvalid
	}
	size := s.Offer.native.length(addr, s.Client.NativePolicy)
	if size <= 0 {
		return nil, ErrInvalid
	}
	body, err := s.Client.get(ctx, addr, 15*time.Minute)
	if err != nil {
		return nil, err
	}
	return boundedArchive{io.LimitReader(body, size+1), body}, nil
}
