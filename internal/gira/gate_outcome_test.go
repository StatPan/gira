package gira

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestGateOutcomeConcurrentAppend(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIRA_OUTCOME_DIR", dir)
	t.Setenv("GIRA_GATE_OUTCOMES", "")
	repo := RepoRef{Owner: "owner", Name: "repo"}
	const n = 40
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) { defer wg.Done(); errs <- AppendGateOutcome(repo, GateOutcome{Ticket: i}) }(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.Open(filepath.Join(dir, "owner_repo.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	seen := map[int]bool{}
	for scan.Scan() {
		var r GateOutcome
		if err := json.Unmarshal(scan.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if seen[r.Ticket] {
			t.Fatalf("duplicate ticket %d", r.Ticket)
		}
		seen[r.Ticket] = true
	}
	if err := scan.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != n {
		t.Fatalf("got %d records, want %d", len(seen), n)
	}
}

func TestGateOutcomeLockTimeout(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIRA_OUTCOME_DIR", dir)
	t.Setenv("GIRA_GATE_OUTCOMES", "")
	old := outcomeLockTimeout
	outcomeLockTimeout = 50 * time.Millisecond
	t.Cleanup(func() { outcomeLockTimeout = old })
	path := filepath.Join(dir, "owner_repo.jsonl")
	unlock, err := acquireOutcomeLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	start := time.Now()
	err = AppendGateOutcome(RepoRef{Owner: "owner", Name: "repo"}, GateOutcome{})
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("err=%v elapsed=%v", err, time.Since(start))
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("unexpected outcome file: %v", err)
	}
}
