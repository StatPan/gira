package gira

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// runStorageAnchor pins writes for a verified run to the physical run
// directory handle obtained during allocation. Operations on the directory are
// component-relative and do not follow symlinks, so replacing the runs or run
// directory pathname after verification cannot redirect private writes.
type runStorageAnchor struct {
	dir          *anchoredDir
	path         string
	promptSHA256 string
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
	return a.dir.writeFileAtomic("manifest.json", data)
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

// PrepareRunExecutorCommand binds a verified run's executor result write to
// the anchored run-directory handle. The result file is created exclusively
// through the handle and passed to a shell that keeps its descriptor open
// while the command runs; the command receives a per-shell fd path so a
// launcher that does not forward extra descriptors still writes to the
// original anchored inode. The abort function closes and removes the empty
// result file when starting the process fails.
func PrepareRunExecutorCommand(manifest RunManifest, command []string) (string, []string, []*os.File, func(), error) {
	if len(command) == 0 {
		return "", nil, nil, nil, fmt.Errorf("run command is empty")
	}
	if manifest.storage == nil {
		return command[0], append([]string(nil), command[1:]...), nil, nil, nil
	}
	if manifest.storage.dir == nil {
		return "", nil, nil, nil, fmt.Errorf("verified run storage is closed")
	}
	expected := filepath.Join(manifest.storage.path, "result.md")
	if manifest.ResultPath != expected {
		return "", nil, nil, nil, fmt.Errorf("verified result path %q does not match %q", manifest.ResultPath, expected)
	}
	referencesResult := false
	for _, arg := range command {
		if arg == manifest.ResultPath {
			referencesResult = true
			break
		}
	}
	if !referencesResult {
		return "", nil, nil, nil, fmt.Errorf("verified run command does not reference result path %q", manifest.ResultPath)
	}
	resolvedExecutable, err := exec.LookPath(command[0])
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("resolve executor executable %q: %w", command[0], err)
	}
	if !filepath.IsAbs(resolvedExecutable) {
		absolute, absErr := filepath.Abs(resolvedExecutable)
		if absErr != nil {
			return "", nil, nil, nil, fmt.Errorf("resolve executor executable %q: %w", command[0], absErr)
		}
		resolvedExecutable = absolute
	}
	if info, statErr := os.Stat(resolvedExecutable); statErr != nil {
		return "", nil, nil, nil, fmt.Errorf("inspect executor executable %q: %w", resolvedExecutable, statErr)
	} else if !info.Mode().IsRegular() {
		return "", nil, nil, nil, fmt.Errorf("executor executable %q is not a regular file", resolvedExecutable)
	}
	resolvedCommand := append([]string(nil), command...)
	resolvedCommand[0] = resolvedExecutable
	template, err := manifest.storage.dir.executorShellResultPathTemplate()
	if err != nil {
		return "", nil, nil, nil, err
	}
	resultFile, err := manifest.storage.dir.createExclusive("result.md")
	if err != nil {
		return "", nil, nil, nil, fmt.Errorf("create anchored run result: %w", err)
	}
	dirClone, err := manifest.storage.dir.cloneHandle()
	if err != nil {
		_ = resultFile.Close()
		_ = manifest.storage.dir.remove("result.md")
		return "", nil, nil, nil, fmt.Errorf("clone verified directory handle: %w", err)
	}
	parts := make([]string, len(resolvedCommand))
	for i, arg := range resolvedCommand {
		if arg == manifest.ResultPath {
			parts[i] = `"$result_path"`
		} else {
			parts[i] = shellSingleQuote(arg)
		}
	}
	script := "result_path=\"" + template + "\"\n" + strings.Join(parts, " ") +
		"\nstatus=$?\nif [ ! -s /proc/$$/fd/3 ]; then rm -f /proc/$$/fd/4/result.md 2>/dev/null || true; fi\nexit $status\n"
	abort := func() {
		_ = resultFile.Close()
		_ = dirClone.Close()
		_ = manifest.storage.dir.remove("result.md")
	}
	return "/bin/sh", []string{"-c", script}, []*os.File{resultFile, dirClone}, abort, nil
}

func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// HasVerifiedRunStorage reports whether the manifest carries a verified
// run-directory anchor.
func HasVerifiedRunStorage(manifest RunManifest) bool {
	return manifest.storage != nil
}

// VerifiedExecutorEnvironment applies the same repository-selection
// environment policy as binding capture to a verified executor process, so
// inherited GIT_* variables cannot point executor Git commands at a different
// repository than the one that was verified.
func VerifiedExecutorEnvironment() []string {
	env := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
}

// OpenRunPromptFile opens the prompt through the verified run-directory handle
// when the manifest carries one, falling back to the recorded path for runs
// started without local binding verification.
func OpenRunPromptFile(manifest RunManifest) (*os.File, error) {
	if manifest.storage != nil {
		file, err := manifest.storage.dir.openRead("prompt.json")
		if err != nil {
			return nil, err
		}
		if manifest.storage.promptSHA256 != "" {
			data, readErr := io.ReadAll(file)
			if readErr != nil {
				_ = file.Close()
				return nil, readErr
			}
			if sha256HexBytes(data) != manifest.storage.promptSHA256 {
				_ = file.Close()
				return nil, fmt.Errorf("verified prompt file changed after capture")
			}
			if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
				_ = file.Close()
				return nil, seekErr
			}
		}
		return file, nil
	}
	return os.Open(manifest.PromptPath)
}

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// OpenRunEventLogFile opens the event log through the verified run-directory
// handle when present.
func OpenRunEventLogFile(manifest RunManifest) (*os.File, error) {
	if manifest.storage != nil {
		return manifest.storage.dir.createExclusive("events.jsonl")
	}
	return os.OpenFile(manifest.EventLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// OpenRunStderrLogFile opens the stderr log through the verified run-directory
// handle when present.
func OpenRunStderrLogFile(manifest RunManifest) (*os.File, error) {
	if manifest.storage != nil {
		return manifest.storage.dir.createExclusive("stderr.log")
	}
	return os.OpenFile(manifest.StderrLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}
