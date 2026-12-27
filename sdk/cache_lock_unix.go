//go:build linux || darwin

package update

import (
	"errors"
	"os"

	"github.com/qiyuanhuakai/dezirosdk/sdk/verify"
	"golang.org/x/sys/unix"
)

// Closing the last handle releases the lock, including on process exit.
func lockCacheFile(f *os.File) error {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) {
		return verify.Failure{Code: verify.CacheBusy}
	}
	return err
}
