//go:build !unix && !windows

package gira

import (
	"fmt"
	"os"
)

func tryOutcomeFileLock(*os.File) (bool, error) {
	return false, fmt.Errorf("gate outcome locking is unsupported on this platform")
}
func unlockOutcomeFile(*os.File) {}
