//go:build !linux && !darwin && !windows

package fsx

import "errors"

// New-output commits require exclusive rename support.
func moveNew(from, to string) error { return errors.ErrUnsupported }
