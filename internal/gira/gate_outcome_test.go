package gira

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGateOutcomeRecoversStaleLock(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIRA_OUTCOME_DIR", dir)
	t.Setenv("GIRA_GATE_OUTCOMES", "")
	path := filepath.Join(dir, "owner_repo.jsonl.lock")
	if err := os.WriteFile(path, []byte("abandoned"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := AppendGateOutcome(RepoRef{Owner: "owner", Name: "repo"}, GateOutcome{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "owner_repo.jsonl")); err != nil {
		t.Fatal(err)
	}
}
