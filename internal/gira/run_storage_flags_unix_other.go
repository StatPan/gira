//go:build unix && !linux

package gira

import "golang.org/x/sys/unix"

func dirHandleFlags() int {
	return unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
}

func renameNoReplaceFD(dirFD int, oldName, newName string) error {
	if err := unix.Linkat(dirFD, oldName, dirFD, newName, 0); err != nil {
		return err
	}
	return unix.Unlinkat(dirFD, oldName, 0)
}
