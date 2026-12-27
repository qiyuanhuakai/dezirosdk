//go:build !linux && !darwin && !windows

package update

import "os"

// Opt-in crash recovery requires local OS locks on a supported platform.
func lockCacheFile(*os.File) error { return os.ErrInvalid }
