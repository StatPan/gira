//go:build unix && !linux

package gira

import "golang.org/x/sys/unix"

func dirHandleFlags() int {
	return unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
}

func renameNoReplaceFD(dirFD int, oldName, newName string) error {
	return unix.Renameat(dirFD, oldName, dirFD, newName)
}
