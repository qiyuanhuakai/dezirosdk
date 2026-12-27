package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/clipplan"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func testStaging(t *testing.T, p clipplan.Metadata, tag, files, snapshot, index string, aliases map[string][]byte) {
	t.Helper()
	ctx := t.Context()
	channels, out := t.TempDir(), t.TempDir()
	for i, a := range p.Index {
		putFixture(t, channels, a.Name, p.Channel[i])
	}
	const notes = "测试版 <preview> & stable\nEnglish notes\n"
	dest := filepath.Join(out, "local 文件")
	q := CutoverRequest{Tag: tag, Channels: channels, Inventory: snapshot, Artifacts: files, Output: dest, Notes: putFixture(t, files, "notes.md", []byte(notes))}
	empty := func() {
		t.Helper()
		if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
			t.Fatal("partial staging output", entries, err)
		}
	}
	// The real entry point must fail, even for a valid synthetic signature.
	if r, err := Cutover(ctx, q); err != nil || r.Code != v.BadSignature || r.Status != v.Deny || len(r.Prepared) != 0 || r.ProductionReady {
		t.Fatal(r, err)
	}
	empty()
	run := func() (CutoverReport, error) {
		r := CutoverReport{Tag: tag}
		err := r.prepareNative(ctx, p, q)
		return r, err
	}
	rejected := func(code v.Code, failed string) {
		t.Helper()
		r, err := run()
		if v.CodeOf(err) != code || r.Failed != failed || len(r.Prepared) > 0 {
			t.Fatal(code, failed, r, err)
		}
		empty()
	}
	for _, data := range [][]byte{{0xff}, {0x00}, {0xef, 0xbb, 0xbf, 'z'}} {
		putFixture(t, files, "notes.md", data)
		rejected(v.InvalidSchema, "notes")
	}
	putFixture(t, files, "notes.md", []byte(notes))
	corrupt := bytes.Clone(p.Channel[1])
	corrupt[1] ^= 1
	putFixture(t, channels, p.Index[1].Name, corrupt)
	rejected(v.DigestMismatch, p.Index[1].Name)
	putFixture(t, channels, p.Index[1].Name, p.Channel[1])
	if len(aliases) > 0 {
		for _, name := range []string{index, "DezirClip-MyGo-preview-amd64.AppImage.zsync", "DezirClip-MyGo-preview-aarch64.AppImage.zsync"} {
			file := putFixture(t, channels, name, []byte("previous"))
			rejected(v.CatalogConflict, name)
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}
	}
	var published v.PublicRelease
	raw, err := os.ReadFile(snapshot)
	if err != nil || json.Unmarshal(raw, &published) != nil {
		t.Fatal(err)
	}
	// Remove the last package to force cleanup after all previous proofs.
	late := published.Assets[len(published.Assets)-2]
	input := filepath.Join(files, late.Name)
	body, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(input); err != nil {
		t.Fatal(err)
	}
	if r, err := run(); !errors.Is(err, os.ErrNotExist) || r.Signed != 5 || len(r.Prepared) > 0 {
		t.Fatal(r, err)
	}
	empty()
	changed := bytes.Clone(body)
	changed[0] ^= 1
	putFixture(t, files, late.Name, changed)
	if r, err := run(); v.CodeOf(err) != v.BadSignature || r.Signed != 5 || len(r.Prepared) > 0 {
		t.Fatal(r, err)
	}
	empty()
	putFixture(t, files, late.Name, body)
	if err := os.WriteFile(dest+".dz-lock", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if r, err := run(); v.CodeOf(err) != v.StorageError || r.Failed != "output" {
		t.Fatal(r, err)
	}
	if err := os.Remove(dest + ".dz-lock"); err != nil {
		t.Fatal(err)
	}
	empty()
	staged, err := run()
	if err != nil || len(staged.Prepared) != 1+len(aliases) || staged.Prepared[0].Name != index || staged.Files != 14 || staged.Signed != 6 || staged.PreviewAliases != len(aliases) {
		t.Fatal(staged, err)
	}
	if r, err := run(); v.CodeOf(err) != v.CatalogConflict || len(r.Prepared) > 0 {
		t.Fatal(r, err)
	}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != len(staged.Prepared) {
		t.Fatal(entries, err)
	}
	for _, a := range staged.Prepared {
		b, err := readBound(dest, a)
		if err != nil {
			t.Fatal(err)
		}
		if a.Name == index {
			var c historicalChannel
			if json.Unmarshal(b, &c) != nil || c.Notes != notes || len(c.MyGo) != 6 || c.Tauri == nil || len(c.Tauri) != 0 || !bytes.Contains(b, []byte("<preview> & stable")) {
				t.Fatal(string(b))
			}
		} else if !bytes.Equal(b, aliases[a.Name]) {
			t.Fatal(a.Name)
		}
	}
	for i, a := range p.Index {
		if b, err := readBound(channels, a); err != nil || !bytes.Equal(b, p.Channel[i]) {
			t.Fatal(a.Name, err)
		}
	}
	if _, err := os.Lstat(dest + ".dz-lock"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
