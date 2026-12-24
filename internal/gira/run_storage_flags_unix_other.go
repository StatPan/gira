//go:build unix && !linux

package gira

import "golang.org/x/sys/unix"

func dirHandleFlags() int {
	return unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
}
