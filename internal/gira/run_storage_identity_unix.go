//go:build unix

package gira

import (
	"fmt"
	"os"
	"syscall"
)

func fileSystemIdentity(_ *os.File, info os.FileInfo) string {
	if info == nil {
		return ""
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}
