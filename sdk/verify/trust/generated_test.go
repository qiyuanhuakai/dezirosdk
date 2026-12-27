package trust

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestGeneratedV2(t *testing.T) {
	dz, kit := os.Getenv("DZ_BIN"), os.Getenv("DZ_KIT")
	if dz == "" || kit == "" {
		t.Skip("run node verify.mjs for generated v2 app test")
	}
	k := keys(t)
	c := config(t, k)
	tmp := t.TempDir()
	dst := filepath.Join(tmp, "test app")
	anchor := filepath.Join(tmp, "anchor.json")
	write := func(path string, b []byte) {
		t.Helper()
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(anchor, c.InitialRoot)
	cmd := exec.CommandContext(t.Context(), dz, "new", testID, "--name", "Canvas Test", "--dest", dst, "--kit", kit, "--public-key", base64.StdEncoding.EncodeToString(c.Policy.Key), "--trust-root", anchor)
	log, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(log))
	}
	var p struct {
		Project struct {
			Targets        []string
			UpdateProtocol string
		}
	}
	if json.Unmarshal(log, &p) != nil || p.Project.UpdateProtocol != "v2" || len(p.Project.Targets) != 6 {
		t.Fatal("v2 not selected")
	}
	for _, n := range []int64{1, 2} {
		b := makeForTargets(t, k, [3]int64{n, n, n}, "demo", p.Project.Targets, "v1.0.0")
		fixtures, err := json.Marshal(siteFixture(t, b, n).files)
		if err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(dst, versioned(n, "fixture.json")), fixtures)
	}
	code, err := os.ReadFile("testdata/generated_v2.go.tmpl")
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(dst, "v2_integration_test.go"), code)
	cmd = exec.CommandContext(t.Context(), "go", "test", "-run", "^TestAppV2$", "-count=1", ".")
	cmd.Dir = dst
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(log))
	}
}
