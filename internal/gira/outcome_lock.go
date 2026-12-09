package gira

import (
	"fmt"
	"os"
	"time"
)

var outcomeLockTimeout = time.Second

// The persistent file is never removed. The OS releases the lock on close or
// process death, so a delayed writer cannot steal another writer's lock.
func acquireOutcomeLock(path string) (func(), error) {
	lockPath := path + ".lock"
	if err := prepareSafeLocalFile(lockPath); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(outcomeLockTimeout)
	for {
		acquired, err := tryOutcomeFileLock(f)
		if err != nil {
			f.Close()
			return nil, err
		}
		if acquired {
			return func() { unlockOutcomeFile(f); f.Close() }, nil
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, fmt.Errorf("gate outcome lock timeout")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
