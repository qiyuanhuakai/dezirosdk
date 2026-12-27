package lifecycle

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "__lifecycle-service" {
		os.Exit(Service())
	}
	os.Exit(m.Run())
}
func TestLifecycle(t *testing.T) {
	out := filepath.Join(t.TempDir(), "重启 life cycle")
	r, err := Run(t.Context(), out)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Cases) != 16 || r.Committed != 1 || r.Deferred != 3 || r.RolledBack != 8 || r.Recovery != 4 || r.Installed || r.ProductionReady {
		t.Fatal(r)
	}
	for _, row := range r.Cases {
		root := filepath.Join(out, row.Case)
		if row.Phase == deferred {
			for _, name := range []string{"journal.json", "backup.json"} {
				if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
					t.Fatal(row, name, err)
				}
			}
			if row.Resumed || row.OldStarted || row.Confirmed {
				t.Fatal(row)
			}
			continue
		}
		if row.Resumed != (row.Phase != committed) {
			t.Fatal(row)
		}
		if row.Phase == recovery {
			if row.Confirmed || row.Code != v.RecoveryRequired {
				t.Fatal(row)
			}
			if row.OldStarted != (row.Case == "broken_restore") {
				t.Fatal(row)
			}
		}
		dataBytes, err := fsx.Read(filepath.Join(root, "data.json"), limit)
		if err != nil {
			t.Fatal(err)
		}
		schema := 1
		if row.Case == "changed_schema" {
			schema = 2
		}
		if !bytes.Equal(dataBytes, encode(data{schema, sample})) {
			t.Fatal("overwrote data", row)
		}
		if row.Case == "damaged_backup" {
			original, err := fsx.Read(filepath.Join(root, "backup.json"), limit)
			if err != nil || !bytes.Equal(original, encode(newVersion)) {
				t.Fatal("overwrote changed backup", err)
			}
		}
	}
	b, err := os.ReadFile(filepath.Join(out, "result.json"))
	if err != nil || !bytes.Equal(b, encode(r)) {
		t.Fatal("result missing", err)
	}
	if _, err := Run(t.Context(), out); err == nil {
		t.Fatal("overwrote history")
	}
	if after, err := os.ReadFile(filepath.Join(out, "result.json")); err != nil || !bytes.Equal(b, after) {
		t.Fatal("changed history", err)
	}
}
func TestCancelledAndInvalidOutput(t *testing.T) {
	if _, err := Run(t.Context(), ""); v.CodeOf(err) != v.InvalidSchema {
		t.Fatal(err)
	}
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Run(ctx, filepath.Join(root, "abort")); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if items, err := os.ReadDir(root); err != nil || len(items) != 0 {
		t.Fatal(items, err)
	}
}

func fixture(t *testing.T) (*transaction, *update.Instance) {
	t.Helper()
	dir := t.TempDir()
	writer, err := update.AcquireInstance(dir, writerID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	lease, err := update.AcquireInstance(dir, product)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lease.Close() })
	tx := &transaction{dir: dir, writer: writer}
	if err := tx.initialize(); err != nil {
		t.Fatal(err)
	}
	if err := tx.prepare(lease); err != nil {
		t.Fatal(err)
	}
	return tx, lease
}

func TestTransactionAndRecoveryBoundaries(t *testing.T) {
	t.Run("valid intent without switch", func(t *testing.T) {
		tx, owner := fixture(t)
		if err := tx.prepare(owner); v.CodeOf(err) != v.SessionStale {
			t.Fatal(err)
		}
		if err := tx.advance(committed); v.CodeOf(err) != v.SessionStale {
			t.Fatal("commit before switch", err)
		}
		if err := tx.resume(freshID()); v.CodeOf(err) != v.RecoveryRequired {
			t.Fatal("wrong transaction", err)
		}
		if err := tx.resume(tx.record.Transaction); err != nil {
			t.Fatal(err)
		}
		if reason, err := tx.restore(owner); err != nil || reason != "" || tx.record.Phase != restoring {
			t.Fatal(reason, err)
		}
		if err := tx.resume(tx.record.Transaction); err != nil {
			t.Fatal(err)
		}
		if reason, err := tx.restore(owner); err != nil || reason != "" {
			t.Fatal(reason, err)
		}
		if err := tx.advance(reverted); v.CodeOf(err) != v.SessionStale {
			t.Fatal("no host receipt", err)
		}
		if err := tx.advance(recovery); err != nil {
			t.Fatal(err)
		}
		if err := tx.resume(tx.record.Transaction); v.CodeOf(err) != v.RecoveryRequired {
			t.Fatal("replayed terminal state", err)
		}
		if err := tx.advance(restoring); v.CodeOf(err) != v.SessionStale {
			t.Fatal("reused completed transaction", err)
		}
	})
	t.Run("ownership changed", func(t *testing.T) {
		tx, owner := fixture(t)
		_ = owner.Close()
		if err := tx.activate(owner); v.CodeOf(err) != v.SessionStale || !tx.matches("active.json", digest(oldVersion)) {
			t.Fatal(err)
		}
	})
	t.Run("backup changed before switch", func(t *testing.T) {
		tx, owner := fixture(t)
		if err := tx.put("backup.json", newVersion); err != nil {
			t.Fatal(err)
		}
		if err := tx.activate(owner); v.CodeOf(err) != v.RecoveryRequired || !tx.matches("active.json", digest(oldVersion)) {
			t.Fatal(err)
		}
	})
	t.Run("unrecognized active image", func(t *testing.T) {
		tx, owner := fixture(t)
		if err := tx.activate(owner); err != nil {
			t.Fatal(err)
		}
		other := version{product, "v9.0.0"}
		if err := tx.put("active.json", other); err != nil {
			t.Fatal(err)
		}
		if why, err := tx.restore(owner); err != nil || why != "unknown_active_version" || tx.record.Phase != recovery || !tx.matches("active.json", digest(other)) {
			t.Fatal(why, err)
		}
	})
	t.Run("journal corruption", func(t *testing.T) {
		tx, owner := fixture(t)
		changed := tx.record
		changed.Previous = changed.Candidate
		if err := tx.put("journal.json", changed); err != nil {
			t.Fatal(err)
		}
		if err := tx.resume(tx.record.Transaction); v.CodeOf(err) != v.RecoveryRequired {
			t.Fatal(err)
		}
		if err := tx.activate(owner); v.CodeOf(err) != v.SessionStale {
			t.Fatal(err)
		}
		if !tx.matches("active.json", digest(oldVersion)) {
			t.Fatal("partial switch")
		}
	})
}
