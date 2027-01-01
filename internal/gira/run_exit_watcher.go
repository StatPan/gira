package gira

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
)

type runExitWatchInput struct {
	ManifestPath string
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
	manifestPath := fs.String("manifest-path", "", "absolute path to the run manifest")
	runID := fs.String("id", "", "local run id")
	pid := fs.Int("pid", 0, "launched executor process id")
	identity := fs.String("pid-identity", "", "launched executor process identity")
	pollInterval := fs.Duration("poll-interval", time.Second, "process liveness poll interval")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return 2
	}
	input := runExitWatchInput{
		ManifestPath: strings.TrimSpace(*manifestPath),
		RunID:        strings.TrimSpace(*runID),
		PID:          *pid,
		PIDIdentity:  *identity,
		PollInterval: *pollInterval,
	}
	if input.ManifestPath == "" || input.RunID == "" || input.PID <= 0 || input.PollInterval <= 0 {
		return 2
	}
	if err := waitForRunExit(input); err != nil {
		return 1
	}
	return 0
}

func waitForRunExit(input runExitWatchInput) error {
	if input.ManifestPath == "" || input.RunID == "" || input.PID <= 0 {
		return fmt.Errorf("manifest path, run id, and process id are required")
	}
	pollInterval := input.PollInterval
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	for {
		for runProcessRunning(input.PID, input.PIDIdentity) {
			time.Sleep(pollInterval)
		}
		manifest, matched, err := refreshExitedRunAtManifestPath(
			input.ManifestPath,
			input.RunID,
			input.PID,
			input.PIDIdentity,
			time.Now().UTC(),
		)
		if err != nil {
			return err
		}
		if !matched {
			return nil
		}
		if strings.ToLower(strings.TrimSpace(manifest.Status)) != "running" {
			return nil
		}
		// The refresh saw the original process still alive (for example, a
		// transient liveness-probe failure). Keep waiting for its real exit.
		time.Sleep(pollInterval)
	}
}

// refreshExitedRunAtManifestPath refreshes the exact manifest named by the
// launcher, without re-deriving a state root from its (possibly symlinked)
// path. It only writes when the freshly reloaded manifest is still running
// with the recorded process identity, so it cannot overwrite a completed run
// or a different process that reused the run id.
func refreshExitedRunAtManifestPath(manifestPath, runID string, pid int, identity string, now time.Time) (RunManifest, bool, error) {
	manifestPath = strings.TrimSpace(manifestPath)
	if manifestPath == "" || !filepath.IsAbs(manifestPath) || filepath.Base(manifestPath) != "manifest.json" {
		return RunManifest{}, false, fmt.Errorf("run manifest path must be an absolute path to manifest.json")
	}
	if strings.TrimSpace(runID) == "" || pid <= 0 {
		return RunManifest{}, false, fmt.Errorf("run id and process id are required")
	}
	runDirPath := filepath.Dir(manifestPath)
	runDir, err := openRunDirForManifest(RunManifest{ManifestPath: manifestPath})
	if err != nil {
		return RunManifest{}, false, fmt.Errorf("open run directory: %w", err)
	}
	defer runDir.close()
	unlock, err := runDir.lock()
	if err != nil {
		return RunManifest{}, false, fmt.Errorf("lock run directory: %w", err)
	}
	defer unlock()
	if err := verifyAnchoredDirPath(runDir, runDirPath); err != nil {
		return RunManifest{}, false, fmt.Errorf("verify run directory: %w", err)
	}
	manifestFile, err := runDir.openRead("manifest.json")
	if err != nil {
		return RunManifest{}, false, fmt.Errorf("open run manifest: %w", err)
	}
	data, readErr := io.ReadAll(manifestFile)
	closeErr := manifestFile.Close()
	if readErr != nil {
		return RunManifest{}, false, fmt.Errorf("read run manifest: %w", readErr)
	}
	if closeErr != nil {
		return RunManifest{}, false, fmt.Errorf("close run manifest: %w", closeErr)
	}
	var current RunManifest
	if err := json.Unmarshal(data, &current); err != nil {
		return RunManifest{}, false, fmt.Errorf("read run manifest: %w", err)
	}
	if current.RunID != runID {
		return RunManifest{}, false, fmt.Errorf("run manifest run_id %q does not match %q", current.RunID, runID)
	}
	current.ManifestPath = manifestPath
	current.ResultPath = filepath.Join(runDirPath, "result.md")
	if strings.ToLower(strings.TrimSpace(current.Status)) != "running" || current.PID != pid || current.PIDIdentity != identity {
		current.runDir = nil
		return current, false, nil
	}
	current.runDir = runDir
	updated, changed, err := RefreshRunManifest(current, now)
	if err != nil {
		return RunManifest{}, false, err
	}
	if !changed {
		updated.runDir = nil
		return updated, true, nil
	}
	encoded, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		return RunManifest{}, false, fmt.Errorf("encode run manifest: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := runDir.writeFileAtomic("manifest.json", encoded); err != nil {
		return RunManifest{}, false, fmt.Errorf("write run manifest: %w", err)
	}
	updated.runDir = nil
	return updated, true, nil
}
