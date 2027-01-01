package gira

type processProbeState int

const (
	processProbeRunning processProbeState = iota
	processProbeExited
	processProbeMismatch
	processProbeIndeterminate
)

// RunProcessIdentity captures an opaque platform process-instance identity for
// pid. An empty result means the platform could not provide one.
func RunProcessIdentity(pid int) string {
	return captureProcessIdentity(pid)
}

var runProcessProbe = probeProcess

func processProbeStillRunning(state processProbeState) bool {
	return state == processProbeRunning || state == processProbeIndeterminate
}

func processRunning(pid int, identity string) bool {
	return processProbeStillRunning(runProcessProbe(pid, identity))
}
