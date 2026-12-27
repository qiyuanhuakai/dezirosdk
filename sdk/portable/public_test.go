package portable_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/portable"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const publicRelease = `{"tag_name":"v0.10.0","html_url":"https://github.com/qiyuanhuakai/dezirocanvas/releases/tag/v0.10.0","published_at":"2026-02-01T00:00:00Z","draft":false,"prerelease":false,"unused":{"label":null},"assets":[{"browser_download_url":"https://untrusted.invalid/bin"}]}`

func TestPublicReleasePageOnExhaustedQuota(t *testing.T) {
	const base = "https://github.com/qiyuanhuakai/dezirocanvas/releases/"
	for _, location := range []string{base + "tag/v1.0.0", base + "tag/v1.0.0-rc.1", base + "tag/v1.0.0?x", base + "download/v1.0.0", base + "tag/v1.0.0%2f", "https://example.org/releases/tag/v1.0.0", ""} {
		calls := 0
		rt := transport(func(req *http.Request) (*http.Response, error) {
			calls++
			switch calls {
			case 1:
				h := http.Header{}
				h.Set("X-RateLimit-Remaining", "0")
				return &http.Response{StatusCode: 403, Header: h, Body: http.NoBody}, nil
			case 2:
				if req.URL.String() != base+"latest" {
					t.Fatal(req.URL)
				}
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {location}}, Body: http.NoBody}, nil
			default:
				t.Fatal("followed redirect")
				return nil, nil
			}
		})
		n, err := portable.PublicLatest(t.Context(), rt, "dezirocanvas", "0.1.0")
		if calls != 2 {
			t.Fatal(calls)
		}
		if location == base+"tag/v1.0.0" {
			if err != nil || !n.Newer || n.ReleasePage != location {
				t.Fatal(err, n)
			}
		} else if err == nil || n.ReleasePage != "" {
			t.Fatal(location, n, err)
		}
	}
}

func TestPublicLatest(t *testing.T) {
	for version, newer := range map[string]bool{"0.9.0": true, "v0.10.0-rc.1": true, "0.10.0": false, "v1.0.0": false} {
		rt := transport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.URL.String() != "https://api.github.com/repos/qiyuanhuakai/dezirocanvas/releases/latest" || req.Header.Get("Authorization") != "" {
				t.Fatal(req)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(publicRelease))}, nil
		})
		n, err := portable.PublicLatest(t.Context(), rt, "dezirocanvas", version)
		if err != nil || n.Newer != newer || n.Tag != "v0.10.0" || n.ReleasePage != "https://github.com/qiyuanhuakai/dezirocanvas/releases/tag/v0.10.0" {
			t.Fatal(n, err)
		}
	}
}

func TestPublicLatestRejectsUnusableMetadata(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		code   v.Code
	}{
		{200, strings.Replace(publicRelease, "qiyuanhuakai", "elsewhere", 1), v.InvalidSchema},
		{200, strings.Replace(publicRelease, "false", "true", 1), v.InvalidSchema},
		{200, strings.Replace(publicRelease, "false", "null", 1), v.InvalidSchema},
		{200, strings.Replace(publicRelease, "tag_name", "TAG_NAME", 1), v.InvalidSchema},
		{200, strings.ReplaceAll(publicRelease, "v0.10.0", "v0.10.0-rc.1"), v.InvalidSchema},
		{200, strings.Replace(publicRelease, `"draft":false`, `"draft":true,"draft":false`, 1), v.InvalidSchema},
		{200, publicRelease + "{}", v.InvalidSchema},
		{200, strings.Repeat(" ", v.Limit+1), v.SizeMismatch},
		{403, "", v.RateLimited}, {429, "", v.RateLimited}, {404, "", v.SourceUnavailable}, {302, publicRelease, v.SourceUnavailable},
	} {
		calls := 0
		rt := transport(func(req *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://evil.invalid/"}}, ContentLength: -1, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		n, err := portable.PublicLatest(t.Context(), rt, "dezirocanvas", "0.1.0")
		if v.CodeOf(err) != tc.code || n != (portable.PublicNotice{}) || calls != 1 {
			t.Fatal(tc.status, tc.code, n, err, calls)
		}
	}
	rt := transport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network access"); return nil, nil })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := portable.PublicLatest(ctx, rt, "dezirocanvas", "0.1.0"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, a := range [][2]string{{"../repo", "1.0.0"}, {"dezirocanvas", "1.0"}} {
		if _, err := portable.PublicLatest(t.Context(), rt, a[0], a[1]); v.CodeOf(err) != v.ConfigError {
			t.Fatal(err)
		}
	}
}
