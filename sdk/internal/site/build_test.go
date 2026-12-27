package site

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const platform = "windows-amd64-portable"
const canvas = "dezirocanvas"

var now = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

func product(id, state string) Product {
	return Product{ID: id, Name: id, Repo: v.Owner + id, State: state, Policy: "portable-v1", Targets: []string{platform}}
}
func write(t *testing.T, name string, value any) []byte {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, b, 0600); err != nil {
		t.Fatal(err)
	}
	return b
}
func setup(t *testing.T, ps ...Product) (Options, ed25519.PrivateKey) {
	t.Helper()
	dir := t.TempDir()
	key, sk, _ := ed25519.GenerateKey(nil)
	keys := map[string]string{}
	for _, p := range ps {
		keys[p.ID] = base64.StdEncoding.EncodeToString(key)
	}
	write(t, filepath.Join(dir, "update-products.json"), Registry{Schema: 1, Products: ps})
	write(t, filepath.Join(dir, "update-keys.json"), keys)
	return Options{Root: dir, Out: filepath.Join(dir, "_site"), Profile: "ci", Now: now}, sk
}
func file(root, id string) string { return filepath.Join(root, "updates", "v1", id+".json") }
func feed(t *testing.T, dir string, sk ed25519.PrivateKey, id string, exp time.Time) []byte {
	t.Helper()
	r := v.Release{Schema: 1, ID: id, Version: "v1.2.0", Expires: exp, Targets: map[string]v.Asset{platform: {Name: "ok.zip", Size: 1, SHA256: v.Digest([]byte("x"))}}}
	e, err := v.Sign(r, sk)
	if err != nil {
		t.Fatal(err)
	}
	return write(t, file(dir, id), v.Catalog{e})
}
func build(t *testing.T, o Options, status v.Status, code v.Code) Report {
	t.Helper()
	r, err := Build(context.Background(), o)
	if err != nil || r.Status != status || r.Code != code {
		t.Fatalf("want %s/%s, got %+v, %v", status, code, r, err)
	}
	return r
}

func TestR06MissingActivation(t *testing.T) {
	for _, state := range []string{"pending", "paused", "retired", "active"} {
		o, _ := setup(t, product(canvas, state))
		if state == "active" {
			build(t, o, v.Deny, v.SourceUnavailable)
		} else {
			build(t, o, v.Allow, v.OK)
		}
		if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
			t.Fatal("unexpected empty output")
		}
	}
}
func TestR02RetainOnlyValidPrevious(t *testing.T) {
	o, key := setup(t, product(canvas, "active"), product("deziromenu", "active"))
	feed(t, o.Root, key, canvas, now)
	menu := feed(t, o.Root, key, "deziromenu", now.Add(2*time.Hour))
	build(t, o, v.Deny, v.Expired)
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal("partial tree")
	}
	o.Previous = t.TempDir()
	feed(t, o.Previous, key, canvas, now.Add(-time.Hour))
	build(t, o, v.Deny, v.Expired)
	prev := feed(t, o.Previous, key, canvas, now.Add(time.Hour))
	report := build(t, o, v.Allow, v.OK)
	if report.Approved != 2 || report.Retained != 1 || report.Products[0].Rejected.Code != v.Expired {
		t.Fatal(report)
	}
	for id, want := range map[string][]byte{canvas: prev, "deziromenu": menu} {
		got, err := os.ReadFile(file(o.Out, id))
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(id, err)
		}
	}
	if _, err := Build(context.Background(), o); err == nil {
		t.Fatal("existing output accepted")
	}
}
func TestRegistryAndReleaseGate(t *testing.T) {
	o, key := setup(t, product(canvas, "active"))
	feed(t, o.Root, key, canvas, now.Add(time.Hour))
	o.Profile = "release"
	build(t, o, v.Pending, v.ProofMissing)
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal("release output on missing evidence")
	}
	write(t, file(o.Root, "unknown"), []string{})
	if _, err := Build(context.Background(), o); err == nil {
		t.Fatal("stray file accepted")
	}
	for _, state := range []string{"typo", "active"} {
		p := product(canvas, state)
		if state == "active" {
			p.Repo = "other/other"
		}
		test, _ := setup(t, p)
		if _, err := Build(context.Background(), test); err == nil {
			t.Fatal("invalid registration accepted")
		}
	}
}

func TestNoEmptyPromotion(t *testing.T) {
	o, _ := setup(t, product(canvas, "pending"))
	o.Profile = "release"
	report := build(t, o, v.Pending, v.NoTarget)
	if report.Active != 0 || report.Approved != 0 || len(report.Missing) != 1 || report.Missing[0] != "active_product" {
		t.Fatal(report)
	}
	if _, err := os.Stat(o.Out); !os.IsNotExist(err) {
		t.Fatal("empty release staged")
	}
}

func TestProfileChangesPolicy(t *testing.T) {
	p := product(canvas, "pending")
	o, _ := setup(t, p)
	a := build(t, o, v.Allow, v.OK)
	p.Policy = "discovery-v1"
	write(t, filepath.Join(o.Root, "update-products.json"), Registry{Schema: 1, Products: []Product{p}})
	b := build(t, o, v.Allow, v.OK)
	if a.Products[0].PolicyDigest == b.Products[0].PolicyDigest {
		t.Fatal("profile was not part of policy identity")
	}
	p.Policy = "mygo-v1"
	write(t, filepath.Join(o.Root, "update-products.json"), Registry{Schema: 1, Products: []Product{p}})
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("bad matrix passed registration")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPublicAttachments(t *testing.T) {
	body := `{"tag_name":"v1.2.0","draft":false,"prerelease":false,"published_at":"2026-12-25T00:00:00Z","assets":[{"name":"ok.zip","state":"uploaded","size":1,"digest":"sha256:` + v.Digest([]byte("x")) + `"}]}`
	for _, tc := range []struct {
		before, after string
		http          int
		want          v.Code
	}{
		{"", "", 200, v.OK},
		{"sha256:", "sha512:", 200, v.DigestMismatch},
		{`"size":1`, `"size":2`, 200, v.SizeMismatch},
		{"ok.zip", "other.zip", 200, v.ProofMissing},
		{"uploaded", "new", 200, v.InvalidSchema},
		{"v1.2.0", "v1.2.1", 200, v.InvalidSchema},
		{"", "", 429, v.RateLimited}, {"", "", 302, v.SourceUnavailable},
	} {
		o, k := setup(t, product(canvas, "active"))
		feed(t, o.Root, k, canvas, now.Add(time.Hour))
		o.CheckReleases = true
		o.Remote = GitHub{Token: "test-token", Transport: transport(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != "https://api.github.com/repos/qiyuanhuakai/dezirocanvas/releases/tags/v1.2.0" || req.Header.Get("Authorization") != "Bearer test-token" {
				return nil, fmt.Errorf("wrong API call")
			}
			return &http.Response{StatusCode: tc.http, Body: io.NopCloser(strings.NewReader(strings.Replace(body, tc.before, tc.after, 1))), Header: http.Header{}}, nil
		})}
		want := v.Deny
		if tc.want == v.OK {
			want = v.Allow
		} else if tc.http != 200 {
			want = v.Pending
		}
		build(t, o, want, tc.want)
	}
}
