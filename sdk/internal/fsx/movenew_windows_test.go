package fsx

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestMoveNewAfterTemporarySharingConflict(t *testing.T) {
	parent := t.TempDir()
	from, to := filepath.Join(parent, "stage"), filepath.Join(parent, "重启 test")
	if err := os.Mkdir(from, 0700); err != nil {
		t.Fatal(err)
	}
	// File.Stat records the file ID while the original path still exists.
	dir, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	original, err := dir.Stat()
	if closeErr := dir.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	src, err := movePath(from)
	if err != nil {
		t.Fatal(err)
	}
	dst, err := movePath(to)
	if err != nil {
		t.Fatal(err)
	}
	// Model a short-lived directory reader without FILE_SHARE_DELETE.
	h, err := windows.CreateFile(src, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.MoveFileEx(src, dst, 0); err != windows.ERROR_ACCESS_DENIED && err != windows.ERROR_SHARING_VIOLATION {
		windows.CloseHandle(h)
		t.Fatal("expected the reader to block the first move", err)
	}
	closed := make(chan error, 1)
	time.AfterFunc(40*time.Millisecond, func() { closed <- windows.CloseHandle(h) })
	moveErr := MoveNew(from, to)
	if closeErr := <-closed; moveErr != nil || closeErr != nil {
		t.Fatal(moveErr, closeErr)
	}
	if moved, err := os.Stat(to); err != nil || !os.SameFile(original, moved) {
		t.Fatal("directory changed", err)
	}
}
