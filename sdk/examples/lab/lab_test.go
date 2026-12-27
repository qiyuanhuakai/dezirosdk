package lab

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/rehearsal"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func empty(t *testing.T, parent string) {
	t.Helper()
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
}
func TestOffline(t *testing.T) {
	parent := t.TempDir()
	for range 2 {
		r, err := run(t.Context(), parent, rehearsal.Run)
		if err != nil || !r.Removed || r.First != "v1.0.0" || r.Second != "v2.0.0" || r.ChangedBytes != v.DigestMismatch || r.Rollback != v.CatalogRollback || r.StaleWriter != v.CatalogConflict {
			t.Fatal(r, err)
		}
		empty(t, parent)
	}
}

func TestNoSuccessOnAbort(t *testing.T) {
	for _, step := range []int{0, 1, 3, 5, 6} {
		parent := t.TempDir()
		ctx, cancel := context.WithCancel(t.Context())
		if step == 0 {
			cancel()
		}
		calls := 0
		r, err := run(ctx, parent, func(ctx context.Context, q rehearsal.Request) (rehearsal.Report, error) {
			calls++
			rep, err := rehearsal.Run(ctx, q)
			if calls == step {
				cancel()
			}
			if step == 6 && calls == 5 {
				rep.Revision = "mismatch"
			}
			return rep, err
		})
		cancel()
		want := error(context.Canceled)
		if step == 6 {
			want = unexpected
		}
		if !errors.Is(err, want) || r != (Result{}) || calls != min(step, 5) {
			t.Fatal(step, calls, r, err)
		}
		empty(t, parent)
	}
}
