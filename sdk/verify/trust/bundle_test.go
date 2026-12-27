package trust

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestOfflineBundle(t *testing.T) {
	a, b := keys(t), keys(t)
	b["feed"] = a["feed"]
	c := config(t, a)
	dir := t.TempDir()
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	policy, err := json.Marshal(c.Policy)
	if err != nil {
		t.Fatal(err)
	}
	rootFile, policyFile := filepath.Join(t.TempDir(), "root.json"), filepath.Join(t.TempDir(), "policy.json")
	write(rootFile, c.InitialRoot)
	write(policyFile, policy)
	config, err := Load(rootFile, policyFile, c.StateDir)
	if err != nil {
		t.Fatal(err)
	}
	materialize := func(x Bundle) {
		for name, data := range map[string][]byte{"targets.json": x.Targets, "timestamp.json": x.Timestamp, "snapshot.json": x.Snapshot, "catalog.json": x.Catalog} {
			write(filepath.Join(dir, name), data)
		}
	}
	write(filepath.Join(dir, "roots", "2.root.json"), root(t, b, 2, a["root"]))
	raw := makeBundle(t, b, [3]int64{2, 2, 2}, "hello", "v2.0.0")
	materialize(raw)
	loaded, err := ReadBundle(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := accept(t, config, loaded)
	config.Policy.Key[0] ^= 1
	loaded.Catalog[0] ^= 1
	choice, report, err := s.Select(t.Context(), "0.1.0", testTarget, false, now)
	if err != nil || report.Status != verify.Allow {
		t.Fatal(err, report)
	}
	r, target := choice.Release()
	if r.Version != "v2.0.0" || target != testTarget || r.Expires != s.ValidUntil() {
		t.Fatal(r, target)
	}
	delete(r.Targets, target)
	report.Subject.Asset.Size = 0
	d, err := s.Discover(context.Background(), "0.1.0", testTarget, false, now.Add(time.Second))
	if err != nil || d.Code != verify.OK {
		t.Fatal(d, err)
	}
	if dz := os.Getenv("DZ_BIN"); dz != "" {
		state := t.TempDir()
		cli := func(status int, code verify.Code) {
			t.Helper()
			cmd := exec.Command(dz, "snapshot", "--root", rootFile, "--policy", policyFile, "--state", state, "--bundle", dir, "--current", "0.1.0", "--target", testTarget)
			out, err := cmd.CombinedOutput()
			var result struct{ Code verify.Code }
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != status || json.Unmarshal(out, &result) != nil || result.Code != code {
				t.Fatal(err, string(out))
			}
		}
		cli(0, verify.OK)
		cli(0, verify.OK)
		materialize(makeBundle(t, b, [3]int64{1, 1, 1}, "hello", "v1.0.0"))
		cli(1, verify.CatalogRollback)
		if err := os.Remove(filepath.Join(dir, "snapshot.json")); err != nil {
			t.Fatal(err)
		}
		cli(2, verify.SourceUnavailable)
	}
}
