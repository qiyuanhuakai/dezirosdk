package artifact

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestS01TauriDetachedPacket(t *testing.T) {
	blob := bytes.Repeat([]byte("sample"), 10000)
	key, priv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := key.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.StdEncoding.EncodeToString
	pub := encode(raw)
	path := filepath.Join(t.TempDir(), "demo.exe")
	write := func(data []byte) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(blob)
	const tag = "v1.2.3"
	const comment = "timestamp:10\tfile:demo.exe\tversion:1.2.3"
	signed := func(s string) []byte {
		r := minisign.NewReader(bytes.NewReader(blob))
		if _, err := io.Copy(io.Discard, r); err != nil {
			t.Fatal(err)
		}
		return r.SignWithComments(priv, s, "demo")
	}
	rawSig := signed(comment)
	sig := encode(rawSig)
	got, err := MeasureTauri(t.Context(), path, tag, pub, sig)
	if err != nil || got.Name != "demo.exe" || got.SHA256 != v.Digest(blob) || got.Size != int64(len(blob)) {
		t.Fatal(got, err)
	}
	check := func(version, key, signature string, reason v.Code) {
		t.Helper()
		if a, err := MeasureTauri(t.Context(), path, version, key, signature); v.CodeOf(err) != reason || a.Valid() {
			t.Fatal(reason, err)
		}
	}
	check("v1.2.4", pub, sig, v.TargetMismatch)
	check("01.2.3", pub, sig, v.InvalidSchema)
	check(tag, pub, sig+"\n", v.InvalidSchema)
	check(tag, pub, encode([]byte("invalid")), v.InvalidSchema)
	check(tag, pub+"x", sig, v.InvalidSchema)
	for _, bad := range []string{"file:demo.exe", "version:1.2.3", comment + "\tfile:demo.exe", comment + "\tversion:1.2.3", strings.Replace(comment, "demo", "other", 1)} {
		check(tag, pub, encode(signed(bad)), v.TargetMismatch)
	}
	changed := bytes.Replace(rawSig, []byte("timestamp:10"), []byte("timestamp:11"), 1)
	check(tag, pub, encode(changed), v.BadSignature)
	key2, _, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := key2.MarshalText()
	check(tag, encode(raw2), sig, v.BadSignature)
	blob[0] ^= 1
	write(blob)
	check(tag, pub, sig, v.BadSignature)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := MeasureTauri(ctx, path, tag, pub, sig); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
