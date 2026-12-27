package fsx

import "golang.org/x/sys/unix"

func moveNew(from, to string) error {
	return unix.RenamexNp(from, to, unix.RENAME_EXCL)
}
