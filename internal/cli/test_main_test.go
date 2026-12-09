package cli

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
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
