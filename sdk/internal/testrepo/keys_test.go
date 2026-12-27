package testrepo

import (
	"bytes"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

func TestExercise(t *testing.T) {
	const id = "demo-editor"
	const target = "windows-amd64-portable"
	now := time.Now().UTC()
	for _, c := range []struct {
		id      string
		targets []string
	}{
		{"dezirclip", []string{target}}, {id, nil}, {id, []string{"windows-amd64-setup"}}, {id, []string{target, target}}, {"../other", []string{target}},
	} {
		if _, err := New(c.id, c.targets, now); err == nil {
			t.Fatal(c)
		}
	}
	e, err := New(id, []string{target}, now)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	root, err := e.Anchor()
	if err != nil {
		t.Fatal(err)
	}
	p := e.Policy()
	p.Key[0] ^= 1
	p.Targets[0] = "bad"
	if p.Digest() == e.Policy().Digest() {
		t.Fatal("policy alias")
	}
	config := trust.Config{InitialRoot: root, Policy: e.Policy(), StateDir: t.TempDir()}
	f := trust.BoundAsset{Asset: v.Asset{Name: "entry.zip", Size: 4, SHA256: v.Digest([]byte("test"))}, Binding: trust.Binding{
		Schema: 1, ID: id, Repo: v.Owner + id, Component: "app", Variant: "native", Owner: "user", Version: "v1.0.0", Target: target, Revision: strings.Repeat("b", 40), Entry: "entry.exe",
	}}
	for _, edit := range []func(*trust.BoundAsset){
		func(a *trust.BoundAsset) { a.Binding.ID = "other" },
		func(a *trust.BoundAsset) { a.Binding.Revision = "not-a-revision" },
		func(a *trust.BoundAsset) { a.Binding.Entry = "../file" },
		func(a *trust.BoundAsset) { a.Binding.Owner = "system" },
		func(a *trust.BoundAsset) { a.Binding.Target = "windows-arm64-portable" },
		func(a *trust.BoundAsset) { a.Binding.Version = "1.0.0" },
		func(a *trust.BoundAsset) { a.Asset.Size = 0 },
	} {
		changed := f
		edit(&changed)
		if _, err := e.Snapshot(1, []trust.BoundAsset{changed}); err == nil {
			t.Fatal(changed)
		}
	}
	if _, err := e.Snapshot(1, []trust.BoundAsset{f, f}); err == nil {
		t.Fatal("duplicate")
	}
	bundle, err := e.Snapshot(1, []trust.BoundAsset{f})
	if err != nil {
		t.Fatal(err)
	}
	verified, err := config.Refresh(t.Context(), bundle, now)
	if err != nil {
		t.Fatal(err)
	}
	bound, err := verified.Bound(f.Binding.Version, target, now)
	if err != nil || bound != f {
		t.Fatal(bound, err)
	}
	bound.Asset.Name = "other.zip"
	if got, err := verified.Bound(f.Binding.Version, target, now); err != nil || got != f {
		t.Fatal("identity mutated")
	}
	if _, err := verified.Bound("v2.0.0", target, now); v.CodeOf(err) != v.NoTarget {
		t.Fatal(err)
	}
	if _, err := verified.Bound("v1.0.0", target, now.Add(5*time.Hour)); v.CodeOf(err) != v.Expired {
		t.Fatal(err)
	}
	other, err := New(id, []string{target}, now)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if bytes.Equal(e.Policy().Key, other.Policy().Key) {
		t.Fatal("reused key")
	}
	alt, err := other.Snapshot(2, []trust.BoundAsset{f})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Refresh(t.Context(), alt, now); err == nil {
		t.Fatal("accepted second exercise's key")
	}
	priv := e.keys["root"]
	e.Close()
	if !bytes.Equal(priv, make([]byte, len(priv))) {
		t.Fatal("retained signing material")
	}
	if _, err := e.Snapshot(2, []trust.BoundAsset{f}); err == nil {
		t.Fatal("signed after close")
	}
	if _, err := e.Anchor(); err == nil {
		t.Fatal("created anchor after close")
	}
}

func TestCompleteMatrixRequired(t *testing.T) {
	const id = "demo-editor"
	e, err := New(id, []string{"linux-amd64-portable", "linux-arm64-portable"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	a := trust.BoundAsset{Asset: v.Asset{Name: "app.tar.gz", Size: 1, SHA256: v.Digest([]byte("x"))}, Binding: trust.Binding{
		Schema: 1, ID: id, Repo: v.Owner + id, Component: "app", Variant: "native", Owner: "user", Version: "v1.0.0", Target: "linux-amd64-portable", Revision: strings.Repeat("b", 40), Entry: "app",
	}}
	if _, err := e.Snapshot(1, []trust.BoundAsset{a}); v.CodeOf(err) != v.ProofMissing {
		t.Fatal(err)
	}
}
