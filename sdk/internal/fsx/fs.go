// Package fsx contains small bounded-file and commit helpers for kit tools.
package fsx

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

var ErrTooLarge = errors.New("file exceeds limit")

func Read(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular file")
	}
	if info.Size() > limit {
		return nil, ErrTooLarge
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) || opened.Size() != info.Size() {
		return nil, errors.New("file changed before reading")
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, ErrTooLarge
	}
	if int64(len(raw)) != opened.Size() {
		return nil, errors.New("file changed while reading")
	}
	return raw, nil
}

// Write flushes the completed file before replacing the previous version.
func Write(path string, b []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".dz-tmp-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(mode); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}

// Lock is deliberately fail-closed after a crash. A stale lock needs operator
// review. No timer may reclaim a still-running publisher's lock.
func Lock(filename string) (func(), error) {
	f, err := os.OpenFile(filename, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, fmt.Errorf("cannot acquire exclusive lock: %w", err)
	}
	created, err := f.Stat()
	if ce := f.Close(); err == nil {
		err = ce
	}
	if err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() {
		if current, err := os.Lstat(filename); err == nil && current.Mode().IsRegular() && os.SameFile(created, current) {
			_ = os.Remove(filename)
		}
	}), nil
}

// MoveNew publishes a file or directory only if the destination is absent.
// A preflight Lstat alone would still allow a racing creator to lose its file.
func MoveNew(from, to string) error {
	if err := moveNew(from, to); err != nil {
		return &os.LinkError{Op: "move-new", Old: from, New: to, Err: err}
	}
	return nil
}

// FreshDir assembles a complete directory beside the destination and commits
// only when the destination does not already exist. Writers use the same lock.
func FreshDir(dst string, build func(string) error) error {
	parent := filepath.Dir(dst)
	unlock, err := Lock(dst + ".dz-lock")
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		return fmt.Errorf("destination is not new: %s", dst)
	}
	tmp, err := os.MkdirTemp(parent, ".dz-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := build(tmp); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		return errors.New("destination appeared during build")
	}
	return MoveNew(tmp, dst)
}
