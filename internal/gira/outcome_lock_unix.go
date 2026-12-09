//go:build unix

package gira

import (
	"errors"
	"golang.org/x/sys/unix"
	"os"
)

func tryOutcomeFileLock(f *os.File) (bool, error) {
	err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if errors.Is(err, unix.EWOULDBLOCK) || errors.Is(err, unix.EAGAIN) {
		return false, nil
	}
	return err == nil, err
}
func unlockOutcomeFile(f *os.File) { _ = unix.Flock(int(f.Fd()), unix.LOCK_UN) }
