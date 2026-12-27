package artifact

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func pack(t *testing.T, files []string, content []byte, asTar bool) string {
	t.Helper()
	var b bytes.Buffer
	name := "package.zip"
	if asTar {
		name = "package.tar.gz"
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		for _, n := range files {
			if err := tw.WriteHeader(&tar.Header{Name: n, Size: int64(len(content)), Mode: 0755, Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
	} else {
		w := zip.NewWriter(&b)
		for _, n := range files {
			f, err := w.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = f.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResourceSet(t *testing.T) {
	run := func(a, b, c string) *Resources {
		s := scan{ctx: t.Context(), seen: map[string]bool{}}
		if s.summary() != nil {
			t.Fatal("nonempty resource report")
		}
		for _, name := range []string{a, b} {
			if err := s.visit(name, 0644, int64(len(c)), strings.NewReader(c)); err != nil {
				t.Fatal(err)
			}
		}
		return s.summary()
	}
	want := run("a", "./b", "txt")
	row := func(name string) string { return name + "\x003\x00" + verify.Digest([]byte("txt")) + "\n" }
	if want.Files != 2 || want.Bytes != 6 || want.SHA256 != verify.Digest([]byte("deziro-resources-v1\n"+row("a")+row("b"))) {
		t.Fatal(want)
	}
	if *run("b", "a", "txt") != *want || *run("b", "a", "txT") == *want || *run("a", "c", "txt") == *want {
		t.Fatal("resource set binding")
	}
}

func TestR05BinaryBinding(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	target := runtime.GOOS + "-" + runtime.GOARCH + "-portable"
	other := "amd64"
	if runtime.GOARCH == "amd64" {
		other = "arm64"
	}
	for _, asTar := range []bool{false, true} {
		path := pack(t, []string{"./program"}, binary, asTar)
		ev, err := Inspect(context.Background(), path, target)
		if err != nil || ev.Binary.Entry != "program" || !ev.Binary.matches(target) ||
			ev.Binary.Size != int64(len(binary)) || ev.Binary.SHA256 != verify.Digest(binary) {
			t.Fatal(ev, err)
		}
		raw, err := os.ReadFile(path)
		if err != nil || ev.Asset.SHA256 != verify.Digest(raw) || ev.Asset.Size != int64(len(raw)) {
			t.Fatal("wrong binding")
		}
		checked, err := InspectStream(t.Context(), bytes.NewReader(raw), ev.Asset, target)
		if err != nil || checked.Binary.SHA256 != ev.Binary.SHA256 || checked.Asset != ev.Asset {
			t.Fatal(checked, err)
		}
		result, err := VisitStream(t.Context(), bytes.NewReader(raw), ev.Asset, target, func(inside Evidence, r io.Reader) error {
			// A caller may mutate its diagnostic copy, never the actual result.
			inside.Binary.Arch[0] = "other"
			if inside.Binary.Modified != nil {
				*inside.Binary.Modified = !*inside.Binary.Modified
			}
			_, err := io.Copy(io.Discard, r)
			return err
		})
		if err != nil || result.Binary.Arch[0] != runtime.GOARCH ||
			(checked.Binary.Modified != nil && *result.Binary.Modified != *checked.Binary.Modified) {
			t.Fatal("observer changed diagnostic data", result, err)
		}
		for _, c := range []struct {
			data []byte
			want verify.Code
		}{
			{raw[1:], verify.SizeMismatch}, {append(bytes.Clone(raw), 0), verify.SizeMismatch}, {bytes.Repeat([]byte("x"), len(raw)), verify.DigestMismatch},
		} {
			if a, err := InspectStream(t.Context(), bytes.NewReader(c.data), ev.Asset, target); verify.CodeOf(err) != c.want || a.Asset.Valid() {
				t.Fatal(c.want, err)
			}
		}
		// Name is intentionally neutral: reading the binary is mandatory.
		if _, err := Inspect(context.Background(), path, runtime.GOOS+"-"+other+"-portable"); verify.CodeOf(err) != verify.TargetMismatch {
			t.Fatal(err)
		}
		if _, err := Inspect(context.Background(), path, "darwin-universal-portable"); verify.CodeOf(err) != verify.TargetMismatch {
			t.Fatal("thin as universal", err)
		}
		if err := os.WriteFile(path, raw[:len(raw)-4], 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(context.Background(), path, target); err == nil {
			t.Fatal("truncation accepted")
		}
	}
}

func TestInvalidArchives(t *testing.T) {
	for _, asTar := range []bool{false, true} {
		for _, names := range [][]string{{"../program"}, {"a", "A"}, {"/absolute"}, {"a\\b"}, {"./app.exe"}, {"foo:bar"}, {"readme"}} {
			path := pack(t, names, []byte("data"), asTar)
			if _, err := Inspect(context.Background(), path, "windows-amd64-portable"); err == nil {
				t.Fatal(names)
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Inspect(ctx, "a.zip", "linux-amd64-portable"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s := scan{ctx: context.Background(), seen: map[string]bool{}}
	for _, tc := range []struct {
		name string
		mode os.FileMode
		size int64
	}{{"link", os.ModeSymlink, 1}, {"big", 0600, verify.MaxFile + 1}, {"dev", os.ModeDevice, 0}, {"missing", 0600, 4}} {
		if err := s.visit(tc.name, tc.mode, tc.size, io.LimitReader(bytes.NewReader(nil), 0)); err == nil {
			t.Fatal(tc)
		}
	}
}
