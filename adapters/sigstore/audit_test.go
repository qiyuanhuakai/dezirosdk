package sigproof

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestS01CompleteSet(t *testing.T) {
	p, b, s := sample(t)
	r := Audit(t.Context(), p, testDir, "")
	if r.Status != v.Allow || r.SignedSubjects != 9 || r.Matched != 0 || len(r.Assets) != 10 || r.PolicyDigest != p.Digest() {
		t.Fatal(r)
	}
	dir := t.TempDir()
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(dir, files string, code v.Code) {
		t.Helper()
		report := Audit(t.Context(), p, dir, files)
		if report.Code != code || (code == v.ProofMissing && report.Status != v.Pending) {
			t.Fatal(report)
		}
	}
	check(dir, "", v.ProofMissing)
	write(r.Bundle, b)
	write(checksums, s)
	raw, err := os.ReadFile(filepath.Join(testDir, "github.json"))
	if err != nil {
		t.Fatal(err)
	}
	write("github.json", raw)
	check(dir, "", v.OK)
	check(dir, dir, v.ProofMissing)
	write(r.Assets[0].Name, []byte("tampered"))
	check(dir, dir, v.SizeMismatch)
	write(r.Assets[0].Name, bytes.Repeat([]byte("X"), int(r.Assets[0].Size)))
	check(dir, dir, v.DigestMismatch)
	cases := []struct {
		change func(*v.PublicRelease)
		code   v.Code
	}{
		{func(r *v.PublicRelease) { *r.Draft = true }, v.InvalidSchema},
		{func(r *v.PublicRelease) { *r.Preview = true }, v.InvalidSchema},
		{func(r *v.PublicRelease) { r.Assets = r.Assets[1:] }, v.ProofMissing},
		{func(r *v.PublicRelease) { r.Assets[0].State = "new" }, v.InvalidSchema},
		{func(r *v.PublicRelease) { r.Assets[1].Name = r.Assets[0].Name }, v.InvalidSchema},
		{func(r *v.PublicRelease) { r.Assets[0].Name = "other" }, v.DigestMismatch},
		{func(r *v.PublicRelease) { r.Assets[0].Digest = r.Assets[1].Digest }, v.DigestMismatch},
		{func(r *v.PublicRelease) {
			for i, a := range r.Assets {
				if strings.HasSuffix(a.Name, ".sigstore.json") {
					r.Assets[i].Size++
				}
			}
		}, v.DigestMismatch},
		{func(r *v.PublicRelease) {
			for i, a := range r.Assets {
				if a.Name == checksums {
					r.Assets[i].Size++
				}
			}
		}, v.SizeMismatch},
	}
	for _, tc := range cases {
		var info v.PublicRelease
		if err := json.Unmarshal(raw, &info); err != nil {
			t.Fatal(err)
		}
		tc.change(&info)
		changed, err := json.Marshal(info)
		if err != nil {
			t.Fatal(err)
		}
		write("github.json", changed)
		check(dir, "", tc.code)
	}
}
