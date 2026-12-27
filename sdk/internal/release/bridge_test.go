package release

import (
	"bytes"
	"context"
	"errors"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"os"
	"path/filepath"
	"testing"
)

func TestPublishedBridge(t *testing.T) {
	const base = "../../testdata/clip-v0.3.3"
	r, err := Bridge(t.Context(), base, "")
	if err != nil || r.Status != v.Pending || r.Code != v.ProofMissing || r.Files != 0 || r.Signed != 0 || r.Channels != 0 || r.ProductionReady ||
		r.MetadataFiles != 53 || r.Candidates != 52 || len(r.Evidence) != 24 || r.NativeMatched != 6 || r.PlanDigest != bridgePlanSHA256 ||
		r.NativeDigest == r.ChannelDigest || r.ReleaseID != 498288254 || r.Revision != "522da9db643d618a04cc9f2bb061d81eed27aae6" {
		t.Fatal(r, err)
	}
	for _, e := range r.Evidence {
		if e.Verification != "metadata_only" {
			t.Fatal(e)
		}
	}
	if r, err := Bridge(t.Context(), base, t.TempDir()); err != nil || r.Code != v.ProofMissing || r.Status != v.Pending || r.Signed != 0 {
		t.Fatal(r, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r, err := Bridge(ctx, base, ""); !errors.Is(err, context.Canceled) || r.Code != v.Cancelled {
		t.Fatal(r, err)
	}
	dir := t.TempDir()
	names := []string{"plan.json", "github.json", "dezirclip-candidate.json", "stable.json", "native-stable.json"}
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	raw := map[string][]byte{}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(base, name))
		if err != nil {
			t.Fatal(err)
		}
		raw[name] = data
		write(name, data)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			data := bytes.Clone(raw[name])
			data[len(data)/2] ^= 1
			write(name, data)
			defer write(name, raw[name])
			if r, err := Bridge(t.Context(), dir, ""); err != nil || r.Status != v.Deny || r.Code != v.DigestMismatch || r.ProductionReady {
				t.Fatal(r.Code, err)
			}
		})
	}
	for _, field := range []string{"revision", "publicKey", "snapshotSHA256"} {
		data := bytes.Clone(raw["plan.json"])
		i := bytes.Index(data, []byte("\""+field+"\": \""))
		if i < 0 {
			t.Fatal(field)
		}
		data[i+len(field)+5] = 'B'
		write("plan.json", data)
		if r, err := Bridge(t.Context(), dir, ""); err != nil || r.Status != v.Deny || r.Code != v.DigestMismatch {
			t.Fatal(field, r.Code, err)
		}
	}
}
