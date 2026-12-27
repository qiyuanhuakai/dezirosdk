package trust

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type siteTransport struct {
	t       *testing.T
	files   map[string][]byte
	replies map[string]int
	paths   []string
}

func (m *siteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	m.t.Helper()
	path, ok := strings.CutPrefix(req.URL.String(), origin+testID+"/")
	if !ok || req.Method != "GET" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" || req.URL.RawQuery != "" {
		m.t.Fatalf("request escaped product repository: %s", req.URL)
	}
	m.paths = append(m.paths, path)
	b, ok := m.files[path]
	status := http.StatusOK
	if !ok {
		status = http.StatusNotFound
	}
	if override := m.replies[path]; override != 0 {
		status = override
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Location": []string{"https://deziro.qiyuaner.moe/updates/v1/" + testID + ".json"}}, ContentLength: int64(len(b)), Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func siteFixture(t *testing.T, b Bundle, version int64) *siteTransport {
	t.Helper()
	return &siteTransport{t: t, files: map[string][]byte{
		"timestamp.json":                           b.Timestamp,
		versioned(version, "snapshot.json"):        b.Snapshot,
		versioned(version, "targets.json"):         b.Targets,
		verify.Digest(b.Catalog) + ".catalog.json": b.Catalog,
	}, replies: map[string]int{}}
}

func TestRefreshSite(t *testing.T) {
	k := keys(t)
	c := config(t, k)
	b := makeBundle(t, k, [3]int64{8, 3, 3}, "data", "v1.0.0")
	m := siteFixture(t, b, 3)
	s, err := c.RefreshSite(t.Context(), m)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"roots/2.root.json", "timestamp.json", "3.snapshot.json", "3.targets.json", verify.Digest(b.Catalog) + ".catalog.json"}
	if !reflect.DeepEqual(m.paths, expected) {
		t.Fatal(m.paths)
	}
	d, err := s.Discover(t.Context(), "0.1.0", testTarget, false, time.Now())
	if err != nil || d.Status != verify.Allow || d.Subject.Version != "v1.0.0" {
		t.Fatal(d, err)
	}
	// A cached site and a locally materialized bundle share rollback history.
	reject(t, c, makeBundle(t, k, [3]int64{7, 2, 2}, "data", "v1.0.0"), now, verify.CatalogRollback)
	backup, _ := os.ReadFile(c.file())
	for _, tc := range []struct {
		name, path string
		status     int
		code       verify.Code
		calls      int
	}{
		{"redirect", "timestamp.json", 302, verify.SourceUnavailable, 2},
		{"missing", "3.snapshot.json", 404, verify.SourceUnavailable, 3},
		{"unavailable root", "roots/2.root.json", 503, verify.SourceUnavailable, 1},
		{"rate limited", "3.targets.json", 429, verify.RateLimited, 4},
		{"stale object", expected[4], 0, verify.DigestMismatch, 5},
		{"oversized role", "3.snapshot.json", 0, verify.SizeMismatch, 3},
		{"bad shape", "timestamp.json", 0, verify.InvalidSchema, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := siteFixture(t, b, 3)
			m.replies[tc.path] = tc.status
			switch tc.name {
			case "stale object":
				fake := bytes.Clone(b.Catalog)
				fake[3] ^= 1
				m.files[tc.path] = fake
			case "oversized role":
				m.files[tc.path] = append(bytes.Clone(b.Snapshot), ' ')
			case "bad shape":
				m.files[tc.path] = []byte(`{"signed":null,"signed":{}}`)
			}
			v, err := c.RefreshSite(t.Context(), m)
			if v != nil || verify.CodeOf(err) != tc.code || len(m.paths) != tc.calls {
				t.Fatal(err, m.paths)
			}
			stored, _ := os.ReadFile(c.file())
			if !bytes.Equal(stored, backup) {
				t.Fatal("accepted a partial site refresh")
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	before := len(m.paths)
	if _, err := c.RefreshSite(ctx, m); !errors.Is(err, context.Canceled) || len(m.paths) != before {
		t.Fatal(err, m.paths)
	}
}

func TestS06FirstContactRotation(t *testing.T) {
	a, b := keys(t), keys(t)
	b["feed"] = a["feed"]
	c := config(t, a)
	current := makeBundle(t, b, [3]int64{2, 2, 2}, "new", "v2.0.0")
	m := siteFixture(t, current, 2)
	m.files["roots/2.root.json"] = root(t, b, 2, a["root"])
	m.replies["timestamp.json"] = 503
	if _, err := c.RefreshSite(t.Context(), m); verify.CodeOf(err) != verify.SourceUnavailable {
		t.Fatal(err)
	}
	prev, err := c.load()
	if err != nil || prev.History.Root.Version != 2 || prev.History.Snapshot.Version != 0 {
		t.Fatal(prev.History, err)
	}
	old := makeBundle(t, a, [3]int64{1, 1, 1}, "old", "v1.0.0")
	if _, err := c.RefreshSite(t.Context(), siteFixture(t, old, 1)); verify.CodeOf(err) != verify.BadSignature {
		t.Fatal("old roles still valid", err)
	}
	m = siteFixture(t, current, 2)
	if _, err := c.RefreshSite(t.Context(), m); err != nil || m.paths[0] != "roots/3.root.json" {
		t.Fatal(err, m.paths)
	}
}
