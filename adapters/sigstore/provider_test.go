package sigproof

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const testDir = "testdata/menu-0.2.0"
const testRevision = "e236e51394d55cd21008019a2e41eca96e3379ba"

func sample(t *testing.T) (Policy, []byte, []byte) {
	t.Helper()
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(testDir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return Menu("v0.2.0", testRevision), read("deziromenu-0.2.0.sigstore.json"), read(checksums)
}

func TestS01Menu(t *testing.T) {
	p, b, s := sample(t)
	e, err := Verify(t.Context(), p, b, s)
	if err != nil {
		t.Fatal("real signed release", err)
	}
	const name = "deziromenu-0.2.0-windows-amd64-setup.exe"
	const digest = "f7b9623452f60770d89cd6b629b0387d699bb9a173a00ffaa1e4ca81c96ce41b"
	if !e.Covers(p, name, digest) || e.Covers(p, "other.exe", digest) || e.Covers(p, name, strings.Repeat("0", 64)) {
		t.Fatal("subject pairing")
	}
	forged, _ := json.Marshal(e)
	var replay Evidence
	if json.Unmarshal(forged, &replay) != nil || replay.Covers(p, name, digest) {
		t.Fatal("report replayed")
	}
	other := p
	other.Tag = "v0.3.0"
	if e.Covers(other, name, digest) {
		t.Fatal("evidence survived change of scope")
	}
	if _, err := Verify(t.Context(), other, b, s); err == nil {
		t.Fatal("wrong workflow ref accepted")
	}
	other = p
	other.Revision = strings.Repeat("0", 40)
	if _, err := Verify(t.Context(), other, b, s); v.CodeOf(err) != v.TargetMismatch {
		t.Fatal("wrong source revision", err)
	}
	other = p
	other.ID = "dezirocanvas"
	if _, err := Verify(t.Context(), other, b, s); err == nil {
		t.Fatal("product change")
	}
	changed := bytes.Replace(s, []byte(name), []byte("other.exe"), 1)
	if _, err := Verify(t.Context(), p, b, changed); err == nil {
		t.Fatal("modified checksums")
	}
	for _, bad := range [][]byte{nil, b[:len(b)/2], bytes.Replace(b, []byte(`"mediaType":`), []byte(`"mediaType":"fake","mediaType":`), 1)} {
		if _, err := Verify(t.Context(), p, bad, s); err == nil {
			t.Fatal("invalid bundle")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Verify(ctx, p, b, s); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestFailClosedChecksums(t *testing.T) {
	line := strings.Repeat("1", 64) + "  file.txt"
	for _, bad := range []string{line + "\n" + line, line + "\n" + strings.Replace(line, "file", "FILE", 1), line + "  file", line + "/x", line[1:], "", line + "\n\n"} {
		if _, err := v.ParseChecksums([]byte(bad)); err == nil {
			t.Fatal("accepted invalid sums", bad)
		}
	}
}
