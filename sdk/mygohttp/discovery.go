// Package mygohttp validates the manifest stream already requested by MyGo.
// It does not start a second updater or download the archive. In particular
// a mygo-v1 manifest without a digest is NOT a signature over the metadata.
// MyGo still has to verify the archive signature before any installation.
package mygohttp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/mod/semver"
)

// Config describes a GitHub MyGo feed with conventional file names, full
// archives only and no delta or rollback links. The application pins the key.
type Config struct {
	Policy   verify.NativePolicy
	Platform string
	Preview  bool
	// A macOS universal build can run under either CPU architecture.
	AllowUniversal bool
}

type transport struct {
	base http.RoundTripper
	cfg  Config
}

// Discovery is a check-only transport. Use it for MyGo's Check and for Linux
// package discovery. Restore the host's ordinary transport for the installer.
// The outer client retains its existing redirect, deadline and cancellation
// policies. The transport requires requests without cookies or credentials.
func Discovery(base http.RoundTripper, c Config) (http.RoundTripper, error) {
	if base == nil || c.Policy.Validate() != nil || c.Policy.Profile != "mygo-v1" ||
		!verify.ValidTarget(c.Platform+"-mygo") && c.Platform != "darwin-universal" ||
		c.AllowUniversal && !strings.HasPrefix(c.Platform, "darwin-") {
		return nil, verify.Failure{Code: verify.ConfigError}
	}
	c.Policy.ArchiveKey = slices.Clone(c.Policy.ArchiveKey)
	return &transport{base: base, cfg: c}, nil
}

func (t *transport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

type route struct {
	owner         *transport
	list          bool
	platform, tag string
	hops          int
}
type priorRoute struct{}

var mismatch = verify.Failure{Code: verify.TargetMismatch}

func (t *transport) route(r *http.Request) (route, error) {
	var prev route
	u := r.URL
	if r.Method != http.MethodGet || u == nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" ||
		r.Host != "" && r.Host != u.Host || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Range") != "" {
		return route{}, mismatch
	}
	if r.Response != nil {
		if r.Response.Request == nil {
			return route{}, mismatch
		}
		prev, _ = r.Response.Request.Context().Value(priorRoute{}).(route)
		if prev.owner != t || prev.list || prev.hops >= 5 {
			return route{}, mismatch
		}
		prev.hops++
		// The CDN has no product or version in the URL. It is accepted only
		// as a redirect of a previously bound manifest in this same chain.
		switch u.Host {
		case "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return prev, nil
		}
	}
	repo := verify.Owner + t.cfg.Policy.ID
	if r.Response == nil && t.cfg.Preview && u.Host == "api.github.com" && u.EscapedPath() == "/repos/"+repo+"/releases" {
		q, err := url.ParseQuery(u.RawQuery)
		page, e := strconv.Atoi(q.Get("page"))
		if err == nil && e == nil && page >= 1 && len(q) == 2 && len(q["page"]) == 1 && len(q["per_page"]) == 1 && q.Get("per_page") == "100" {
			return route{owner: t, list: true}, nil
		}
		return route{}, mismatch
	}
	path, ok := strings.CutPrefix(u.EscapedPath(), "/"+repo+"/releases/")
	if !ok || u.Host != "github.com" || u.RawQuery != "" || u.ForceQuery {
		return route{}, mismatch
	}
	parts := strings.Split(path, "/")
	if len(parts) != 3 {
		return route{}, mismatch
	}
	p := t.cfg.Platform
	if t.cfg.AllowUniversal && parts[2] == "update-darwin-universal.json" {
		p = "darwin-universal"
	}
	if parts[2] != "update-"+p+".json" || prev.platform != "" && p != prev.platform {
		return route{}, mismatch
	}
	tag := ""
	switch {
	case parts[0] == "latest" && parts[1] == "download" && r.Response == nil:
	case parts[0] == "download" && verify.ValidTag(parts[1]):
		tag = parts[1]
		if prev.tag != "" && prev.tag != tag || !t.cfg.Preview && semver.Prerelease(tag) != "" {
			return route{}, mismatch
		}
	default:
		return route{}, mismatch
	}
	return route{owner: t, platform: p, tag: tag, hops: prev.hops}, nil
}

func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	route, err := t.route(r)
	if err != nil {
		return nil, err
	}
	resp, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	// A host transport may itself have requested a GitHub asset API URL.
	// Bind the next redirect to the original request, never to that URL.
	resp.Request = r.WithContext(context.WithValue(r.Context(), priorRoute{}, route))
	if resp.StatusCode == http.StatusOK && !route.list {
		resp.Body = &checkedBody{ReadCloser: resp.Body, route: route, length: resp.ContentLength}
	}
	return resp, nil
}

// Read the bounded response once on first access. MyGo applies its normal
// body timeouts and sees either the original bytes verbatim or a read error.
type checkedBody struct {
	io.ReadCloser
	route    route
	length   int64
	verified *bytes.Reader
	err      error
}

func (b *checkedBody) Read(p []byte) (int, error) {
	if b.verified == nil && b.err == nil {
		b.err = b.load()
	}
	if b.err != nil {
		return 0, b.err
	}
	return b.verified.Read(p)
}

func (b *checkedBody) load() error {
	if b.length > verify.Limit {
		return verify.Failure{Code: verify.SizeMismatch}
	}
	raw, err := io.ReadAll(io.LimitReader(b.ReadCloser, verify.Limit+1))
	if err != nil {
		return err
	}
	if len(raw) > verify.Limit || b.length > 0 && int64(len(raw)) != b.length {
		return verify.Failure{Code: verify.SizeMismatch}
	}
	var info struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &info) != nil {
		return verify.Failure{Code: verify.InvalidSchema}
	}
	tag := "v" + info.Version
	route := b.route
	cfg := route.owner.cfg
	if route.tag != "" && tag != route.tag || (!cfg.Preview || route.tag == "") && semver.Prerelease(tag) != "" {
		return mismatch
	}
	m, err := cfg.Policy.ParseManifest(raw, tag, route.platform)
	if err != nil {
		return err
	}
	id := cfg.Policy.ID
	want := "https://github.com/" + verify.Owner + id + "/releases/download/" + tag + "/" + id + "-" + m.Version + "-" + route.platform + ".mygo-update"
	if m.URL != want || len(m.Deltas) != 0 || len(m.Previous) != 0 {
		return mismatch
	}
	b.verified = bytes.NewReader(raw)
	return nil
}
