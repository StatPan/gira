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

// VerifiedResultFDToken is replaced by the supervisor process with the
// per-process /proc descriptor path of the verified result inode.
const VerifiedResultFDToken = "__GIRA_VERIFIED_RESULT_FD__"

type PreparedExecutor struct {
	Executable  string
	Args        []string
	ExtraFiles  []*os.File
	ackRead     *os.File
	parentFiles []*os.File
	resultInfo  os.FileInfo
	dir         *anchoredDir
}

// ResolveRunExecutorExecutable resolves an executor command name through
// exec.LookPath to an absolute regular executable path.
func ResolveRunExecutorExecutable(name string) (string, error) {
	resolved, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("resolve executor executable %q: %w", name, err)
	}
	if !filepath.IsAbs(resolved) {
		absolute, absErr := filepath.Abs(resolved)
		if absErr != nil {
			return "", fmt.Errorf("resolve executor executable %q: %w", name, absErr)
		}
		resolved = absolute
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("inspect executor executable %q: %w", resolved, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("executor executable %q is not a regular file", resolved)
	}
	return resolved, nil
}

// PrepareRunExecutor prepares an executor launch. For a verified run it
// creates the result reservation exclusively, starts a small supervisor
// process that keeps the result descriptor open while launching the resolved
// executable, and reports startup success or failure synchronously.
func PrepareRunExecutor(manifest RunManifest, command []string) (*PreparedExecutor, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("run command is empty")
	}
	if manifest.storage == nil {
		return &PreparedExecutor{Executable: command[0], Args: append([]string(nil), command[1:]...)}, nil
	}
	if manifest.storage.dir == nil {
		return nil, fmt.Errorf("verified run storage is closed")
	}
	expected := filepath.Join(manifest.storage.path, "result.md")
	if manifest.ResultPath != expected {
		return nil, fmt.Errorf("verified result path %q does not match %q", manifest.ResultPath, expected)
	}
	referencesResult := false
	for _, arg := range command {
		if arg == manifest.ResultPath {
			referencesResult = true
			break
		}
	}
	if !referencesResult {
		return nil, fmt.Errorf("verified run command does not reference result path %q", manifest.ResultPath)
	}
	if !verifiedExecutorBindingSupported() {
		return nil, fmt.Errorf("verified run execution is not supported on this platform")
	}
	resolvedExecutable, err := ResolveRunExecutorExecutable(command[0])
	if err != nil {
		return nil, err
	}
	supervisorExecutable, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("resolve gira executable for verified executor supervisor: %w", err)
	}
	if !filepath.IsAbs(supervisorExecutable) {
		absolute, absErr := filepath.Abs(supervisorExecutable)
		if absErr != nil {
			return nil, fmt.Errorf("resolve gira executable for verified executor supervisor: %w", absErr)
		}
		supervisorExecutable = absolute
	}
	resultFile, err := manifest.storage.dir.createExclusive("result.md")
	if err != nil {
		return nil, fmt.Errorf("create anchored run result: %w", err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		_ = manifest.storage.dir.removeIfMatches("result.md", resultInfo)
		return nil, fmt.Errorf("inspect anchored run result: %w", err)
	}
	dirClone, err := manifest.storage.dir.cloneHandle()
	if err != nil {
		_ = resultFile.Close()
		_ = manifest.storage.dir.removeIfMatches("result.md", resultInfo)
		return nil, fmt.Errorf("clone verified directory handle: %w", err)
	}
	ackRead, ackWrite, err := os.Pipe()
	if err != nil {
		_ = resultFile.Close()
		_ = dirClone.Close()
		_ = manifest.storage.dir.removeIfMatches("result.md", resultInfo)
		return nil, fmt.Errorf("create executor launch acknowledgement pipe: %w", err)
	}
	resolvedCommand := make([]string, len(command))
	for i, arg := range command {
		switch {
		case i == 0:
			resolvedCommand[i] = resolvedExecutable
		case arg == manifest.ResultPath:
			resolvedCommand[i] = VerifiedResultFDToken
		default:
			resolvedCommand[i] = arg
		}
	}
	supervisorArgs := append([]string{"__verified-run-supervisor"}, resolvedCommand...)
	return &PreparedExecutor{
		Executable:  supervisorExecutable,
		Args:        supervisorArgs,
		ExtraFiles:  []*os.File{resultFile, ackWrite, dirClone},
		ackRead:     ackRead,
		parentFiles: []*os.File{resultFile, ackWrite, dirClone},
		resultInfo:  resultInfo,
		dir:         manifest.storage.dir,
	}, nil
}

