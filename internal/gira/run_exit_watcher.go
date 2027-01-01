package gira

import (
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
)

type runExitWatchInput struct {
	StateRoot    string
	RunID        string
	PID          int
	PIDIdentity  string
	PollInterval time.Duration
}

// RunExitWatcher is the hidden entry point for the detached process that
// waits for an executed run to exit and then persists its refreshed status.
func RunExitWatcher(args []string) int {
	fs := flag.NewFlagSet("gira __run-exit-watcher", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateRoot := fs.String("state-root", "", "private Gira state root")
	runID := fs.String("id", "", "local run id")
	pid := fs.Int("pid", 0, "launched executor process id")
	identity := fs.String("pid-identity", "", "launched executor process identity")
	pollInterval := fs.Duration("poll-interval", time.Second, "process liveness poll interval")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return 2
	}
	input := runExitWatchInput{
		StateRoot:    *stateRoot,
		RunID:        strings.TrimSpace(*runID),
		PID:          *pid,
		PIDIdentity:  *identity,
		PollInterval: *pollInterval,
	}
	if input.RunID == "" || input.PID <= 0 || input.PollInterval <= 0 {
		return 2
	}
	if err := waitForRunExit(input); err != nil {
		return 1
	}
	return 0
}

func waitForRunExit(input runExitWatchInput) error {
	if input.RunID == "" || input.PID <= 0 {
		return fmt.Errorf("run id and process id are required")
	}
	pollInterval := input.PollInterval
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	for processRunning(input.PID, input.PIDIdentity) {
		time.Sleep(pollInterval)
	}
	report, err := BuildRunStatusReport(RunSelectInput{
		RunID:     input.RunID,
		StateRoot: input.StateRoot,
	})
	if err != nil {
		return err
	}
	if report.Manifest == nil {
		return fmt.Errorf("run %q was not found", input.RunID)
	}
	return nil
}
