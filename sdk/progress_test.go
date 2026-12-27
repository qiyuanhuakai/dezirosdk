package update

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestProgressDoesNotGrantAccess(t *testing.T) {
	q, key := fixture(t)
	o, err := Select(encode(t, key, release("v1.0.0")), q, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body, action string
		want         verify.Code
	}{
		{data, "", verify.OK},
		{data + "!", "", verify.SizeMismatch},
		{data[:3], "", verify.SizeMismatch},
		{"X" + data[1:], "", verify.DigestMismatch},
		{data, "initial", verify.Cancelled},
		{data, "written", verify.Cancelled},
	} {
		cache := t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		hits := 0
		c := Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			hits++
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(tc.body)), ContentLength: 123456}, nil
		})}
		var seen []TransferProgress
		report := func(p TransferProgress) {
			if p.Written < 0 || p.Written > p.Total || p.Total != int64(len(data)) || len(seen) > 0 && seen[len(seen)-1].Written >= p.Written {
				t.Fatal(p, seen)
			}
			seen = append(seen, p)
			if p.Written == 0 && tc.action == "initial" || p.Written != 0 && tc.action == "written" {
				cancel()
			}
		}
		s, err := c.StageFileWithOptions(ctx, *o, cache, StageOptions{Progress: report})
		cancel()
		if verify.CodeOf(err) != tc.want || (err == nil) != (s != nil) || (hits == 0) != (tc.action == "initial") {
			t.Fatal(tc, seen, err, hits)
		}
		if len(seen) == 0 || seen[0].Written != 0 || len(tc.body) == len(data) && tc.action == "" && seen[len(seen)-1].Written != int64(len(data)) {
			t.Fatal(tc, seen)
		}
		if s != nil {
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if list, err := os.ReadDir(cache); err != nil || len(list) > 0 {
			t.Fatal(err, list)
		}
	}
}
func TestProgressCoalescing(t *testing.T) {
	var seen []TransferProgress
	w := &progressWriter{ctx: t.Context(), w: io.Discard, state: TransferProgress{Total: 5}, report: func(p TransferProgress) { seen = append(seen, p) }}
	w.next = time.Now().Add(time.Hour)
	for range 6 {
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 1 || seen[0].Written != 5 {
		t.Fatal(seen)
	}
}
func TestManagedTargetsOnlyUseTheirOwner(t *testing.T) {
	q, key := fixture(t)
	c := Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected network"); return nil, nil })}
	for _, kind := range []string{"deb", "rpm", "managed"} {
		q.Target = "linux-amd64-" + kind
		r := release("v1.0.0")
		r.Targets = map[string]Asset{q.Target: makeAsset("app."+kind, data)}
		o, err := Select(encode(t, key, r), q, time.Now())
		if err != nil || o == nil {
			t.Fatal(kind, err)
		}
		_, err = c.StageFileWithOptions(t.Context(), *o, t.TempDir(), StageOptions{Progress: func(TransferProgress) { t.Error("unexpected progress") }})
		if verify.CodeOf(err) != verify.ManagedInstall {
			t.Fatal(err)
		}
	}
}
