package gira

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/StatPan/gira/pkg/runbinding"
)

type runExitWatchInput struct {
	ManifestPath string
	DirectoryID  string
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
	manifestPath := fs.String("manifest-path", "", "absolute physical path to the run manifest")
	dirIdentity := fs.String("dir-identity", "", "launch-time run directory identity")
	runID := fs.String("id", "", "local run id")
	pid := fs.Int("pid", 0, "launched executor process id")
	identity := fs.String("pid-identity", "", "launched executor process identity")
	pollInterval := fs.Duration("poll-interval", time.Second, "process liveness poll interval")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return 2
	}
	input := runExitWatchInput{
		ManifestPath: strings.TrimSpace(*manifestPath),
		DirectoryID:  strings.TrimSpace(*dirIdentity),
		RunID:        strings.TrimSpace(*runID),
		PID:          *pid,
		PIDIdentity:  *identity,
		PollInterval: *pollInterval,
	}
	if input.ManifestPath == "" || input.DirectoryID == "" || input.RunID == "" || input.PID <= 0 || input.PollInterval <= 0 {
		return 2
	}
	if err := waitForRunExit(input); err != nil {
		return 1
	}
	return 0
}

func waitForRunExit(input runExitWatchInput) error {
	if input.ManifestPath == "" || input.DirectoryID == "" || input.RunID == "" || input.PID <= 0 {
		return fmt.Errorf("manifest path, directory identity, run id, and process id are required")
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
			input.DirectoryID,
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

// PrepareRunExitWatcher resolves the manifest path to the physical run
// directory, verifies the published manifest belongs to the run, and returns
// the physical manifest path plus the launch-time directory identity. The
// watcher checks that identity before refreshing so replacing the directory
// at the same path cannot redirect a write.
func PrepareRunExitWatcher(manifest RunManifest) (string, string, error) {
	manifestPath := strings.TrimSpace(manifest.ManifestPath)
	if manifestPath == "" || !filepath.IsAbs(manifestPath) || filepath.Base(manifestPath) != "manifest.json" {
		return "", "", fmt.Errorf("run manifest path must be an absolute path to manifest.json")
	}
	runID := strings.TrimSpace(manifest.RunID)
	if runID == "" {
		return "", "", fmt.Errorf("run id is required")
	}
	physicalRunDir, err := runbinding.ResolveTargetPath(filepath.Dir(manifestPath))
	if err != nil {
		return "", "", fmt.Errorf("resolve run directory: %w", err)
	}
	runDir, err := openVerifiedExistingDirPath(physicalRunDir)
	if err != nil {
		return "", "", fmt.Errorf("open run directory: %w", err)
	}
	defer runDir.close()
	dirIdentity := runDir.identityString()
	if dirIdentity == "" {
		return "", "", fmt.Errorf("run directory identity is unavailable")
	}
	manifestFile, err := runDir.openRead("manifest.json")
	if err != nil {
		return "", "", fmt.Errorf("open published run manifest: %w", err)
	}
	data, readErr := io.ReadAll(manifestFile)
	closeErr := manifestFile.Close()
	if readErr != nil {
		return "", "", fmt.Errorf("read published run manifest: %w", readErr)
	}
	if closeErr != nil {
		return "", "", fmt.Errorf("close published run manifest: %w", closeErr)
	}
	var published RunManifest
	if err := json.Unmarshal(data, &published); err != nil {
		return "", "", fmt.Errorf("read published run manifest: %w", err)
	}
	if published.RunID != runID {
		return "", "", fmt.Errorf("published run manifest run_id %q does not match %q", published.RunID, runID)
	}
	return filepath.Join(physicalRunDir, "manifest.json"), dirIdentity, nil
}

// refreshExitedRunAtManifestPath refreshes the exact physical manifest bound
// at launch. It only writes when the directory identity still matches the
// launch-time binding and the freshly reloaded manifest is still running with
// the recorded process identity, so it cannot overwrite a completed run, a
// replaced run directory, or a different process that reused the run id.
func refreshExitedRunAtManifestPath(manifestPath, dirIdentity, runID string, pid int, identity string, now time.Time) (RunManifest, bool, error) {
	manifestPath = strings.TrimSpace(manifestPath)
	if manifestPath == "" || !filepath.IsAbs(manifestPath) || filepath.Base(manifestPath) != "manifest.json" {
		return RunManifest{}, false, fmt.Errorf("run manifest path must be an absolute path to manifest.json")
	}
	dirIdentity = strings.TrimSpace(dirIdentity)
	if dirIdentity == "" || strings.TrimSpace(runID) == "" || pid <= 0 {
		return RunManifest{}, false, fmt.Errorf("directory identity, run id, and process id are required")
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
	if currentIdentity := runDir.identityString(); currentIdentity == "" || currentIdentity != dirIdentity {
		return RunManifest{}, false, fmt.Errorf("run directory identity changed after launch")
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
