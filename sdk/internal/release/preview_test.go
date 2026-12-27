package release

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"aead.dev/minisign"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	"github.com/qiyuanhuakai/dezirosdk/sdk/testdata"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestNativePreviewSeries(t *testing.T) {
	ctx := t.Context()
	p, err := clipplan.Load(testdata.ClipBridge)
	if err != nil {
		t.Fatal(err)
	}
	pub, key, err := minisign.GenerateEdDSAKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	packet, err := pub.MarshalText()
	if err != nil {
		t.Fatal(err)
	}
	p.PublicKey = base64.StdEncoding.EncodeToString(packet)
	legacy, err := readBound("../../testdata/clip-v0.3.3", clipplan.LegacyPreview())
	if err != nil {
		t.Fatal(err)
	}
	const first = "v0.4.0-rc.1"
	previous := t.TempDir()
	old := filepath.Join(previous, "channels")
	files := filepath.Join(previous, "files")
	for _, dir := range []string{old, files} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	last, index, aliases := seedNative(t, p, old, files, first, key, 1)
	writeNativeJSON(t, previous, "github.json", last)
	writeNativeJSON(t, old, "native-preview.json", index)
	putFixture(t, old, "preview.json", legacy)
	read := func(dir, name string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	current := t.TempDir()
	active := append([]string{"stable.json", "preview.json", "native-stable.json"}, previewNames()...)
	for _, name := range active {
		putFixture(t, current, name, read(old, name))
	}
	for _, tag := range []string{"v0.4.0-rc.1", "v0.4.0-beta.3", "v0.4.0-rc.2", "v0.4.0"} {
		t.Run(tag, func(t *testing.T) {
			root, next := t.TempDir(), t.TempDir()
			info, _, _ := seedNative(t, p, t.TempDir(), next, tag, key, 2)
			manifest := func(x v.PublicRelease) string { return writeNativeJSON(t, next, "github.json", x) }
			q := CutoverRequest{Tag: tag, Channels: current, Previous: previous, Artifacts: next, Inventory: manifest(info), Output: filepath.Join(root, "next")}
			run := func() (CutoverReport, error) {
				t.Helper()
				r := CutoverReport{Tag: tag}
				err := r.prepareNative(ctx, p, q)
				if err != nil {
					entries, e := os.ReadDir(root)
					if e != nil || len(entries) != 0 || len(r.Prepared) != 0 {
						t.Fatal("incomplete output", e, entries, r)
					}
				}
				return r, err
			}
			reject := func(code v.Code, failed string) {
				t.Helper()
				r, err := run()
				if err == nil || v.CodeOf(err) != code || r.Failed != failed {
					t.Fatal(code, failed, r, err)
				}
			}
			q.Previous = ""
			reject(v.CatalogConflict, "native-preview.json")
			q.Previous = previous
			if tag == first || tag == "v0.4.0-beta.3" {
				reject(v.CatalogRollback, "previous/native-preview.json")
				return
			}
			// Synthetic fixtures can never use the product's public entry point.
			if r, err := Cutover(ctx, q); err != nil || r.Code != v.BadSignature || len(r.Prepared) > 0 || r.Previous != nil {
				t.Fatal(r, err)
			}
			for _, name := range active {
				original := read(old, name)
				bad := bytes.Clone(original)
				bad[len(bad)-1] ^= 1
				putFixture(t, current, name, bad)
				reject(v.DigestMismatch, name)
				putFixture(t, current, name, original)
			}
			for name, correct := range aliases {
				if err := os.Remove(filepath.Join(old, name)); err != nil {
					t.Fatal(err)
				}
				if r, err := run(); !errors.Is(err, os.ErrNotExist) || r.Failed != "previous/"+name {
					t.Fatal(r, err)
				}
				putFixture(t, old, name, correct)
			}
			for _, when := range []time.Time{*last.Published, last.Published.Add(-time.Second)} {
				clone := info
				clone.Published = &when
				manifest(clone)
				reject(v.CatalogRollback, "github.json")
			}
			duplicate := info
			duplicate.ID = last.ID
			manifest(duplicate)
			reject(v.TargetMismatch, "github.json")
			duplicate = info
			duplicate.Assets = append([]v.PublicAsset(nil), info.Assets...)
			duplicate.Assets[0].ID = last.Assets[1].ID
			manifest(duplicate)
			reject(v.TargetMismatch, "github.json")
			manifest(info)
			r, err := run()
			if err != nil || r.Previous == nil || r.Previous.Tag != first || r.Previous.ReleaseID != last.ID || r.Previous.Files != 14 || r.Previous.Signed != 6 || len(r.Previous.Aliases) != 2 || r.Files != 14 || r.Signed != 6 || r.ReleaseID != info.ID || r.ProductionReady {
				t.Fatal(r, err)
			}
			expected := previewNames()
			if tag == "v0.4.0" {
				expected = []string{"native-stable.json"}
			}
			if len(r.Prepared) != len(expected) {
				t.Fatal(r.Prepared)
			}
			for i, name := range expected {
				a := r.Prepared[i]
				if a.Name != name || a.SHA256 == v.Digest(read(old, name)) {
					t.Fatal(a)
				}
				if _, err := readBound(q.Output, a); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range active {
				if !bytes.Equal(read(old, name), read(current, name)) {
					t.Fatal("modified current", name)
				}
			}
			// The final comparison must also detect changed inventory and aliases.
			saved := read(previous, "github.json")
			putFixture(t, previous, "github.json", append(bytes.Clone(saved), 0))
			if err := r.checkPrevious(p, q); err == nil || r.Failed != "previous/github.json" {
				t.Fatal(r, err)
			}
			putFixture(t, previous, "github.json", saved)
			saved = read(next, "github.json")
			putFixture(t, next, "github.json", append(bytes.Clone(saved), ' '))
			if err := r.checkPrevious(p, q); v.CodeOf(err) != v.DigestMismatch || r.Failed != "github.json" {
				t.Fatal(r, err)
			}
			putFixture(t, next, "github.json", saved)
			for name, data := range aliases {
				putFixture(t, old, name, []byte("changed"))
				if err := r.checkPrevious(p, q); err == nil || r.Failed != "previous/"+name {
					t.Fatal(r, err)
				}
				putFixture(t, old, name, data)
			}
		})
	}
}