// CloseParent closes the parent copies of the descriptors passed to the
// executor supervisor. It must be called after the child process starts.
func (p *PreparedExecutor) CloseParent() {
	if p == nil {
		return
	}
	for _, file := range p.parentFiles {
		if file != nil {
			_ = file.Close()
		}
	}
	p.parentFiles = nil
}

// Abort releases the result reservation if startup fails.
func (p *PreparedExecutor) Abort() {
	if p == nil {
		return
	}
	if p.ackRead != nil {
		_ = p.ackRead.Close()
		p.ackRead = nil
	}
	p.CloseParent()
	if p.dir != nil && p.resultInfo != nil {
		_ = p.dir.removeIfMatches("result.md", p.resultInfo)
	}
}

// WaitStarted waits for the supervisor to confirm that the resolved executor
// executable actually started.
func (p *PreparedExecutor) WaitStarted() error {
	if p == nil || p.ackRead == nil {
		return nil
	}
	_ = p.ackRead.SetReadDeadline(time.Now().Add(30 * time.Second))
	data, err := io.ReadAll(p.ackRead)
	_ = p.ackRead.Close()
	p.ackRead = nil
	if err != nil {
		return fmt.Errorf("wait for executor launch acknowledgement: %w", err)
	}
	message := string(data)
	if message == "OK" {
		return nil
	}
	if strings.HasPrefix(message, "ERR:") {
		return fmt.Errorf("start executor: %s", strings.TrimPrefix(message, "ERR:"))
	}
	return fmt.Errorf("executor launch acknowledgement %q", message)
}

// RunVerifiedExecutorSupervisor is the hidden entry point that keeps the
// verified result descriptor open while launching the executor and reports
// the actual start result to the parent.
func RunVerifiedExecutorSupervisor(args []string) int {
	if len(args) == 0 {
		return 2
	}
	markSupervisorFDsCloseOnExec()
	ack := os.NewFile(4, "gira-executor-ack")
	if ack == nil {
		return 2
	}
	reportFailure := func(err error) int {
		_, _ = fmt.Fprintf(ack, "ERR:%v", err)
		_ = ack.Close()
		return 1
	}
	resultPath := fmt.Sprintf("/proc/%d/fd/3", os.Getpid())
	resolved := make([]string, len(args))
	for i, arg := range args {
		if arg == VerifiedResultFDToken {
			resolved[i] = resultPath
		} else {
			resolved[i] = arg
		}
	}
	cmd := exec.Command(resolved[0], resolved[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return reportFailure(err)
	}
	if _, err := io.WriteString(ack, "OK"); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = ack.Close()
		return 1
	}
	_ = ack.Close()
	waitErr := cmd.Wait()
	cleanupEmptyResult()
	if waitErr == nil {
		return 0
	}
	if exitErr, ok := waitErr.(*exec.ExitError); ok {
		if code := exitErr.ExitCode(); code >= 0 {
			return code
		}
	}
	return 1
}

func cleanupEmptyResult() {
	cleanupVerifiedResultDescriptors(
		os.NewFile(3, "gira-verified-result"),
		os.NewFile(5, "gira-verified-run-dir"),
	)
}

// HasVerifiedRunStorage reports whether the manifest is backed by an
// anchored verified run directory.
func HasVerifiedRunStorage(manifest RunManifest) bool {
	return manifest.storage != nil && manifest.storage.dir != nil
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
