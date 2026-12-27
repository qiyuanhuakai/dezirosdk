package release

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func draft(t *testing.T) (Candidate, verify.Policy) {
	t.Helper()
	dir := t.TempDir()
	seed := filepath.Join(dir, "dev.seed")
	key, err := Init(seed)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := verify.PublicKey(key)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "demo.exe")
	if err = os.WriteFile(path, []byte("package"), 0600); err != nil {
		t.Fatal(err)
	}
	return Candidate{ID: "demo", Tag: "v1.0.0", Seed: seed, Out: filepath.Join(dir, "feed"), Days: 1, Files: map[string]string{"windows-amd64-setup": path}}, verify.V1("demo", pk)
}
func TestR08LedgerAcrossEmptyDirectories(t *testing.T) {
	c, rule := draft(t)
	ctx := context.Background()
	now := time.Now().UTC()
	if _, err := Init(c.Seed); err == nil {
		t.Fatal("replaced seed")
	}
	first, err := SignCandidate(ctx, c, now)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	c.Out = t.TempDir()
	if _, err := SignCandidate(ctx, c, now); err != nil {
		t.Fatal(err)
	}
	c.Tag = "v2.0.0"
	c.Out = t.TempDir()
	second, err := SignCandidate(ctx, c, now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	_, records, err := verify.Parse(b, rule)
	if err != nil || len(records) != 2 || records[0].Version != "v2.0.0" {
		t.Fatal(records, err)
	}
	c.Tag = "v3.0.0"
	third, err := SignCandidate(ctx, c, now.Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	b, err = os.ReadFile(third)
	if err != nil {
		t.Fatal(err)
	}
	_, records, err = verify.Parse(b, rule)
	if err != nil || len(records) != 1 || records[0].Version != "v3.0.0" {
		t.Fatal(records, err)
	}
	c.Tag = "v1.0.0"
	if err = os.WriteFile(c.Files["windows-amd64-setup"], []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Dir(first), t.TempDir()} {
		c.Out = dir
		if _, err = SignCandidate(ctx, c, now.Add(3*24*time.Hour)); verify.CodeOf(err) != verify.VersionConflict {
			t.Fatal("allowed changed identity", err)
		}
	}
	if b, err = os.ReadFile(first); err != nil || !bytes.Equal(b, old) {
		t.Fatal("modified earlier output")
	}
}
func TestMissingOrBusyLedgerFailsClosed(t *testing.T) {
	c, _ := draft(t)
	ctx := context.Background()
	now := time.Now()
	key := c.Seed + ledgerSuffix
	if err := os.WriteFile(key+".lock", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SignCandidate(ctx, c, now); err == nil {
		t.Fatal("raced active publisher")
	}
	if err := os.Remove(key + ".lock"); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := SignCandidate(cancelled, c, now); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, err := SignCandidate(ctx, c, now); err == nil {
		t.Fatal("missing ledger treated as empty")
	}
	if _, err := os.Stat(c.Out); !os.IsNotExist(err) {
		t.Fatal("unexpected output")
	}
}
func TestWholeTargetSetAndCorruption(t *testing.T) {
	c, _ := draft(t)
	ctx := context.Background()
	now := time.Now()
	dst, err := SignCandidate(ctx, c, now)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(c.Seed), "arm64.exe")
	if err := os.WriteFile(other, []byte("second"), 0600); err != nil {
		t.Fatal(err)
	}
	c.Files["windows-arm64-setup"] = other
	if _, err = SignCandidate(ctx, c, now); verify.CodeOf(err) != verify.VersionConflict {
		t.Fatal("added an asset", err)
	}
	c.Tag = "v1.0.1"
	if err := os.WriteFile(dst, []byte("[]"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = SignCandidate(ctx, c, now); err == nil {
		t.Fatal("replaced malformed catalog")
	}
	c.Out = t.TempDir()
	c.ID = "another"
	if _, err = SignCandidate(ctx, c, now); err == nil {
		t.Fatal("cross-product ledger")
	}
}
