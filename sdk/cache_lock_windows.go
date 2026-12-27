package update

import (
	"errors"
	"os"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/sys/windows"
)

// The file is a stable, empty sentinel. A byte-range lock is owned by the
// handle, not the mere existence of the sentinel on disk.
func lockCacheFile(f *os.File) error {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return verify.Failure{Code: verify.CacheBusy}
	}
	return err
}
