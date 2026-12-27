package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const id = "dezirocanvas"
const target = "windows-amd64-portable"
const data = "sample package"

func makeAsset(filename, body string) Asset {
	return Asset{Name: filename, Size: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(body)))}
}
func fixture(t *testing.T) (Request, ed25519.PrivateKey) {
	t.Helper()
	pk, sk, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return Request{id, "0.1.0", target, false, pk}, sk
}
func encode(t *testing.T, k ed25519.PrivateKey, rs ...Release) []byte {
	t.Helper()
	var list Catalog
	for _, r := range rs {
		e, err := Sign(r, k)
		if err != nil {
			t.Fatal(err)
		}
		list = append(list, e)
	}
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func release(v string) Release {
	return Release{Schema: 1, ID: id, Version: v, Expires: time.Now().Add(time.Hour), Targets: map[string]Asset{target: makeAsset("app.zip", data)}}
}
func TestPolicy(t *testing.T) {
	q, k := fixture(t)
	now := time.Now()
	b := encode(t, k, release("v0.2.0-beta.10"), release("v0.2.0-beta.9"), release("v0.1.1"))
	for _, tt := range []struct {
		cur  string
		pre  bool
		want string
	}{
		{"0.1.0", false, "v0.1.1"}, {"0.1.1", true, "v0.2.0-beta.10"}, {"0.2.0-rc.1", false, ""}, {"v0.2.0", true, ""}, {"0.1.1", false, ""},
	} {
		q.Current = tt.cur
		q.Preview = tt.pre
		o, err := Select(b, q, now)
		if err != nil {
			t.Fatal(err)
		}
		if (o == nil) != (tt.want == "") || o != nil && o.Version() != tt.want {
			t.Fatalf("case %+v got %v", tt, o)
		}
	}
	q.Preview = true
	q.Current = "0.2.0-rc.2"
	o, err := Select(encode(t, k, release("v0.2.0"), release("v0.2.0-rc.3")), q, now)
	if err != nil || o == nil || o.Version() != "v0.2.0" {
		t.Fatal(o, err)
	}
}
func TestRefusals(t *testing.T) {
	q, k := fixture(t)
	r := release("v0.2.0")
	now := time.Now()
	check := func(b []byte, want error) {
		t.Helper()
		if o, err := Select(b, q, now); o != nil || !errors.Is(err, want) {
			t.Fatal(o, err, want)
		}
	}
	b := encode(t, k, r)
	check(encode(t, k, r, r), ErrInvalid)
	check(encode(t, k, release("v0.2.1-alpha.1")), ErrNoTarget)
	check(make([]byte, Limit+1), ErrInvalid)
	q.ID = "dezirclip"
	check(b, ErrInvalid)
	q.ID = id
	q.Target = "windows-arm64-portable"
	check(b, ErrNoTarget)
	q.Target = "windows-amd64-setup"
	check(b, ErrNoTarget)
	q.Target = target
	r.Expires = now
	check(encode(t, k, r), ErrExpired)
	r.Targets[target] = makeAsset("../evil", data)
	if _, err := Sign(r, k); err == nil {
		t.Fatal("path traversal")
	}
	q.Key[0] ^= 1
	check(b, ErrInvalid)
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(code int, b string) (*http.Response, error) {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(b)), Header: http.Header{}}, nil
}
func TestDownload(t *testing.T) {
	q, k := fixture(t)
	b := encode(t, k, release("v0.1.1"))
	cache := t.TempDir()
	body := data
	const commit = "1234567890123456789012345678901234567890"
	c := Client{RawFallback: true, FallbackCommit: commit, FallbackSHA256: fmt.Sprintf("%x", sha256.Sum256(b)), Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		switch r.URL.String() {
		case "https://deziro.qiyuaner.moe/updates/v1/dezirocanvas.json":
			return reply(503, "")
		case "https://raw.githubusercontent.com/qiyuanhuakai/deziro/" + commit + "/updates/v1/dezirocanvas.json":
			return reply(200, string(b))
		case "https://github.com/qiyuanhuakai/dezirocanvas/releases/download/v0.1.1/app.zip":
			return reply(200, body)
		default:
			t.Fatal(r.URL)
			return nil, ErrInvalid
		}
	})}
	ctx := context.Background()
	o, err := c.Check(ctx, q)
	if err != nil || o == nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "tamper package", data + "X", strings.ToUpper(data)} {
		body = bad
		if _, err = c.Stage(ctx, *o, cache); !errors.Is(err, ErrIntegrity) {
			t.Fatal(err)
		}
		if entries, e := os.ReadDir(cache); e != nil || len(entries) != 0 {
			t.Fatal(entries, e)
		}
	}
	body = data
	path, err := c.Stage(ctx, *o, cache)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil || string(saved) != data {
		t.Fatal(err)
	}
}
func TestNoInsecureFallback(t *testing.T) {
	q, _ := fixture(t)
	for _, redirect := range []string{"", "http://github.com/some", "https://evil.example/"} {
		n := 0
		c := Client{RawFallback: true, Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			n++
			if redirect == "" {
				return reply(200, "garbage")
			}
			resp, _ := reply(302, "")
			resp.Header.Set("Location", redirect)
			return resp, nil
		})}
		if _, err := c.Check(context.Background(), q); !errors.Is(err, ErrInvalid) || n != 1 {
			t.Fatal(err, n)
		}
	}
}
func TestNative(t *testing.T) {
	q, k := fixture(t)
	q.Target = "windows-amd64-mygo"
	r := release("v1.0.0")
	u := "https://github.com/qiyuanhuakai/dezirocanvas/releases/download/v1.0.0/app.tar.gz"
	digest := sha256.Sum256([]byte("test data"))
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(k, digest[:]))
	m := `{"version":"1.0.0","url":"` + u + `","size":9,"signature":"` + sig + `"}`
	r.Targets[q.Target] = makeAsset("update-windows-amd64.json", m)
	o, err := Select(encode(t, k, r), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p := &verify.NativePolicy{ID: id, Profile: "mygo-v1", ArchiveKey: q.Key}
	src := NativeSource{Client{NativePolicy: p, Transport: roundTrip(func(r *http.Request) (*http.Response, error) { return reply(200, m) })}, *o}
	ctx := context.Background()
	if _, err := src.Open(ctx, u); err == nil {
		t.Fatal("opened before manifest")
	}
	if _, err := (NativeSource{Offer: *o}).Manifest(ctx, false); verify.CodeOf(err) != verify.ProofMissing {
		t.Fatal("unconfigured native profile", err)
	}
	body, err := src.Manifest(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer body.Close()
	if _, err = src.Open(ctx, "https://other.example/file"); err == nil {
		t.Fatal("external origin")
	}
	if _, err = src.Open(ctx, u+".other"); err == nil {
		t.Fatal("undeclared same-repo asset")
	}
	stream, err := src.Open(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
	if _, err = p.ParseManifest([]byte(strings.Replace(m, "1.0.0", "1.0.1", 1)), o.Version(), "windows-amd64"); err == nil {
		t.Fatal("wrong version")
	}
}
func TestCancel(t *testing.T) {
	q, k := fixture(t)
	o, err := Select(encode(t, k, release("v1.0.0")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := Client{Transport: roundTrip(func(req *http.Request) (*http.Response, error) {
		cancel()
		return nil, context.Canceled
	})}
	cache := t.TempDir()
	if _, err := c.Stage(ctx, *o, cache); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if contents, err := os.ReadDir(cache); err != nil || len(contents) != 0 {
		t.Fatal(contents, err)
	}
}

func TestMirrorChyan(t *testing.T) {
	q, k := fixture(t)
	o, err := Select(encode(t, k, release("v0.1.1")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, kind, host, bytes string
		want                       error
	}{
		{"0.1.1", "full", "mirror.example", data, nil},
		{"0.1.2", "full", "mirror.example", data, ErrMirror},
		{"0.1.1", "incremental", "mirror.example", data, ErrMirror},
		{"0.1.1", "full", "unknown.example", data, ErrMirror},
		{"0.1.1", "full", "mirror.example", data + "!", ErrIntegrity},
	} {
		mirror := MirrorChyan{RID: "Example", Target: target, Channel: "stable", OS: "win", CDNHosts: []string{"mirror.example"},
			GetCDK: func(context.Context) (string, error) { return "fake & +", nil },
			Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "mirrorchyan.com" {
					if r.URL.Query().Get("cdk") != "fake & +" || r.URL.Query().Has("arch") || r.URL.Query().Get("os") != "win" {
						t.Fatal("wrong request fields")
					}
					return reply(200, fmt.Sprintf(`{"code":0,"data":{"version_name":"%s","update_type":"%s","url":"https://%s/file"}}`, tc.version, tc.kind, tc.host))
				}
				if r.URL.Host != "mirror.example" || r.URL.Query().Has("cdk") || r.Referer() != "" {
					t.Fatal("unexpected request")
				}
				return reply(200, tc.bytes)
			})}
		c := Client{Mirror: mirror}
		_, err = c.Stage(context.Background(), *o, t.TempDir())
		if !errors.Is(err, tc.want) {
			t.Fatal(err, tc.want)
		}
	}
}
