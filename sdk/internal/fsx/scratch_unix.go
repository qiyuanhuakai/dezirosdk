//go:build !windows

package fsx

import "os"

// Scratch unlinks the empty, owner-only spool before the caller writes any
// payload. A crash releases the descriptor and leaves no archive behind.
func Scratch() (*os.File, error) {
	f, err := os.CreateTemp("", "dz-read-")
	if err != nil {
		return nil, err
	}
	if err := os.Remove(f.Name()); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}
