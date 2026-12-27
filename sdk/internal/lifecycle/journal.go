package lifecycle

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	update "github.com/qiyuanhuakai/dezirosdk/sdk"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/fsx"
	"github.com/qiyuanhuakai/dezirosdk/sdk/internal/safejson"
	v "github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Fixed, non-executable records are the entire "installation" in this lab.
const product = "deziro-lab"
const sample = "example document"

type version struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

var oldVersion = version{product, "v1.0.0"}
var newVersion = version{product, "v1.1.0"}

type data struct {
	Schema int    `json:"schema"`
	Value  string `json:"value"`
}

type phase string

const (
	prepared  phase = "prepared"
	switched  phase = "switched"
	restoring phase = "restoring"
	committed phase = "committed"
	reverted  phase = "rolled_back"
	recovery  phase = "recovery_required"
	deferred  phase = "deferred"
)

type journal struct {
	Schema      int    `json:"schema"`
	Transaction string `json:"transaction"`
	Previous    string `json:"previousSHA256"`
	Candidate   string `json:"candidateSHA256"`
	Data        string `json:"originalDataSHA256"`
	Phase       phase  `json:"phase"`
}

func encode(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	} // Only local, non-recursive fixture structs.
	return append(raw, '\n')
}
func digest(value any) string { return v.Digest(encode(value)) }

type transaction struct {
	dir    string
	record journal
	writer *update.Instance
}

func (t *transaction) put(name string, value any) error {
	if err := t.writer.Current(); err != nil {
		return err
	}
	return fsx.Write(filepath.Join(t.dir, name), encode(value), 0600)
}
func (t *transaction) matches(name, expect string) bool {
	raw, err := fsx.Read(filepath.Join(t.dir, name), limit)
	return err == nil && v.Digest(raw) == expect
}

func (t *transaction) current() error {
	if err := t.writer.Current(); err != nil {
		return err
	}
	b, err := fsx.Read(filepath.Join(t.dir, "journal.json"), limit)
	if err != nil {
		return err
	}
	var saved journal
	if safejson.Decode(b, &saved) != nil || saved != t.record || !v.ValidDigest(saved.Transaction) {
		return v.Failure{Code: v.SessionStale}
	}
	return nil
}

func (t *transaction) advance(next phase) error {
	if err := t.current(); err != nil {
		return err
	}
	state := t.record.Phase
	allowed := state == prepared && (next == switched || next == restoring || next == recovery) ||
		state == switched && (next == restoring || next == recovery) ||
		state == restoring && next == recovery
	if !allowed {
		return v.Failure{Code: v.SessionStale}
	}
	return t.savePhase(next)
}

// A terminal success must originate from the live child, including after
// recovery. A valid journal by itself cannot confirm the new or old service.
func (t *transaction) confirm(child *service, window time.Duration) error {
	if child == nil || child.cmd == nil {
		return unexpected
	}
	if err := t.current(); err != nil {
		return err
	}
	want, next := newVersion, committed
	switch t.record.Phase {
	case switched:
	case restoring:
		want, next = oldVersion, reverted
	default:
		return v.Failure{Code: v.SessionStale}
	}
	if err := child.confirm(want, digest(t.record), window); err != nil {
		return err
	}
	if !heldByService(t.dir) || !t.matches("active.json", digest(want)) || !t.matches("data.json", t.record.Data) {
		return unexpected
	}
	if err := t.current(); err != nil {
		return err
	}
	return t.savePhase(next)
}
func (t *transaction) savePhase(next phase) error {
	changed := t.record
	changed.Phase = next
	if err := t.put("journal.json", changed); err != nil {
		return err
	}
	t.record = changed
	return nil
}

func (t *transaction) initialize() error {
	if err := t.put("active.json", oldVersion); err != nil {
		return err
	}
	if err := t.put("data.json", data{1, sample}); err != nil {
		return err
	}
	return nil
}

// prepare is intentionally private to the synthetic lab. It is not an
// installation permit, and accepts no caller-provided files or commands.
func (t *transaction) prepare(owner *update.Instance) error {
	if err := owner.Current(); err != nil {
		return err
	}
	if !t.matches("active.json", digest(oldVersion)) || !t.matches("data.json", digest(data{1, sample})) {
		return unexpected
	}
	if _, err := os.Lstat(filepath.Join(t.dir, "journal.json")); !errors.Is(err, os.ErrNotExist) {
		return v.Failure{Code: v.SessionStale}
	}
	if err := t.put("backup.json", oldVersion); err != nil {
		return err
	}
	t.record = journal{1, freshID(), digest(oldVersion), digest(newVersion), digest(data{1, sample}), prepared}
	if !t.matches("backup.json", t.record.Previous) {
		return v.Failure{Code: v.DigestMismatch}
	}
	return t.put("journal.json", t.record)
}

// The durable intent precedes the pointer write. Recovery also handles a
// crash after the pointer write but before the switched marker.
func (t *transaction) activate(owner *update.Instance) error {
	if err := owner.Current(); err != nil {
		return err
	}
	if err := t.current(); err != nil {
		return err
	}
	if t.record.Phase != prepared || !t.matches("active.json", t.record.Previous) ||
		!t.matches("backup.json", t.record.Previous) || !t.matches("data.json", t.record.Data) {
		return v.Failure{Code: v.RecoveryRequired}
	}
	if err := t.put("active.json", newVersion); err != nil {
		return err
	}
	return t.advance(switched)
}

func (t *transaction) resume(transactionID string) error {
	if err := t.writer.Current(); err != nil {
		return err
	}
	raw, err := fsx.Read(filepath.Join(t.dir, "journal.json"), limit)
	if err != nil {
		return err
	}
	var x journal
	if safejson.Decode(raw, &x) != nil || x.Schema != 1 || x.Transaction != transactionID || !v.ValidDigest(x.Transaction) ||
		x.Previous != digest(oldVersion) || x.Candidate != digest(newVersion) || x.Data != digest(data{1, sample}) ||
		(x.Phase != prepared && x.Phase != switched && x.Phase != restoring) {
		return v.Failure{Code: v.RecoveryRequired}
	}
	t.record = x
	return nil
}

// Nothing is copied out of a mutable backup. Restore only the exact pinned
// old fixture, after confirming that the backup remains byte-for-byte intact.
func (t *transaction) restore(owner *update.Instance) (string, error) {
	if err := t.current(); err != nil {
		return "", err
	}
	if err := owner.Current(); err != nil {
		return "unknown_owner", t.advance(recovery)
	}
	if !t.matches("backup.json", t.record.Previous) {
		return "invalid_backup", t.advance(recovery)
	}
	if !t.matches("data.json", t.record.Data) {
		return "data_changed", t.advance(recovery)
	}
	if !t.matches("active.json", t.record.Candidate) && !t.matches("active.json", t.record.Previous) {
		return "unknown_active_version", t.advance(recovery)
	}
	if t.record.Phase != restoring {
		if err := t.advance(restoring); err != nil {
			return "", err
		}
	}
	if err := owner.Current(); err != nil {
		return "unknown_owner", t.advance(recovery)
	}
	if err := t.put("active.json", oldVersion); err != nil {
		return "", err
	}
	return "", nil
}
