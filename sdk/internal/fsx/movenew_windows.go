package fsx

import (
	"golang.org/x/sys/windows"
	"path/filepath"
	"strings"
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
	return windows.MoveFileEx(src, dst, 0)
}
