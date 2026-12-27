package demo

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

func TestOffline(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "local demo")
	r, err := Run(t.Context(), dir)
	if err != nil || r.Rollback != v.CatalogRollback || r.Tamper != v.DigestMismatch || !r.Cleaned || r.ProductionReady || strings.Join(r.Versions, ",") != "v1.0.0,v2.0.0" {
		t.Fatal(r, err)
	}
	if _, err := Run(t.Context(), dir); err == nil {
		t.Fatal("overwrote a demo")
	}
	count := 0
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		count++
		switch filepath.Ext(path) {
		case ".json":
			raw, err := os.ReadFile(path)
			if err != nil || !json.Valid(raw) || bytes.Contains(raw, []byte("PRIVATE KEY")) || bytes.Contains(raw, []byte(`"private"`)) {
				t.Fatalf("invalid public file %s", path)
			}
		case ".zip":
			z, err := zip.OpenReader(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(z.File) != 1 || z.File[0].Name != entry {
				t.Fatal("unsafe demo package")
			}
			return z.Close()
		default:
			t.Fatalf("unexpected file %s", path)
		}
		return nil
	})
	if err != nil || count != 20 {
		t.Fatal(count, err)
	}
	c, err := trust.Load(filepath.Join(dir, "root.json"), filepath.Join(dir, "policy.json"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := trust.ReadBundle(filepath.Join(dir, "second"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.Refresh(t.Context(), b, r.ValidUntil); v.CodeOf(err) != v.Expired {
		t.Fatal(err)
	}
	if _, err = c.Refresh(t.Context(), b, time.Now()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, dir+"-cancel"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir + "-cancel"); !os.IsNotExist(err) {
		t.Fatal("residue after cancel")
	}
}
