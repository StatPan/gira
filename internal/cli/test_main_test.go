package cli

import (
	"os"
	"testing"

	"github.com/StatPan/gira/internal/gira"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "__verified-run-supervisor" {
		os.Exit(gira.RunVerifiedExecutorSupervisor(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "__run-exit-watcher" {
		os.Exit(gira.RunExitWatcher(os.Args[2:]))
	}
	os.Setenv("GIRA_DEV_PR_GRAPHQL_FALLBACK", "1")
	dir, err := os.MkdirTemp("", "gira-outcomes-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("GIRA_OUTCOME_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
