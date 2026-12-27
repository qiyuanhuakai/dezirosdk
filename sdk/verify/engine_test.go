package verify_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

const id = "dezirocanvas"
const target = "windows-amd64-portable"

var now = time.Date(2026, 12, 26, 1, 2, 3, 0, time.UTC)
var pkg = v.Asset{Name: "file.zip", Size: 4, SHA256: v.Digest([]byte("demo"))}

func record(tag string) v.Release {
	return v.Release{Schema: 1, ID: id, Version: tag, Expires: now.Add(time.Hour), Targets: map[string]v.Asset{target: pkg}}
}
func rawEnvelope(raw []byte, k ed25519.PrivateKey) v.Envelope {
	return v.Envelope{Payload: raw, Signature: ed25519.Sign(k, raw)}
}
func signed(k ed25519.PrivateKey, rs ...v.Release) []byte {
	var list v.Catalog
	for _, r := range rs {
		raw, _ := json.Marshal(r)
		list = append(list, rawEnvelope(raw, k))
	}
	b, _ := json.Marshal(list)
	return b
}
func check(t *testing.T, q v.Request, status v.Status, code v.Code) v.Decision {
	t.Helper()
	d, err := (v.Engine{}).Evaluate(context.Background(), q)
	if err != nil || d.Status != status || d.Code != code {
		t.Fatalf("want %s/%s, got %+v %v", status, code, d, err)
	}
	return d
}
func TestSharedRejections(t *testing.T) {
	pk, k, _ := ed25519.GenerateKey(nil)
	for _, tc := range []struct {
		name string
		edit func(*v.Release)
		code v.Code
	}{
		{"R03-leading-zero", func(r *v.Release) { r.Version = "v01.0.0" }, v.InvalidSchema},
		{"R04-unrelated-mygo", func(r *v.Release) { a := pkg; a.Name = "wrong.json"; r.Targets["windows-amd64-mygo"] = a }, v.TargetMismatch},
		{"R05-conflicting-label", func(r *v.Release) { a := pkg; a.Name = "demo_linux_arm64.tar.gz"; r.Targets[target] = a }, v.TargetMismatch},
		{"R09-v1-no-universal", func(r *v.Release) { r.Targets = map[string]v.Asset{"darwin-universal-portable": pkg} }, v.InvalidSchema},
		{"R02-expiry-is-exclusive", func(r *v.Release) { r.Expires = now }, v.Expired},
		{"identity", func(r *v.Release) { r.ID = "dezirclip" }, v.InvalidSchema},
		{"tag", func(r *v.Release) { r.Version = "0.2.0" }, v.InvalidSchema},
		{"bad-digest", func(r *v.Release) { a := pkg; a.SHA256 = strings.ToUpper(a.SHA256); r.Targets[target] = a }, v.InvalidSchema},
		{"length", func(r *v.Release) { a := pkg; a.Size = v.MaxFile + 1; r.Targets[target] = a }, v.InvalidSchema},
		{"bad-tag", func(r *v.Release) { r.Version = "v0.1.1+build" }, v.InvalidSchema},
		{"zero-asset", func(r *v.Release) { r.Targets = nil }, v.InvalidSchema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := record("v0.2.0")
			tc.edit(&r)
			q := v.Request{Action: v.Inspect, Now: now, Policy: v.V1(id, pk), Catalog: signed(k, r)}
			check(t, q, v.Deny, tc.code)
			q.Action, q.Current, q.Target = v.Discover, "0.1.0", target
			check(t, q, v.Deny, tc.code)
		})
	}
}
func TestStrictEnvelope(t *testing.T) {
	pk, k, _ := ed25519.GenerateKey(nil)
	r := record("v2.0.0")
	q := v.Request{Action: v.Inspect, Now: now, Policy: v.V1(id, pk)}
	original, _ := json.MarshalIndent(r, "", "   ")
	original = append(original, '\n')
	outer := func(b []byte) []byte { raw, _ := json.Marshal(v.Catalog{rawEnvelope(b, k)}); return raw }
	q.Catalog = outer(original)
	check(t, q, v.Allow, v.OK)
	for _, prefix := range []string{`"id":"other",`, `"ID":"other",`, `"\u0069d":"other",`, `"x":1,`, `"schema":1,`} {
		q.Catalog = outer([]byte("{" + prefix + string(original[1:])))
		check(t, q, v.Deny, v.InvalidSchema)
	}
	for _, b := range [][]byte{nil, []byte("[]"), []byte("null"), []byte("[null]"), append(outer(original), '0'), signed(k, r, r), make([]byte, v.Limit+1), []byte(`[{"payload":[1],"signature":"AA=="}]`)} {
		q.Catalog = b
		check(t, q, v.Deny, v.InvalidSchema)
	}
	standard := string(outer(original))
	for _, bad := range []string{strings.Replace(standard, `"payload":`, `"payload":"","payload":`, 1), strings.Replace(standard, `"payload":"`, `"payload":"\n`, 1)} {
		q.Catalog = []byte(bad)
		check(t, q, v.Deny, v.InvalidSchema)
	}
	e := rawEnvelope(original, k)
	e.Payload = []byte(strings.TrimSpace(string(original)))
	q.Catalog, _ = json.Marshal(v.Catalog{e})
	check(t, q, v.Deny, v.BadSignature)
	var many []v.Release
	for i := 0; i < 65; i++ {
		many = append(many, record(fmt.Sprintf("v1.0.%d", i)))
	}
	q.Catalog = signed(k, many[:64]...)
	check(t, q, v.Allow, v.OK)
	q.Catalog = signed(k, many...)
	check(t, q, v.Deny, v.InvalidSchema)
}
func TestScopeAndMatrix(t *testing.T) {
	pk, k, _ := ed25519.GenerateKey(nil)
	p := v.V1(id, pk)
	q := v.Request{Action: v.Discover, Now: now, Policy: p, Target: target, Current: "0.1.0", Catalog: signed(k, record("v0.2.0-beta.9"), record("v0.2.0-beta.10"))}
	check(t, q, v.NoChange, v.WaitForStable)
	q.Preview = true
	if got := check(t, q, v.Allow, v.OK); got.Subject.Version != "v0.2.0-beta.10" {
		t.Fatal(got)
	}
	q.Current = "0.2.0"
	check(t, q, v.NoChange, v.Current)
	q.Target = "linux-amd64-portable"
	check(t, q, v.NoChange, v.NoTarget)
	q.Action, q.Target, q.Current, q.Preview = v.Publish, "", "", false
	if d := check(t, q, v.Pending, v.ProofMissing); len(d.Missing) == 0 {
		t.Fatal(d)
	}
	q.Action = v.Stage
	check(t, q, v.Deny, v.InvalidSchema)
	q.Action = v.Inspect
	q.Policy.Targets = []string{target, "linux-amd64-portable"}
	digest := q.Policy.Digest()
	slices.Reverse(q.Policy.Targets)
	if q.Policy.Digest() != digest || p.Digest() == digest {
		t.Fatal("unstable scope")
	}
	check(t, q, v.Deny, v.NoTarget)
	r := record("v0.3.0")
	r.Targets = map[string]v.Asset{"linux-amd64-portable": pkg}
	r.Expires = now
	q.Catalog = signed(k, r, record("v0.2.0"))
	check(t, q, v.Deny, v.Expired)
	q.Policy.Targets = []string{target}
	check(t, q, v.Deny, v.TargetMismatch)
	q.Now = time.Time{}
	check(t, q, v.Deny, v.ClockUncertain)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	d, err := (v.Engine{}).Evaluate(ctx, q)
	if !errors.Is(err, context.Canceled) || d.Code != v.Cancelled {
		t.Fatal(d, err)
	}
}
func TestR07Registration(t *testing.T) {
	for _, s := range []string{"con", "nul", "prn", "aux", "lpt1", "com9", "deziro", "deziro-update", "a", "a-", "/tmp", "Aa", "aa.b", "deziro-ui", strings.Repeat("a", 64)} {
		if v.ValidID(s) {
			t.Fatal(s)
		}
	}
	if !v.ValidID("deziro-new") || !v.ValidName("示例 应用 $&") || v.ValidName("test\t") || v.ValidName("a\u202eb") {
		t.Fatal("identity")
	}
	for _, s := range []string{"bad/zip", "..", "con.zip", "CoM1.txt", "trailing."} {
		if v.ValidFile(s) {
			t.Fatal(s)
		}
	}
	key, _, _ := ed25519.GenerateKey(nil)
	b := base64.StdEncoding.EncodeToString(key)
	if _, err := v.PublicKey(b); err != nil {
		t.Fatal(err)
	}
	if _, err := v.PublicKey(b + "\n"); err == nil {
		t.Fatal("noncanonical key")
	}
	for _, s := range []string{"v1", "v1.0", "v1.0.0-01", "v1.2.3+build", "v1.2.3-a..b", "1.2.3", "v01.2.3"} {
		if v.ValidTag(s) {
			t.Fatal(s)
		}
	}
}
func FuzzInspect(f *testing.F) {
	pk, k, _ := ed25519.GenerateKey(nil)
	f.Add(signed(k, record("v1.0.0")))
	f.Add([]byte(`[{"payload":{},"signature":""}]`))
	f.Fuzz(func(t *testing.T, b []byte) {
		q := v.Request{Action: v.Inspect, Policy: v.V1(id, pk), Now: now, Catalog: b}
		d, err := (v.Engine{}).Evaluate(context.Background(), q)
		if err != nil || d.Status == v.Allow && d.ValidUntil == nil {
			t.Fatal(d, err)
		}
	})
}
