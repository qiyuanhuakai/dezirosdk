package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

type Result struct {
	Case       string `json:"case"`
	Phase      phase  `json:"phase"`
	Code       v.Code `json:"code"`
	Reason     string `json:"reason"`
	Active     string `json:"activeVersion"`
	OldStarted bool   `json:"restoredHostStarted"`
	Confirmed  bool   `json:"healthConfirmed"`
	Resumed    bool   `json:"journalReopened"`
}

type Report struct {
	Schema          int      `json:"schema"`
	Scope           string   `json:"scope"`
	Cases           []Result `json:"cases"`
	Committed       int      `json:"committed"`
	RolledBack      int      `json:"rolledBack"`
	Recovery        int      `json:"recoveryRequired"`
	Deferred        int      `json:"deferred"`
	Installed       bool     `json:"installed"`
	ProductionReady bool     `json:"productionReady"`
}

var cases = []struct {
	name   string
	want   phase
	reason string
}{
	{"healthy", committed, "healthy"},
	{"no_consent", deferred, "consent_required"},
	{"managed", deferred, "managed_install"},
	{"old_busy", deferred, "host_busy"},
	{"crash", reverted, "crash"},
	{"timeout", reverted, "timeout"},
	{"stale", reverted, "stale"},
	{"wrong_process", reverted, "wrong_process"},
	{"wrong_image", reverted, "wrong_image"},
	{"wrong_version", reverted, "wrong_version"},
	{"unhealthy", reverted, "unhealthy"},
	{"interrupted", reverted, "interrupted"},
	{"new_busy", recovery, "unknown_owner"},
	{"changed_schema", recovery, "data_changed"},
	{"damaged_backup", recovery, "invalid_backup"},
	{"broken_restore", recovery, "restored_host_unhealthy"},
}

