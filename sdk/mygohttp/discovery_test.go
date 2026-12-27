package mygohttp_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/mygohttp"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const base = "https://github.com/qiyuanhuakai/dezirotransito/releases/"
const filename = "update-windows-amd64.json"
const stable = base + "latest/download/" + filename
const tag = base + "download/v0.4.10/" + filename
const cdn = "https://release-assets.githubusercontent.com/opaque?query=1"

func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, ContentLength: -1, Body: io.NopCloser(strings.NewReader(body))}
}

func manifest(version, platform string) string {
	url := base + "download/v" + version + "/dezirotransito-" + version + "-" + platform + ".mygo-update"
	return fmt.Sprintf(`{"version":%q,"notes":"原始说明","signature":%q,"size":14,"url":%q}`, version, base64.StdEncoding.EncodeToString(make([]byte, 64)), url)
}

func config() mygohttp.Config {
	return mygohttp.Config{Policy: v.NativePolicy{ID: "dezirotransito", Profile: "mygo-v1", ArchiveKey: make([]byte, ed25519.PublicKeySize)}, Platform: "windows-amd64"}
}

func fetch(t *testing.T, c mygohttp.Config, urls []string, body string) (string, error) {
	t.Helper()
	calls := 0
	rt, err := mygohttp.Discovery(roundTrip(func(r *http.Request) (*http.Response, error) {
		if calls == len(urls) || r.URL.String() != urls[calls] {
			t.Fatalf("unexpected hop %s", r.URL)
		}
		calls++
		if calls == len(urls) {
			return response(200, body), nil
		}
		res := response(302, "")
		res.Header.Set("Location", urls[calls])
		return res, nil
	}), c)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: rt}
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, urls[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	if err == nil && calls != len(urls) {
		t.Fatal(calls)
	}
	return string(got), err
}

func TestPreservesNativeBytes(t *testing.T) {
	raw := manifest("0.4.10", "windows-amd64")
	for _, chain := range [][]string{{stable}, {tag}, {stable, tag, cdn}, {tag, cdn}, {stable, cdn}} {
		if got, err := fetch(t, config(), chain, raw); err != nil || got != raw {
			t.Fatal(chain, got, err)
		}
	}
	c := config()
	c.Preview = true
	version := "0.4.11-rc10"
	preview := manifest(version, c.Platform)
	if got, err := fetch(t, c, []string{base + "download/v" + version + "/" + filename, cdn}, preview); err != nil || got != preview {
		t.Fatal(got, err)
	}
	if got, err := fetch(t, c, []string{"https://api.github.com/repos/qiyuanhuakai/dezirotransito/releases?per_page=100&page=1"}, "[]"); err != nil || got != "[]" {
		t.Fatal(got, err)
	}
	c.Platform = "darwin-arm64"
	c.AllowUniversal = true
	raw = manifest("0.4.10", "darwin-universal")
	if got, err := fetch(t, c, []string{base + "latest/download/update-darwin-universal.json"}, raw); err != nil || got != raw {
		t.Fatal(got, err)
	}
}

func TestRejectsBeforeReturningAnyBytes(t *testing.T) {
	c := config()
	raw := manifest("0.4.10", c.Platform)
	for _, bad := range []string{
		manifest("0.4.11", c.Platform), manifest("0.4.10", "windows-arm64"),
		strings.Replace(raw, ".mygo-update", ".exe", 1), strings.Replace(raw, "qiyuanhuakai", "someone", 1),
		strings.Replace(raw, "signature", "Signature", 1), strings.Replace(raw, `"size":14`, `"size":15,"size":14`, 1),
		strings.Replace(raw, `"size":14`, `"size":0`, 1), strings.Replace(raw, `"size":14`, `"size":14,"previous":[{}]`, 1),
		raw + "{}", strings.Repeat(" ", v.Limit+1),
	} {
		if got, err := fetch(t, c, []string{stable, tag, cdn}, bad); err == nil || len(got) != 0 {
			t.Fatal(got, err)
		}
	}
	for _, chain := range [][]string{
		{cdn}, {strings.Replace(stable, "https:", "http:", 1)}, {stable + "?mirror=1"},
		{stable, "https://example.org/update.json"}, {stable, tag, strings.Replace(tag, "v0.4.10", "v0.4.11", 1)},
		{stable, strings.Replace(tag, "amd64", "arm64", 1)}, {stable, strings.Replace(tag, "v0.4.10", "v0.4.10-rc.2", 1)},
		{stable, tag, cdn, cdn, cdn, cdn, cdn},
	} {
		if got, err := fetch(t, c, chain, raw); err == nil || len(got) != 0 {
			t.Fatal(chain, err)
		}
	}
	if got, err := fetch(t, c, []string{stable}, manifest("0.4.11-rc.1", c.Platform)); err == nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestHostRetainsRedirectAndCancellationPolicy(t *testing.T) {
	requests := 0
	rt, err := mygohttp.Discovery(roundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		res := response(302, "")
		res.Header.Set("Location", cdn)
		return res, nil
	}), config())
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(stable)
	if err != nil || resp.StatusCode != 302 || requests != 1 {
		t.Fatal(resp, err)
	}
	resp.Body.Close()
	for _, name := range []string{"Authorization", "Cookie", "Range"} {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, stable, nil)
		r.Header.Set(name, "test")
		if _, err := rt.RoundTrip(r); err == nil || requests != 1 {
			t.Fatal(name, err)
		}
	}
	c := config()
	c.Policy.ArchiveKey = nil
	if _, err := mygohttp.Discovery(rt, c); err == nil {
		t.Fatal("missing key accepted")
	}
}
