//go:build !unix

package runbinding

import "os"

func openInstructionFileNonblocking(path string) (*os.File, error) {
	return os.Open(path)
}
