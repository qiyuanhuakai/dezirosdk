package trial

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestInputsAndCleanup(t *testing.T) {
	dir := t.TempDir()
	q := Request{ID: "demo-app", Current: "v0.1.0", Tag: "v0.2.0", Artifacts: dir, Out: filepath.Join(t.TempDir(), "trial")}
	check := func(q Request, code v.Code) {
		t.Helper()
		r, err := Run(t.Context(), q)
		if err != nil || r.Code != code || r.Status == v.Allow || r.Installed || r.ProductionReady {
			t.Fatal(q, r, err)
		}
		if _, err := os.Lstat(q.Out); !os.IsNotExist(err) {
			t.Fatal("output after rejection", err)
		}
		items, err := os.ReadDir(filepath.Dir(q.Out))
		if err != nil || len(items) != 0 {
			t.Fatal("temporary state leaked", err)
		}
	}
	check(q, v.ProofMissing)
	bad := q
	bad.Tag = "../release"
	check(bad, v.InvalidSchema)
	bad = q
	bad.Current = "v01.0.0"
	check(bad, v.InvalidSchema)
	bad = q
	bad.ID = "dezirclip"
	check(bad, v.TargetMismatch)
	if err := os.Mkdir(filepath.Join(q.Artifacts, q.Tag), 0700); err != nil {
		t.Fatal(err)
	}
	check(q, v.ProofMissing)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := Run(ctx, q); !errors.Is(err, context.Canceled) || r.Code != v.Cancelled {
		t.Fatal(r, err)
	}
	if err := os.WriteFile(q.Out, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), q); err == nil {
		t.Fatal("existing output accepted")
	}
	if b, err := os.ReadFile(q.Out); err != nil || string(b) != "unchanged" {
		t.Fatal(err)
	}
}

func TestLocalTransport(t *testing.T) {
	const addr = "https://example.invalid/one"
	dir := t.TempDir()
	f := filepath.Join(dir, "sample")
	if err := os.WriteFile(f, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	table := localFiles{addr: f, addr + "/dir": dir}
	for _, test := range []struct {
		url    string
		status int
	}{{addr, 200}, {addr + "/dir", 0}, {addr + "?a", 404}, {"https://other.invalid/one", 404}} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", test.url, nil)
		if err != nil {
			t.Fatal(err)
		}
		reply, err := table.RoundTrip(req)
		if test.status == 0 {
			if err == nil {
				t.Fatal(test)
			}
			continue
		}
		if err != nil || reply.StatusCode != test.status {
			t.Fatal(test, err)
		}
		if err := reply.Body.Close(); err != nil {
			t.Fatal(err)
		}
	}
	req, _ := http.NewRequestWithContext(t.Context(), "POST", addr, nil)
	if _, err := table.RoundTrip(req); err == nil {
		t.Fatal("accepted POST")
	}
}
