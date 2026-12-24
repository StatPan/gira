//go:build !unix && !windows

package gira

import "os"

func fileSystemIdentity(*os.File, os.FileInfo) string { return "" }
