package artifact

import (
	"bytes"
	"context"
	"crypto/sha1"
	"debug/elf"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aead.dev/minisign"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/testrepo"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestAppImageIdentity(t *testing.T) {
	const route = "zsync|https://example.org/Demo.AppImage.zsync"
	b := testrepo.AppImage(route, elf.EM_X86_64)
	for _, c := range []struct {
		name string
		edit func([]byte)
		arch string
		want v.Code
	}{
		{"valid", nil, "amd64", v.OK},
		{"architecture", nil, "arm64", v.TargetMismatch},
		{"arm64", func(b []byte) { binary.LittleEndian.PutUint16(b[18:], uint16(elf.EM_AARCH64)) }, "arm64", v.OK},
		{"type", func(b []byte) { b[10] = 1 }, "amd64", v.InvalidSchema},
		{"padding", func(b []byte) { b[1087] = 1 }, "amd64", v.TargetMismatch},
		{"route", func(b []byte) { b[70] ^= 1 }, "amd64", v.TargetMismatch},
		{"duplicate", func(b []byte) { b[60] = 4; copy(b[1392:], b[1328:1392]) }, "amd64", v.InvalidSchema},
		{"absent", func(b []byte) { b[60] = 2 }, "amd64", v.TargetMismatch},
		{"extent", func(b []byte) { b[1328+32] = 2 }, "amd64", v.InvalidSchema},
		{"table", func(b []byte) { b[47] = 255 }, "amd64", v.InvalidSchema},
		{"compressed", func(b []byte) { binary.LittleEndian.PutUint64(b[1328+8:], uint64(elf.SHF_COMPRESSED)) }, "amd64", v.InvalidSchema},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := bytes.Clone(b)
			if c.edit != nil {
				c.edit(data)
			}
			err := checkImage(bytes.NewReader(data), int64(len(data)), c.arch, route)
			if c.want == v.OK && err != nil || c.want != v.OK && (err == nil || v.CodeOf(err) != c.want) {
				t.Fatal(c.want, err)
			}
		})
	}
}

func TestAppImageReleaseAndCompanion(t *testing.T) {
	const name = "Demo.AppImage"
	const url = "https://example.org/" + name
	const route = "zsync|" + url + ".zsync"
	data := testrepo.AppImage(route, elf.EM_X86_64)
	header := fmt.Sprintf("zsync: 0.6.2\nFilename: %s\nMTime: Sat, 26 Dec 2026 10:36:45 +0000\nBlocksize: 2048\nLength: %d\nHash-Lengths: 2,2,5\nURL: %s\nSHA-1: %x\n\n", name, len(data), url, sha1.Sum(data))
	control := header + "1234567"
	key, priv, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	packet, err := key.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	stream := minisign.NewReader(bytes.NewReader(data))
	if _, err := io.Copy(io.Discard, stream); err != nil {
		t.Fatal(err)
	}
	pub := base64.StdEncoding.EncodeToString(packet)
	sig := base64.StdEncoding.EncodeToString(stream.SignWithComments(priv, "timestamp:10\tfile:"+name+"\tversion:0.3.3", "demo"))
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	inspect := func(ctx context.Context, c string) (ImageUpdate, error) {
		return InspectAppImage(ctx, path, "v0.3.3", pub, sig, "amd64", route, url, []byte(c))
	}
	got, err := inspect(t.Context(), control)
	if err != nil || got.Asset.SHA256 != v.Digest(data) || got.Control.SHA256 != v.Digest([]byte(control)) || got.BlockSize != 2048 || got.Route != route {
		t.Fatal(got, err)
	}
	for _, c := range []struct {
		from, to string
		code     v.Code
	}{
		{"URL: https", "URL: http", v.TargetMismatch}, {"Filename: D", "Filename: d", v.TargetMismatch},
		{"Length: 1", "Length: 9", v.SizeMismatch}, {"SHA-1: ", "SHA-1: 0", v.DigestMismatch},
		{"1234567", "123456", v.SizeMismatch}, {"Blocksize: 2048", "Blocksize: 0", v.InvalidSchema},
		{"0.6.2", "0.7.0", v.InvalidSchema}, {"MTime: Sat", "MTime: invalid", v.InvalidSchema},
		{"2,2,5", "2,2,17", v.InvalidSchema}, {"\n\n", "\nURL: " + url + "\n\n", v.InvalidSchema},
		{"\n\n", "\n", v.InvalidSchema}, {"URL: ", "URL: \x00", v.InvalidSchema},
	} {
		result, err := inspect(t.Context(), strings.Replace(control, c.from, c.to, 1))
		if err == nil || v.CodeOf(err) != c.code || result.Asset.Valid() {
			t.Fatal(c, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := inspect(ctx, control); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	data[64] ^= 1
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := inspect(t.Context(), control); v.CodeOf(err) != v.BadSignature {
		t.Fatal(err)
	}
}
