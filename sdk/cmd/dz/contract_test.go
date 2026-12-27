package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/site"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type vector struct {
	ID, Version, Target, Requirement string
	Asset                            v.Asset
}

func vectors(t *testing.T) []vector {
	b, err := os.ReadFile("../../testdata/products.json")
	var samples []vector
	if err != nil || json.Unmarshal(b, &samples) != nil || len(samples) != 6 {
		t.Fatal("missing product vectors", err)
	}
	return samples
}
func put(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func encode(t *testing.T, value any) []byte {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func cli(t *testing.T, want int, dst any, args ...string) {
	t.Helper()
	var out, stderr bytes.Buffer
	got := run(context.Background(), args, &out, &stderr)
	if got != want || dst != nil && json.Unmarshal(out.Bytes(), dst) != nil {
		t.Fatalf("%v got %d, want %d: %s %s", args, got, want, &out, &stderr)
	}
}

func TestProductContract(t *testing.T) {
	ctx := context.Background()
	pk, sk, _ := ed25519.GenerateKey(nil)
	key := base64.StdEncoding.EncodeToString(pk)
	for _, sample := range vectors(t) {
		t.Run(sample.ID, func(t *testing.T) {
			r := v.Release{Schema: 1, ID: sample.ID, Version: sample.Version, Expires: time.Now().UTC().Add(time.Hour),
				Targets: map[string]v.Asset{sample.Target: sample.Asset}}
			env, err := update.Sign(r, sk)
			if err != nil {
				t.Fatal(err)
			}
			b := encode(t, v.Catalog{env})
			path := filepath.Join(t.TempDir(), "fixture.json")
			put(t, path, b)
			q := update.Request{ID: sample.ID, Current: "0.0.1", Key: pk, Target: sample.Target}
			offer, api, err := update.Evaluate(ctx, b, q, time.Now())
			if err != nil || offer == nil || offer.File() != sample.Asset || offer.Version() != sample.Version {
				t.Fatal(api, err)
			}
			args := []string{"verify", "--catalog", path, "--id", q.ID, "--public-key", key}
			var got v.Decision
			cli(t, 0, &got, append(args, "--target", sample.Target, "--current", q.Current)...)
			if !reflect.DeepEqual(got, api) {
				t.Fatal("SDK/CLI drift", got, api)
			}
			var pub v.Decision
			cli(t, 2, &pub, append(args, "--profile", "release")...)
			if pub.Status != v.Pending || pub.Code != v.ProofMissing || pub.FailedCheck != "publication_evidence" {
				t.Fatal("v1 granted publish", pub)
			}
		})
	}
}

// Sign raw bytes here, deliberately bypassing Sign's validation, to reproduce
// R03/R04 exactly. Each entrance must reject otherwise authentic bad records.
func TestSiteContract(t *testing.T) {
	pk, k, _ := ed25519.GenerateKey(nil)
	key := base64.StdEncoding.EncodeToString(pk)
	sample := vectors(t)[0]
	p := v.V1(sample.ID, pk)
	p.Profile = "portable-v1"
	p.Targets = []string{sample.Target}
	for _, tc := range []struct {
		id   string
		code v.Code
	}{
		{"valid", v.OK}, {"R02", v.Expired}, {"R03", v.InvalidSchema}, {"R04", v.TargetMismatch}, {"R05", v.TargetMismatch}, {"signature", v.BadSignature}, {"duplicate", v.InvalidSchema},
	} {
		t.Run(tc.id, func(t *testing.T) {
			r := v.Release{Schema: 1, ID: p.ID, Version: sample.Version, Expires: time.Now().UTC().Add(time.Hour), Targets: map[string]v.Asset{sample.Target: sample.Asset}}
			switch tc.id {
			case "R02":
				r.Expires = time.Now().UTC().Add(-time.Hour)
			case "R03":
				r.Version = "v01.0.0"
			case "R04":
				a := sample.Asset
				a.Name = "wrong.json"
				r.Targets["windows-amd64-mygo"] = a
			case "R05":
				a := sample.Asset
				a.Name = "app_linux_arm64.tar.gz"
				r.Targets[sample.Target] = a
			}
			raw := encode(t, r)
			env := v.Envelope{Payload: raw, Signature: ed25519.Sign(k, raw)}
			if tc.id == "signature" {
				env.Signature[1] ^= 1
			}
			list := v.Catalog{env}
			if tc.id == "duplicate" {
				list = append(list, env)
			}
			b := encode(t, list)
			root := t.TempDir()
			put(t, filepath.Join(root, "products.js"), []byte("throw Error('do not evaluate marketing JS')"))
			put(t, filepath.Join(root, "update-products.json"), encode(t, site.Registry{Schema: 1, Products: []site.Product{{ID: p.ID, Repo: p.Repo, Name: "Canvas", Targets: p.Targets, State: "active", Policy: "portable-v1"}}}))
			put(t, filepath.Join(root, "update-keys.json"), encode(t, map[string]string{p.ID: key}))
			file := filepath.Join(root, "updates", "v1", p.ID+".json")
			put(t, file, b)
			api, err := (v.Engine{}).Evaluate(context.Background(), v.Request{Action: v.Inspect, Policy: p, Now: time.Now(), Catalog: b})
			if err != nil || api.Code != tc.code {
				t.Fatal(api, err)
			}
			expected := exitStatus(api.Status)
			var got site.Report
			cli(t, expected, &got, "verify", "--workspace", root, "--profile", "ci")
			if len(got.Products) != 1 || !reflect.DeepEqual(got.Products[0].Decision, &api) {
				t.Fatal("API / workspace drift", api, got)
			}
			if script := os.Getenv("DZ_SITE_SCRIPT"); script != "" {
				cmd := exec.Command("node", script, "_site", "--profile", "ci")
				cmd.Dir = root
				data, err := cmd.Output()
				var actual site.Report
				if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != expected || json.Unmarshal(data, &actual) != nil || !reflect.DeepEqual(got, actual) {
					t.Fatalf("Pages drift: %v, %s", err, data)
				}
				data, err = os.ReadFile(filepath.Join(root, "_site", "updates", "v1", p.ID+".json"))
				if expected == 0 && !bytes.Equal(b, data) || expected != 0 && !os.IsNotExist(err) {
					t.Fatal("unapproved output")
				}
			}
			var decision v.Decision
			cli(t, expected, &decision, "verify", "--catalog", file, "--id", p.ID, "--public-key", key, "--current", "0.0.1", "--target", sample.Target)
			_, sdk, _ := update.Evaluate(context.Background(), b, update.Request{ID: p.ID, Current: "0.0.1", Key: pk, Target: sample.Target}, time.Now())
			if sdk.Code != api.Code || !reflect.DeepEqual(sdk, decision) {
				t.Fatal("discover drift", sdk, decision)
			}
		})
	}
}
func TestUsageAndExitCodes(t *testing.T) {
	for _, args := range [][]string{{}, {"bad"}, {"verify"}, {"verify", "--workspace", "missing"}, {"verify", "--catalog", "missing", "--profile", "invalid"}, {"new", "con", "--name", "test", "--dry-run"}} {
		cli(t, 3, nil, args...)
	}
	cli(t, 0, nil, "help")
	cli(t, 0, nil, "version")
	cli(t, 0, nil, "new", "validid", "--name", "示例", "--dry-run")
}
