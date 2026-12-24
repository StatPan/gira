//go:build !unix && !windows

package gira

import (
	"errors"
	"os"
)

func lockRunDirectoryFile(*os.File) error {
	return errors.New("run directory locking is unsupported on this platform")
}

func unlockRunDirectoryFile(*os.File) {}
