package verify_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestReviewIsolation(t *testing.T) {
	pk, k, _ := ed25519.GenerateKey(nil)
	q := v.Request{Action: v.Inspect, Policy: v.V1(id, pk), Catalog: signed(k, record("v1.0.0"), record("v2.0.0-beta.10")), Now: now}
	engine := v.Engine{}
	d, c, err := engine.Review(t.Context(), q)
	if err != nil || d.Status != v.Allow || c == nil {
		t.Fatal(d, err)
	}
	q.Action = v.Discover
	q.Current, q.Target = "v0.1.0", target
	for _, preview := range []bool{true, false} {
		q.Preview = preview
		direct, err := engine.Evaluate(t.Context(), q)
		if err != nil {
			t.Fatal(err)
		}
		selected, reused, err := c.Select(t.Context(), q.Current, target, preview, now, time.Time{})
		if err != nil || !reflect.DeepEqual(reused, direct) {
			t.Fatal(direct, reused, err)
		}
		raw, _ := json.Marshal(selected)
		var forged v.Selection
		if string(raw) != "{}" || json.Unmarshal(raw, &forged) != nil {
			t.Fatal("exposed selection")
		}
		if r, _ := forged.Release(); r.Validate() == nil {
			t.Fatal("recreated an offer from JSON")
		}
		r, host := selected.Release()
		if host != target || r.Version != reused.Subject.Version || r.Targets[target] != pkg {
			t.Fatal("selected inconsistent subject")
		}
		delete(r.Targets, target)
		reused.Subject.Asset.SHA256 = ""
		if r, _ := selected.Release(); r.Targets[target] != pkg {
			t.Fatal("offer mutation via diagnostic data")
		}
	}
	q.Action, q.Current, q.Target = v.Publish, "", ""
	_, pending, err := engine.Review(t.Context(), q)
	if err != nil || len(pending.Records()) != 2 {
		t.Fatal(err)
	}
	if _, bad, _ := pending.Select(t.Context(), "0.1.0", target, false, now, time.Time{}); bad.Status != v.Deny {
		t.Fatal("publication review used as offer")
	}
	pk[0] ^= 1
	clear(q.Catalog)
	records := c.Records()
	delete(records[0].Targets, target)
	clear(records)
	if c.Records()[0].Targets[target] != pkg {
		t.Fatal("view mutated")
	}
	end := now.Add(time.Minute)
	selected, d, err := c.Select(t.Context(), "0.1.0", target, false, now, end)
	if err != nil || d.Status != v.Allow || !d.ValidUntil.Equal(end) {
		t.Fatal(err, d)
	}
	if r, _ := selected.Release(); r.Expires != end || r.Targets[target] != pkg {
		t.Fatal(r)
	}
	if _, d, _ := c.Select(t.Context(), "0.1.0", target, false, end, end); d.Code != v.Expired {
		t.Fatal("stale view")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, d, _ := c.Select(ctx, "0.1.0", target, false, now, end); d.Code != v.Cancelled {
		t.Fatal("cancelled view")
	}
}

func BenchmarkDiscovery(b *testing.B) {
	pk, key, _ := ed25519.GenerateKey(nil)
	records := make([]v.Release, v.MaxRecords)
	for i := range records {
		records[i] = record(fmt.Sprintf("v1.0.%d", i))
	}
	q := v.Request{Action: v.Inspect, Policy: v.V1(id, pk), Catalog: signed(key, records...), Now: now}
	engine := v.Engine{}
	_, c, err := engine.Review(b.Context(), q)
	if err != nil || c == nil {
		b.Fatal(err)
	}
	q.Action, q.Current, q.Target = v.Discover, "0.1.0", target
	b.Run("fresh", func(b *testing.B) {
		for b.Loop() {
			d, err := engine.Evaluate(b.Context(), q)
			if err != nil || d.Status != v.Allow {
				b.Fatal(d, err)
			}
		}
	})
	b.Run("reuse", func(b *testing.B) {
		for b.Loop() {
			_, d, err := c.Select(b.Context(), q.Current, target, false, now, time.Time{})
			if err != nil || d.Status != v.Allow {
				b.Fatal(d, err)
			}
		}
	})
}
