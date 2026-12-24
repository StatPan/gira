package gira

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// runStorageAnchor pins writes for a verified run to the physical run
// directory handle obtained during allocation. Operations on the directory are
// component-relative and do not follow symlinks, so replacing the runs or run
// directory pathname after verification cannot redirect private writes.
type runStorageAnchor struct {
	dir  *anchoredDir
	path string
}

func (a *runStorageAnchor) Close() error {
	if a == nil || a.dir == nil {
		return nil
	}
	err := a.dir.close()
	a.dir = nil
	return err
}

func (a *runStorageAnchor) writeFileExclusive(name string, data []byte) error {
	if a == nil || a.dir == nil {
		return fmt.Errorf("verified run storage is closed")
	}
	return a.dir.writeFile(name, data, true)
}

func (a *runStorageAnchor) writeManifest(manifestPath string, data []byte) error {
	if a == nil || a.dir == nil {
		return fmt.Errorf("verified run storage is closed")
	}
	expected := filepath.Join(a.path, "manifest.json")
	if manifestPath != expected {
		return fmt.Errorf("anchored manifest path %q does not match %q", manifestPath, expected)
	}
	return a.dir.writeFile("manifest.json", data, false)
}

func openVerifiedStorageDirs(stateRoot, runsDir string) (*anchoredDir, error) {
	if !filepath.IsAbs(stateRoot) || !filepath.IsAbs(runsDir) {
		return nil, fmt.Errorf("verified storage paths must be absolute (state_root=%q runs_dir=%q)", stateRoot, runsDir)
	}
	stateHandle, err := openVerifiedDirPath(stateRoot)
	if err != nil {
		return nil, err
	}
	if err := stateHandle.close(); err != nil {
		return nil, fmt.Errorf("close verified state root: %w", err)
	}
	runsHandle, err := openVerifiedDirPath(runsDir)
	if err != nil {
		return nil, err
	}
	return runsHandle, nil
}

func ensureVerifiedStorageDirs(stateRoot, runsDir string) error {
	handle, err := openVerifiedStorageDirs(stateRoot, runsDir)
	if err != nil {
		return err
	}
	return handle.close()
}

func allocateRunIDAnchored(runsDir *anchoredDir, initialRunID string, repo RepoRef, ticket int, now time.Time, customRunID bool) (string, *anchoredDir, error) {
	runID := initialRunID
	for attempt := 0; attempt < 5; attempt++ {
		if err := runsDir.mkdir(runID); err == nil {
			runDir, err := runsDir.openSubdir(runID)
			if err != nil {
				return "", nil, fmt.Errorf("open run directory: %w", err)
			}
			return runID, runDir, nil
		} else if !os.IsExist(err) {
			return "", nil, fmt.Errorf("create run directory: %w", err)
		}
		if customRunID {
			return "", nil, fmt.Errorf("run id %q already exists", runID)
		}
		runID = generateRunID(now, repo, ticket)
	}
	return "", nil, fmt.Errorf("could not allocate unique run id")
}

// BindRunExecutorCommand binds a verified run's executor result argument to the
// anchored run-directory handle. The returned extra file must be passed to
// exec.Cmd.ExtraFiles so the child can resolve the fd-relative path.
func BindRunExecutorCommand(manifest RunManifest, command []string) ([]string, []*os.File, error) {
	args := append([]string(nil), command...)
	if manifest.storage == nil {
		return args, nil, nil
	}
	if manifest.storage.dir == nil {
		return nil, nil, fmt.Errorf("verified run storage is closed")
	}
	expected := filepath.Join(manifest.storage.path, "result.md")
	if manifest.ResultPath != expected {
		return nil, nil, fmt.Errorf("verified result path %q does not match %q", manifest.ResultPath, expected)
	}
	anchoredPath, extraFile, err := manifest.storage.dir.executorResult("result.md")
	if err != nil {
		return nil, nil, err
	}
	replaced := false
	for i := range args {
		if args[i] == manifest.ResultPath {
			args[i] = anchoredPath
			replaced = true
		}
	}
	if !replaced {
		return nil, nil, fmt.Errorf("verified run command does not reference result path %q", manifest.ResultPath)
	}
	return args, []*os.File{extraFile}, nil
}

// OpenRunPromptFile opens the prompt through the verified run-directory handle
// when the manifest carries one, falling back to the recorded path for runs
// started without local binding verification.
func OpenRunPromptFile(manifest RunManifest) (*os.File, error) {
	if manifest.storage != nil {
		return manifest.storage.dir.openRead("prompt.json")
	}
	return os.Open(manifest.PromptPath)
}

// OpenRunEventLogFile opens the event log through the verified run-directory
// handle when present.
func OpenRunEventLogFile(manifest RunManifest) (*os.File, error) {
	if manifest.storage != nil {
		return manifest.storage.dir.openAppend("events.jsonl")
	}
	return os.OpenFile(manifest.EventLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// OpenRunStderrLogFile opens the stderr log through the verified run-directory
// handle when present.
func OpenRunStderrLogFile(manifest RunManifest) (*os.File, error) {
	if manifest.storage != nil {
		return manifest.storage.dir.openAppend("stderr.log")
	}
	return os.OpenFile(manifest.StderrLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}
