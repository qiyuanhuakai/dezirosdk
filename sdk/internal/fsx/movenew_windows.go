package fsx

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// Supply absolute extended-length paths for deeply nested workspaces.
func movePath(name string) (*uint16, error) {
	s, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	if len(s) >= 248 && !strings.HasPrefix(s, "\\\\?\\") && !strings.HasPrefix(s, "\\\\.\\") {
		if strings.HasPrefix(s, "\\\\") {
			s = "\\\\?\\UNC\\" + s[2:]
		} else {
			s = "\\\\?\\" + s
		}
	}
	return windows.UTF16PtrFromString(s)
}

func moveNew(from, to string) error {
	src, err := movePath(from)
	if err != nil {
		return err
	}
	dst, err := movePath(to)
	if err != nil {
		return err
	}
	// A reader without FILE_SHARE_DELETE can briefly pin a freshly built
	// directory. Retry for at most 630 ms of backoff. Every attempt still
	// uses a no-replace move, even if another writer races the retry.
	for delay := 10 * time.Millisecond; ; delay *= 2 {
		err = windows.MoveFileEx(src, dst, 0)
		if err != windows.ERROR_ACCESS_DENIED && err != windows.ERROR_SHARING_VIOLATION {
			return err
		}
		if _, e := os.Lstat(to); !os.IsNotExist(e) || delay > 320*time.Millisecond {
			return err
		}
		time.Sleep(delay)
	}
}
