package signing

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

func TestUserVault(t *testing.T) {
	s := vault{filepath.Join(t.TempDir(), "test signing")}
	now := time.Now().UTC()
	if err := s.init(now); err != nil {
		t.Fatal("init", err)
	}
	if err := s.init(now); err == nil {
		t.Fatal("replaced trust root")
	}
	pub, err := s.public()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(s.home(), "root"), filepath.Join(s.home(), "detached")); err != nil {
		t.Fatal(err)
	}
	keys, err := s.dailyKeys()
	if err != nil {
		t.Fatal(err)
	}
	defer keys.close()
	if len(keys) != 4 || keys["root"] != nil {
		t.Fatal("daily issue accessed offline key")
	}
	blob, err := os.ReadFile(keyFile(s.home(), "catalog"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(blob, keys["catalog"].Seed()) {
		t.Fatal("plaintext key persisted")
	}
	if _, err = protection("timestamp", blob, false); err == nil {
		t.Fatal("role confusion")
	}
	blob[len(blob)-1] ^= 1
	if _, err = protection("catalog", blob, false); err == nil {
		t.Fatal("changed sealed material")
	}
	var files []trust.BoundAsset
	for _, target := range targets {
		files = append(files, trust.BoundAsset{Binding: trust.Binding{Schema: 1, ID: ID, Repo: v.Owner + ID, Component: "app", Variant: "native", Owner: "user", Version: "v1.0.0", Revision: strings.Repeat("1", 40), Target: target, Entry: "canvas"}, Asset: v.Asset{Name: target + ".zip", Size: 44, SHA256: v.Digest([]byte(target))}})
	}
	b, err := keys.issue(1, now, files)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := trust.Publication(t.Context(), pub.Policy, pub.Anchor, b, nil, now)
	if err != nil || len(plan.Assets) != 6 || !plan.ValidUntil.Equal(now.Truncate(time.Second).Add(30*24*time.Hour)) {
		t.Fatal(err, plan.ValidUntil)
	}
	if _, err = keys.issue(2, now, files[:5]); err == nil {
		t.Fatal("incomplete matrix")
	}
	if _, err = trust.Publication(t.Context(), pub.Policy, pub.Anchor, b, nil, plan.ValidUntil); v.CodeOf(err) != v.Expired {
		t.Fatal(err)
	}
	// Losing a monthly signing window must not require a new trust anchor.
	// A fresh role set can recover the same artifacts with the root detached.
	prior := &trust.Prior{Checkpoint: plan.Checkpoint, Observed: now}
	after := plan.ValidUntil.Add(time.Hour)
	next, err := keys.issue(2, after, files)
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := trust.Publication(t.Context(), pub.Policy, pub.Anchor, next, prior, after)
	if err != nil || !renewed.ValidUntil.After(after) || renewed.Checkpoint.History.Timestamp.Version != 2 ||
		renewed.Checkpoint.Identities["v1.0.0"] != plan.Checkpoint.Identities["v1.0.0"] {
		t.Fatal("same release renewal", err)
	}
	files[0].Asset.SHA256 = v.Digest([]byte("replaced"))
	replaced, err := keys.issue(3, after, files)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = trust.Publication(t.Context(), pub.Policy, pub.Anchor, replaced, prior, after); v.CodeOf(err) != v.VersionConflict {
		t.Fatal("same-tag replacement on renewal", err)
	}
}

func TestReservationSurvivesAbandonedExport(t *testing.T) {
	s := vault{t.TempDir()}
	dir := filepath.Join(s.base, "reservations")
	if err := restricted(dir, true); err != nil {
		t.Fatal(err)
	}
	id := v.Digest([]byte("original"))
	if seq, err := s.reserve(dir, nil, "v1.0.0", id); seq != 1 || err != nil {
		t.Fatal(seq, err)
	}
	if _, err := s.reserve(dir, nil, "v1.0.0", v.Digest([]byte("replacement"))); v.CodeOf(err) != v.VersionConflict {
		t.Fatal("changed identity", err)
	}
	if seq, err := s.reserve(dir, nil, "v1.0.0", id); seq != 2 || err != nil {
		t.Fatal("reused sequence", seq, err)
	}
	prior := &trust.Prior{}
	prior.Checkpoint.History.Snapshot.Version = 8
	if seq, err := s.reserve(dir, prior, "v1.0.0", id); seq != 9 || err != nil {
		t.Fatal("ignored remote progress", seq, err)
	}
}
