package update

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
)

// Instance belongs to a cooperating local host, not a release or installer.
// Keep it open through startup, service ownership and final shutdown. A lock
// cannot determine whether an independently installed version uses the same
// file, or whether a migration is reversible.
type Instance struct {
	mu            sync.Mutex
	dir           string
	name          string
	parent, entry os.FileInfo
	file          *os.File
}

// AcquireInstance never waits and never reclaims by PID or age. Callers must
// supply an existing private local directory shared by the old and new host.
// The stable, empty sentinel must not be deleted on exit.
func AcquireInstance(stateDir, id string) (*Instance, error) {
	if stateDir == "" || !verify.ValidID(id) {
		return nil, verify.Failure{Code: verify.InvalidSchema}
	}
	dir, err := filepath.Abs(stateDir)
	if err != nil {
		return nil, storageError()
	}
	parent, err := os.Lstat(dir)
	if err != nil || !parent.IsDir() || runtime.GOOS != "windows" && parent.Mode().Perm()&0022 != 0 {
		return nil, storageError()
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, storageError()
	}
	defer root.Close()
	if current, e := root.Stat("."); e != nil || !os.SameFile(parent, current) {
		return nil, storageError()
	}
	name := id + ".instance.lock"
	old, err := root.Lstat(name)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, storageError()
	}
	if old != nil && (!old.Mode().IsRegular() || old.Size() != 0) {
		return nil, storageError()
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, storageError()
	}
	keep := false
	defer func() {
		if !keep {
			_ = f.Close()
		}
	}()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 || (old != nil && !os.SameFile(old, info)) ||
		runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0 {
		return nil, storageError()
	}
	if err := lockCacheFile(f); err != nil {
		if verify.CodeOf(err) == verify.CacheBusy {
			return nil, verify.Failure{Code: verify.HostBusy}
		}
		return nil, storageError()
	}
	lease := &Instance{dir: dir, name: name, parent: parent, entry: info, file: f}
	if err := lease.Current(); err != nil {
		return nil, err
	}
	keep = true
	return lease, nil
}

// Current rechecks the identity of the locked object and its parent directory.
// Treat any failure as unknown ownership and do not start a second instance.
func (l *Instance) Current() error {
	stale := verify.Failure{Code: verify.SessionStale}
	if l == nil {
		return stale
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return stale
	}
	held, err := l.file.Stat()
	if err != nil || !os.SameFile(held, l.entry) {
		return stale
	}
	directory, err := os.Lstat(l.dir)
	if err != nil || !directory.IsDir() || !os.SameFile(directory, l.parent) {
		return stale
	}
	info, err := os.Lstat(filepath.Join(l.dir, l.name))
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 || !os.SameFile(info, l.entry) {
		return stale
	}
	return nil
}

func (l *Instance) Close() error {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	if err != nil {
		return storageError()
	}
	return nil
}
