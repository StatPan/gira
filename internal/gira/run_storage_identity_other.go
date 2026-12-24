//go:build !unix

package gira

import "os"

func fileSystemIdentity(info os.FileInfo) string { return "" }
