package clip

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestDownloadPinsAndTarget(t *testing.T) {
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plan.json", "github.json", "native-stable.json", "stable.json"} {
		_, err := clipplan.Load(func(key string) ([]byte, error) {
			b, err := testdata.ClipBridge(key)
			if name == key {
				b[len(b)/2] ^= 1
			}
			return b, err
		})
		if v.CodeOf(err) != v.DigestMismatch {
			t.Fatal(name, err)
		}
	}
	dir := filepath.Join(t.TempDir(), "私人 notes")
	var seen int
	for _, e := range matrix(FinalTauri) {
		path := filepath.Join(dir, e.Name)
		r, err := CheckDownload(t.Context(), e.Target, path)
		want := v.TargetMismatch
		if e.Variant == MyGo {
			want = v.ProofMissing
			seen++
		}
		if err != nil || r.Code != want || r.Expected == nil || p.Files[r.Expected.Name] != *r.Expected || r.Signed || r.Verified != nil || r.ProductionReady || r.ReleaseID != p.ReleaseID || r.PlanDigest != clipplan.SHA256 || r.Variant != MyGo {
			t.Fatal(e, r, err)
		}
		b, err := json.Marshal(r)
		if err != nil || strings.Contains(string(b), "私人") {
			t.Fatal("path leaked", err)
		}
	}
	if seen != 6 {
		t.Fatal(seen)
	}
	for _, target := range []string{"", "windows-universal-setup", "darwin-arm64-portable", "linux-arm64-rpm", "linux-amd64-deb", "windows-amd64-portable", "/private-data"} {
		if r, err := CheckDownload(t.Context(), target, ""); err != nil || r.Code != v.NoTarget || r.Expected != nil || r.Target != "" || r.Status != v.Deny {
			t.Fatal(r, err)
		}
	}
}

func TestDownloadUserInput(t *testing.T) {
	e := matrix(FinalTauri)[0]
	path := filepath.Join(t.TempDir(), e.Name)
	check := func(path string, want v.Code) {
		t.Helper()
		r, err := CheckDownload(t.Context(), e.Target, path)
		if err != nil || r.Status != v.Deny || r.Code != want || r.Signed || r.Verified != nil || r.ProductionReady {
			t.Fatal(r, err)
		}
	}
	check(strings.ToLower(path), v.TargetMismatch)
	check(path+" (1)", v.TargetMismatch)
	check(filepath.Join(t.TempDir(), matrix(FinalTauri)[1].Name), v.TargetMismatch)
	check("//host/share/"+e.Name, v.TargetMismatch)
	if err := os.WriteFile(path, []byte("not the setup"), 0600); err != nil {
		t.Fatal(err)
	}
	check(path, v.SizeMismatch)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	check(path, v.InvalidSchema)
	link := filepath.Join(t.TempDir(), e.Name)
	if err := os.Symlink(path, link); err == nil {
		check(link, v.InvalidSchema)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := CheckDownload(ctx, e.Target, path); !errors.Is(err, context.Canceled) || r.Code != v.Cancelled || r.Signed {
		t.Fatal(r, err)
	}
}

func TestDownloadMeasuresOneRead(t *testing.T) {
	q, c := signedChannel(t, FinalTauri)
	for _, e := range matrix(FinalTauri) {
		if e.Variant != MyGo {
			continue
		}
		name := filepath.Join(q.Artifacts, e.Name)
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		expected := v.Asset{Name: e.Name, Size: int64(len(raw)), SHA256: v.Digest(raw)}
		sig := c.Native[e.Platform].Signature
		got, err := verifyFile(t.Context(), name, expected, q.PublicKey, sig)
		if err != nil || got != expected {
			t.Fatal(e, got, err)
		}
		other := expected
		other.SHA256 = v.Digest(nil)
		if _, err := verifyFile(t.Context(), name, other, q.PublicKey, sig); v.CodeOf(err) != v.DigestMismatch {
			t.Fatal(e, err)
		}
		raw[len(raw)/2] ^= 1
		if err := os.WriteFile(name, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := verifyFile(t.Context(), name, expected, q.PublicKey, sig); v.CodeOf(err) != v.BadSignature {
			t.Fatal(e, err)
		}
	}
}
