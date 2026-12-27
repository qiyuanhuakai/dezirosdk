package site

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/promotion"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"github.com/qiyuanhuakai/dezirosdk/sdk/verify/trust"
)

type staging struct {
	didChange, failRead bool
	calls               int
}

func (s *staging) Head() string       { return promotion.Genesis }
func (s *staging) Has(id string) bool { return id == canvas }
func (s *staging) Changed() bool      { return s.didChange }
func (s *staging) Review(_ context.Context, p v.Policy, _ []byte, b *trust.Bundle) (v.Decision, map[string][]byte) {
	if p.ID == canvas && b != nil {
		return promotion.Rejection(p, v.Failure{Code: v.BadSignature}, "trusted_snapshot"), nil
	}
	if s.failRead {
		return promotion.Rejection(p, v.Failure{Code: v.Expired}, "catalog"), nil
	}
	if b != nil {
		s.didChange = true
	}
	until := time.Now().Add(time.Hour)
	d := v.Decision{Subject: v.Subject{ID: p.ID}, Action: v.Publish, PolicyDigest: p.Digest(), Status: v.Allow, Code: v.OK, ValidUntil: &until}
	files := map[string][]byte{"updates/v1/" + p.ID + ".json": []byte(p.ID), "updates/v2/" + p.ID + "/timestamp.json": []byte("checked")}
	return d, files
}
func (s *staging) Finish(_ context.Context, expect string, _ time.Time) (string, error) {
	s.calls++
	if expect == "" {
		return s.Head(), nil
	}
	return strings.Repeat("a", 40), nil
}
func runSite(t *testing.T, o Options, s *staging) Report {
	t.Helper()
	regs, err := registry(o.Root)
	if err != nil {
		t.Fatal(err)
	}
	r, err := releaseBuild(t.Context(), o, regs, Report{Profile: "release", Status: v.Allow, Code: v.OK}, func(context.Context, time.Time) (transaction, error) { return s, nil })
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func TestAtomicV2StageAndRetention(t *testing.T) {
	o, _ := setup(t, product(canvas, "active"), product("second", "active"))
	o.Profile = "release"
	o.Now = time.Now()
	for _, id := range []string{canvas, "second"} {
		write(t, filepath.Join(o.Root, "update-roots", id+".json"), "anchor")
	}
	x := &staging{}
	r := runSite(t, o, x)
	if r.Status != v.Allow || x.calls != 1 || r.Approved != 2 || r.History.Mode != "read" || r.History.Changed {
		t.Fatal(r)
	}
	if raw, err := json.Marshal(r); err != nil || strings.Contains(string(raw), "failedCheck") {
		t.Fatal("failed check on successful read", err)
	}
	for _, id := range []string{canvas, "second"} {
		if got, err := os.ReadFile(filepath.Join(o.Out, "updates", "v2", id, "timestamp.json")); err != nil || string(got) != "checked" {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(file(o.Out, id)); err != nil || string(got) != id {
			t.Fatal(err)
		}
	}
	o.Out = ""
	o.Candidate = t.TempDir()
	o.Promote = promotion.Genesis
	for _, id := range []string{canvas, "second"} {
		for _, name := range []string{"catalog", "targets", "timestamp", "snapshot"} {
			write(t, filepath.Join(o.Candidate, id, name+".json"), "signed")
		}
	}
	y := &staging{}
	r = runSite(t, o, y)
	if r.Status != v.Allow || r.Retained != 1 || r.Approved != 2 || !r.History.Changed || y.calls != 1 || r.Products[0].Rejected.Code != v.BadSignature ||
		r.FailedCheck != "" || r.Products[0].Rejected.FailedCheck != "trusted_snapshot" {
		t.Fatal(r)
	}
	z := &staging{failRead: true}
	r = runSite(t, o, z)
	if r.Status != v.Deny || r.Retained != 0 || z.calls != 0 || r.FailedCheck != "trusted_snapshot" || r.Products[0].PreviousRejected.FailedCheck != "catalog" {
		t.Fatal(r)
	}
	o.Promote = strings.Repeat("a", 40)
	if r := runSite(t, o, z); r.Code != v.CatalogConflict || z.calls != 0 || r.FailedCheck != "release_ledger" {
		t.Fatal(r)
	}
}
func TestBlockKeepsFailureAndCodeTogether(t *testing.T) {
	r := Report{Status: v.Allow}
	pending := promotion.Rejection(v.Policy{}, v.Failure{Code: v.RateLimited}, "public_release")
	r.block(pending)
	if r.Status != v.Pending || r.FailedCheck != "public_release" || len(r.Missing) != 1 {
		t.Fatal(r)
	}
	r.block(promotion.Rejection(v.Policy{}, v.Failure{Code: v.BadSignature}, "signed_tag"))
	r.block(pending)
	if r.Status != v.Deny || r.Code != v.BadSignature || r.FailedCheck != "signed_tag" || len(r.Missing) != 0 {
		t.Fatal(r)
	}
}
func TestReleaseHasNoLegacyOverride(t *testing.T) {
	o, _ := setup(t, product(canvas, "active"))
	o.Profile = "release"
	o.Previous = t.TempDir()
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("previous filesystem treated as ledger")
	}
	o.Previous = ""
	o.Promote = "empty"
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("unconditional commit accepted")
	}
	o.Promote = ""
	o.Candidate = t.TempDir()
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("preview could stage a website")
	}
	o.Profile = "ci"
	if _, err := Build(t.Context(), o); err == nil {
		t.Fatal("loose profile accepted production flags")
	}
}
