package gira

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "__verified-run-supervisor" {
		os.Exit(RunVerifiedExecutorSupervisor(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "__run-exit-watcher" {
		os.Exit(RunExitWatcher(os.Args[2:]))
	}
	os.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "1")
	os.Exit(m.Run())
}
