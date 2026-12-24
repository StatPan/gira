package gira

// RunProcessIdentity captures an opaque platform process-instance identity for
// pid. An empty result means the platform could not provide one.
func RunProcessIdentity(pid int) string {
	return captureProcessIdentity(pid)
}