func Run(ctx context.Context, out string) (Report, error) {
	r := Report{Schema: 1, Scope: "isolated_local_service_with_synthetic_versions"}
	if out == "" {
		return Report{}, v.Failure{Code: v.InvalidSchema}
	}
	err := fsx.FreshDir(filepath.Clean(out), func(dir string) error {
		for _, scenario := range cases {
			if err := ctx.Err(); err != nil {
				return err
			}
			base := filepath.Join(dir, scenario.name)
			if err := os.Mkdir(base, 0700); err != nil {
				return err
			}
			row, err := exercise(ctx, base, scenario.name)
			if err != nil {
				return fmt.Errorf("scenario %s failed (%s)", scenario.name, v.CodeOf(err))
			}
			row.Case = scenario.name
			if row.Phase != scenario.want || row.Reason != scenario.reason || row.OldStarted != (row.Phase == reverted || scenario.name == "broken_restore") ||
				row.Confirmed != (row.Phase == committed || row.Phase == reverted) {
				return unexpected
			}
			switch row.Phase {
			case committed:
				r.Committed++
			case reverted:
				r.RolledBack++
			case deferred:
				r.Deferred++
			case recovery:
				r.Recovery++
			default:
				return unexpected
			}
			if row.Phase == deferred || row.OldStarted {
				row.Active = oldVersion.Version
			} else {
				row.Active = newVersion.Version
			}
			if !(&transaction{dir: base}).matches("active.json", digest(version{product, row.Active})) {
				return unexpected
			}
			// No simulated service or writer is allowed to survive an exercise.
			for _, id := range []string{product, writerID} {
				l, err := update.AcquireInstance(base, id)
				if err != nil {
					return err
				}
				if err := l.Close(); err != nil {
					return err
				}
			}
			r.Cases = append(r.Cases, row)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return fsx.Write(filepath.Join(dir, "result.json"), encode(r), 0600)
	})
	if err != nil {
		return Report{}, err
	}
	return r, nil
}

const writerID = "deziro-lab-coordinator"

func heldByService(dir string) bool {
	observer, err := update.AcquireInstance(dir, product)
	if err == nil {
		_ = observer.Close()
		return false
	}
	return v.CodeOf(err) == v.HostBusy
}

func exercise(ctx context.Context, base, name string) (Result, error) {
	result := Result{Code: v.OK}
	l, err := update.AcquireInstance(base, writerID)
	if err != nil {
		return result, err
	}
	tx := transaction{dir: base, writer: l}
	defer func() { _ = tx.writer.Close() }()
	if err := tx.initialize(); err != nil {
		return result, err
	}
	// An overlapping coordinator must not enter, even for the same target.
	other, err := update.AcquireInstance(base, writerID)
	if v.CodeOf(err) != v.HostBusy {
		_ = other.Close()
		return result, unexpected
	}
	switch name {
	case "managed":
		return Result{Phase: deferred, Code: v.ManagedInstall, Reason: "managed_install"}, nil
	case "no_consent":
		return Result{Phase: deferred, Code: v.ConsentRequired, Reason: "consent_required"}, nil
	}
	owner, err := update.AcquireInstance(base, product)
	if err != nil {
		return result, err
	}
	defer owner.Close()
	if name == "old_busy" {
		if err := owner.Close(); err != nil {
			return result, err
		}
		old, err := start(ctx, base, "")
		if err != nil {
			return result, err
		}
		defer old.stop()
		if old.confirm(oldVersion, "", time.Second*5) != nil || !heldByService(base) {
			return result, unexpected
		}
		return Result{Phase: deferred, Code: v.HostBusy, Reason: "host_busy"}, nil
	}
	if err := tx.prepare(owner); err != nil {
		return result, err
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if name == "interrupted" {
		result.Reason = "interrupted"
		// Model losing the coordinator between pointer and journal writes.
		if err := tx.put("active.json", newVersion); err != nil {
			return result, err
		}
	} else if err := tx.activate(owner); err != nil {
		return result, err
	}
	if err := owner.Close(); err != nil {
		return result, err
	}

	if name != "interrupted" {
		fault := name
		switch name {
		case "healthy":
			fault = ""
		case "changed_schema":
			if err := tx.put("data.json", data{2, sample}); err != nil {
				return result, err
			}
			fault = ""
		case "damaged_backup":
			if err := tx.put("backup.json", newVersion); err != nil {
				return result, err
			}
			fault = "unhealthy"
		case "new_busy", "broken_restore":
			fault = "unhealthy"
		}
		child, err := start(ctx, base, fault)
		if err != nil {
			return result, err
		}
		defer child.stop()
		window := 5 * time.Second
		if name == "timeout" {
			window = 100 * time.Millisecond
		}
		err = tx.confirm(child, window)
		if err == nil {
			if err := child.stop(); err != nil {
				return result, err
			}
			result.Phase, result.Confirmed, result.Reason = committed, true, "healthy"
			return result, nil
		}
		switch err {
		case timedOut:
			result.Reason = "timeout"
		case staleReceipt:
			result.Reason = "stale"
		case wrongVersion:
			result.Reason = "wrong_version"
		case wrongImage:
			result.Reason = "wrong_image"
		case wrongProcess:
			result.Reason = "wrong_process"
		case unhealthy:
			result.Reason = "unhealthy"
		default:
			if name != "crash" {
				return result, unexpected
			}
		}
		// A non-responsive instance may still own its database and service.
		// Only fixtures with an observed exit are eligible for rollback.
		if name != "new_busy" {
			stopErr := child.stop()
			if name == "crash" {
				var status interface{ ExitCode() int }
				if !errors.As(stopErr, &status) || status.ExitCode() != 7 {
					return result, unexpected
				}
				result.Reason = "crash"
			} else if stopErr != nil {
				return result, stopErr
			}
		}
	}
	// Drop all transient decisions and recover with a new coordinator.
	id := tx.record.Transaction
	if err := tx.writer.Close(); err != nil {
		return result, err
	}
	writer, err := update.AcquireInstance(base, writerID)
	if err != nil {
		return result, err
	}
	tx = transaction{dir: base, writer: writer}
	if err := tx.resume(id); err != nil {
		return result, err
	}
	result.Resumed = true
	if err := ctx.Err(); err != nil {
		return result, err
	}
	guard, err := update.AcquireInstance(base, product)
	if err != nil && v.CodeOf(err) != v.HostBusy {
		return result, err
	}
	defer guard.Close()
	reason, err := tx.restore(guard)
	if err != nil {
		return result, err
	}
	if tx.record.Phase == recovery {
		result.Phase, result.Reason, result.Code = recovery, reason, v.RecoveryRequired
		return result, nil
	}
	if err := guard.Close(); err != nil {
		return result, err
	}
	fault := ""
	if name == "broken_restore" {
		fault = "unhealthy"
	}
	old, err := start(ctx, base, fault)
	if err != nil {
		return result, err
	}
	defer old.stop()
	result.OldStarted = true
	if tx.confirm(old, 5*time.Second) != nil {
		result.Phase, result.Reason, result.Code = recovery, "restored_host_unhealthy", v.RecoveryRequired
		return result, tx.advance(recovery)
	}
	if err := old.stop(); err != nil {
		return result, err
	}
	result.Phase, result.OldStarted, result.Confirmed = reverted, true, true
	return result, nil
}
