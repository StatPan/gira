package gira

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// GateOutcome is a local, append-only observation, not an audit ledger entry.
type GateOutcome struct {
	SchemaVersion string   `json:"schema_version"`
	TS            string   `json:"ts"`
	Version       string   `json:"version"`
	Command       string   `json:"command"`
	Mode          string   `json:"mode"`
	Repo          string   `json:"repo"`
	Ticket        int      `json:"ticket"`
	PR            int      `json:"pr"`
	HeadSHA       string   `json:"head_sha"`
	Decision      string   `json:"decision"`
	Blockers      []string `json:"blockers"`
	Actor         string   `json:"actor"`
	Execution     string   `json:"execution"`
	ErrorKind     string   `json:"error_kind,omitempty"`
	Merged        bool     `json:"merged"`
}

func AppendGateOutcome(repo RepoRef, record GateOutcome) error {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("GIRA_GATE_OUTCOMES")), "off") {
		return nil
	}
	dir := os.Getenv("GIRA_OUTCOME_DIR")
	if dir == "" {
		if state := os.Getenv("XDG_STATE_HOME"); state != "" {
			dir = filepath.Join(state, "gira", "outcomes")
		} else {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			dir = filepath.Join(home, ".local", "state", "gira", "outcomes")
		}
	}
	record.SchemaVersion = "gate-outcome/v1"
	record.TS = time.Now().UTC().Format(time.RFC3339)
	record.Version = BuildVersionInfo().Version
	record.Actor = strings.TrimSpace(os.Getenv("USER"))
	if record.Actor == "" {
		record.Actor = "unknown"
	}
	if record.Blockers == nil {
		record.Blockers = []string{}
	}
	path := filepath.Join(dir, fmt.Sprintf("%s_%s.jsonl", repo.Owner, repo.Name))
	if err := prepareSafeLocalFile(path); err != nil {
		return err
	}
	unlock, err := acquireOutcomeLock(path)
	if err != nil {
		return err
	}
	defer unlock()
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return appendSafeLocalFile(path, append(data, '\n'), 0600)
}

// Recover only old regular lock files; never follow or remove a symlink.
func acquireOutcomeLock(path string) (func(), error) {
	unlock, err := acquireAuditLock(path)
	if err == nil {
		return unlock, nil
	}
	lock := path + ".lock"
	info, statErr := os.Lstat(lock)
	if statErr != nil || !info.Mode().IsRegular() || time.Since(info.ModTime()) < 30*time.Second {
		return nil, err
	}
	if removeErr := os.Remove(lock); removeErr != nil {
		return nil, removeErr
	}
	return acquireAuditLock(path)
}
