//go:build windows

package gira

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func fileSystemIdentity(file *os.File, _ os.FileInfo) string {
	if file == nil {
		return ""
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return ""
	}
	index := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	return fmt.Sprintf("%d:%d", info.VolumeSerialNumber, index)
}
