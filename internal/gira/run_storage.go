package gira

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	runResultSealName              = ".gira-result-seal.json"
	runResultSealSchemaVersion     = "gira-run-result-seal/v2"
	runResultTransferMarkerName    = ".gira-result-transfer"
	runResultTransferredMarkerName = ".gira-result-transferred"
)

func openResultTransferPendingMarker(runDir *anchoredDir) (os.FileInfo, *os.File, error) {
	if runDir == nil {
		return nil, nil, fmt.Errorf("run directory handle is missing")
	}
	file, err := runDir.openRead(runResultTransferMarkerName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return nil, nil, statErr
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, nil, fmt.Errorf("run result transfer marker is not a regular file")
	}
	return info, file, nil
}

func readResultTransferPendingMarker(runDir *anchoredDir) (os.FileInfo, error) {
	info, file, err := openResultTransferPendingMarker(runDir)
	if file != nil {
		_ = file.Close()
	}
	return info, err
}

func runResultTransferPending(runDir *anchoredDir) (bool, error) {
	info, err := readResultTransferPendingMarker(runDir)
	if err != nil {
		return false, err
	}
	return info != nil, nil
}

func openResultTransferCompleteMarkerInfo(runDir *anchoredDir) (string, string, os.FileInfo, *os.File, error) {
	if runDir == nil {
		return "", "", nil, nil, fmt.Errorf("run directory handle is missing")
	}
	file, err := runDir.openRead(runResultTransferredMarkerName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return "", "", nil, nil, nil
		}
		return "", "", nil, nil, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return "", "", nil, nil, statErr
	}
	data, readErr := io.ReadAll(file)
	afterInfo, afterStatErr := file.Stat()
	if readErr != nil {
		_ = file.Close()
		return "", "", nil, nil, readErr
	}
	if afterStatErr != nil {
		_ = file.Close()
		return "", "", nil, nil, afterStatErr
	}
	if afterInfo.Size() != info.Size() || int64(len(data)) != info.Size() {
		_ = file.Close()
		return "", "", nil, nil, fmt.Errorf("result transfer completion marker changed while reading")
	}
	content := strings.TrimSpace(string(data))
	identity := content
	digest := ""
	if line, rest, found := strings.Cut(content, "\n"); found {
		identity = strings.TrimSpace(line)
		digest = strings.TrimSpace(rest)
	}
	return identity, digest, info, file, nil
}

func readResultTransferCompleteMarkerInfo(runDir *anchoredDir) (string, string, os.FileInfo, error) {
	identity, digest, info, file, err := openResultTransferCompleteMarkerInfo(runDir)
	if file != nil {
		_ = file.Close()
	}
	return identity, digest, info, err
}

func verifyNoResultTransferMarkers(runDir *anchoredDir) error {
	for _, name := range []string{runResultTransferMarkerName, runResultTransferredMarkerName} {
		exists, _, err := runDir.resultEntryState(name)
		if err != nil {
			return fmt.Errorf("inspect result transfer marker %q: %w", name, err)
		}
		if exists {
			return fmt.Errorf("result transfer marker %q remains; reconcile it before recording an external result", name)
		}
	}
	return nil
}

func validateCommittedResultTransferCompleteMarker(identity, digest string) error {
	if identity == "" || digest == "" {
		return fmt.Errorf("result transfer completion marker is incomplete")
	}
	if len(digest) != 64 {
		return fmt.Errorf("result transfer completion marker digest is malformed")
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return fmt.Errorf("result transfer completion marker digest is malformed: %w", err)
	}
	return nil
}

func readResultTransferCompleteMarker(runDir *anchoredDir) (string, error) {
	identity, _, _, err := readResultTransferCompleteMarkerInfo(runDir)
	return identity, err
}

func clearRunResultTransferMarkers(runDir *anchoredDir) error {
	return clearRunResultTransferMarkersChecked(runDir, nil, nil)
}

func clearRunResultTransferMarkersChecked(runDir *anchoredDir, expected map[string]os.FileInfo, beforeRemove func(name string, info os.FileInfo) error) error {
	if runDir == nil {
		return fmt.Errorf("run directory handle is missing")
	}
	var errs []error
	// Remove the completion marker before the pending marker: pending remains
	// the recovery indicator until interrupted-transfer cleanup is complete, so
	// an interruption between removals cannot leave only a stale completion
	// marker that later misidentifies a replacement result.
	for _, name := range []string{runResultTransferredMarkerName, runResultTransferMarkerName} {
		file, err := runDir.openRead(name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
				continue
			}
			errs = append(errs, fmt.Errorf("open result transfer marker %q: %w", name, err))
			break
		}
		info, statErr := file.Stat()
		closeErr := file.Close()
		if statErr != nil {
			errs = append(errs, fmt.Errorf("inspect result transfer marker %q: %w", name, statErr))
			break
		}
		if closeErr != nil {
			errs = append(errs, fmt.Errorf("close result transfer marker %q: %w", name, closeErr))
			break
		}
		if expected != nil {
			want := expected[name]
			if want == nil {
				errs = append(errs, fmt.Errorf("result transfer marker %q appeared before cleanup", name))
				break
			}
			if !os.SameFile(want, info) {
				errs = append(errs, fmt.Errorf("result transfer marker %q changed before cleanup", name))
				break
			}
		}
		if beforeRemove != nil {
			if err := beforeRemove(name, info); err != nil {
				errs = append(errs, fmt.Errorf("verify result transfer marker %q before removal: %w", name, err))
				break
			}
		}
		if err := runDir.removeIfMatchesChecked(name, info, false); err != nil {
			errs = append(errs, fmt.Errorf("remove result transfer marker %q: %w", name, err))
			break
		}
		remaining, openErr := runDir.openRead(name)
		if openErr == nil {
			_ = remaining.Close()
			errs = append(errs, fmt.Errorf("result transfer marker %q remained after cleanup", name))
			break
		} else if !errors.Is(openErr, fs.ErrNotExist) && !os.IsNotExist(openErr) {
			errs = append(errs, fmt.Errorf("verify result transfer marker %q cleanup: %w", name, openErr))
			break
		}
		afterRunResultTransferMarkerRemoval(name)
	}
	return errors.Join(errs...)
}

var (
	afterRunResultSealRead              = func() {}
	afterRunResultTransferMarkerRemoval = func(name string) {}
)

type runResultSeal struct {
	SchemaVersion string `json:"schema_version"`
	Identity      string `json:"identity"`
	Size          int64  `json:"size"`
	SHA256        string `json:"sha256"`
	ExitCode      int    `json:"exit_code"`
}

func openRunResultSealWithInfo(dir *anchoredDir) (*runResultSeal, os.FileInfo, *os.File, error) {
	if dir == nil {
		return nil, nil, nil, fmt.Errorf("verified run directory handle is missing")
	}
	file, err := dir.openRead(runResultSealName)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return nil, nil, nil, nil
		}
		return nil, nil, nil, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return nil, nil, nil, statErr
	}
	data, readErr := io.ReadAll(file)
	afterInfo, afterStatErr := file.Stat()
	if readErr != nil {
		_ = file.Close()
		return nil, nil, nil, readErr
	}
	if afterStatErr != nil {
		_ = file.Close()
		return nil, nil, nil, afterStatErr
	}
	if afterInfo.Size() != info.Size() || int64(len(data)) != info.Size() {
		_ = file.Close()
		return nil, nil, nil, fmt.Errorf("supervisor result seal changed while reading")
	}
	var seal runResultSeal
	if err := json.Unmarshal(data, &seal); err != nil {
		_ = file.Close()
		return nil, nil, nil, fmt.Errorf("decode supervisor result seal: %w", err)
	}
	if seal.SchemaVersion != runResultSealSchemaVersion || seal.Identity == "" || seal.Size < 0 || len(seal.SHA256) != 64 || seal.ExitCode < 0 {
		_ = file.Close()
		return nil, nil, nil, fmt.Errorf("supervisor result seal is invalid")
	}
	afterRunResultSealRead()
	return &seal, info, file, nil
}

func readRunResultSeal(dir *anchoredDir) (*runResultSeal, error) {
	seal, _, file, err := openRunResultSealWithInfo(dir)
	if file != nil {
		_ = file.Close()
	}
	return seal, err
}

func verifyRunResultSeal(seal *runResultSeal, identity string, size int64, digest string) error {
	if seal == nil {
		return nil
	}
	if seal.Identity != identity {
		return fmt.Errorf("verified run result identity does not match supervisor seal")
	}
	if seal.Size != size {
		return fmt.Errorf("verified run result size does not match supervisor seal")
	}
	if seal.SHA256 != digest {
		return fmt.Errorf("verified run result content does not match supervisor seal")
	}
	return nil
}

// runStorageAnchor pins writes for a verified run to the physical run
// directory handle obtained during allocation. Operations on the directory are
// component-relative and do not follow symlinks, so replacing the runs or run
// directory pathname after verification cannot redirect private writes.
type runStorageAnchor struct {
	dir            *anchoredDir
	workDir        *anchoredDir
	path           string
	promptSHA256   string
	resultIdentity string
}

func (a *runStorageAnchor) Close() error {
	if a == nil {
		return nil
	}
	var firstErr error
	if a.dir != nil {
		if err := a.dir.close(); err != nil {
			firstErr = err
		}
		a.dir = nil
	}
	if a.workDir != nil {
		if err := a.workDir.close(); err != nil && firstErr == nil {
			firstErr = err
		}
		a.workDir = nil
	}
	return firstErr
}

func (a *runStorageAnchor) verifyPath() error {
	if a == nil || a.dir == nil {
		return fmt.Errorf("verified run storage is closed")
	}
	return verifyAnchoredDirPath(a.dir, a.path)
}

func verifyAnchoredDirPath(dir *anchoredDir, path string) error {
	if dir == nil {
		return fmt.Errorf("verified directory handle is missing")
	}
	current, err := openVerifiedExistingDirPath(path)
	if err != nil {
		return fmt.Errorf("directory %q is no longer available: %w", path, err)
	}
	defer current.close()
	pinnedInfo, err := dir.identityInfo()
	if err != nil {
		return fmt.Errorf("inspect verified directory handle for %q: %w", path, err)
	}
	currentInfo, err := current.identityInfo()
	if err != nil {
		return fmt.Errorf("inspect directory %q: %w", path, err)
	}
	if !os.SameFile(pinnedInfo, currentInfo) {
		return fmt.Errorf("directory %q changed after verification", path)
	}
	return nil
}

// VerifyRunStoragePath verifies that a verified manifest's recorded run
// directory pathname still names the held run-directory handle.
func VerifyRunStoragePath(manifest RunManifest) error {
	if manifest.storage == nil || manifest.storage.dir == nil {
		return nil
	}
	return manifest.storage.verifyPath()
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

// VerifiedResultFDToken and VerifiedWorkDirFDToken are replaced by the
// supervisor process with a private regular output file transferred into the
// verified result inode and a per-process /proc descriptor path for the
// verified working directory.
const (
	VerifiedResultFDToken  = "__GIRA_VERIFIED_RESULT_FD__"
	VerifiedWorkDirFDToken = "__GIRA_VERIFIED_WORKDIR_FD__"
)

type PreparedExecutor struct {
	Executable       string
	Args             []string
	InitialDir       string
	ExtraFiles       []*os.File
	ackRead          *os.File
	parentFiles      []*os.File
	resultInfo       os.FileInfo
	dir              *anchoredDir
	keepResult       *os.File
	outputAlias      *executorOutputAlias
	resultIdentity   string
	executorPID      int
	executorIdentity string
}

// ExecutorPID returns the launched executor process id reported by the
// supervisor, or zero for a direct unsandboxed launch without a supervisor.
func (p *PreparedExecutor) ExecutorPID() int {
	if p == nil {
		return 0
	}
	return p.executorPID
}

// ExecutorIdentity returns the process-instance identity captured by the
// supervisor for the launched executor.
func (p *PreparedExecutor) ExecutorIdentity() string {
	if p == nil {
		return ""
	}
	return p.executorIdentity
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

// PrepareRunExecutor prepares an executor launch. It creates the result
// reservation exclusively, starts a small supervisor process that keeps the
// result descriptor open while launching the resolved executable, and reports
// startup success or failure synchronously. Ordinary runs use the same
// supervisor when descriptor paths are available so wrapper processes that
// drop inherited descriptors cannot break result delivery; platforms without
// descriptor paths retain the rebound pathname fallback.
func PrepareRunExecutor(manifest RunManifest, command []string) (*PreparedExecutor, error) {
	if len(command) == 0 {
		return nil, fmt.Errorf("run command is empty")
	}
	plain := &PreparedExecutor{Executable: command[0], Args: append([]string(nil), command[1:]...)}
	var dir *anchoredDir
	verifiedStorage := manifest.storage != nil
	if verifiedStorage {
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
		dir = manifest.storage.dir
	} else {
		anchor := manifest.launchAnchor
		if anchor == nil || anchor.dir == nil {
			return plain, nil
		}
		referencesResult := false
		for _, arg := range command {
			if arg == manifest.ResultPath {
				referencesResult = true
				break
			}
		}
		if !referencesResult || !verifiedExecutorBindingSupported() {
			return plain, nil
		}
		if err := anchor.verify(); err != nil {
			return nil, fmt.Errorf("verify run launch directory for result binding: %w", err)
		}
		expected := filepath.Join(anchor.physicalDir, "result.md")
		if manifest.ResultPath != expected {
			return nil, fmt.Errorf("run result path %q does not match %q", manifest.ResultPath, expected)
		}
		dir = anchor.dir
	}
	hasWorkDir := verifiedStorage && strings.TrimSpace(manifest.WorkDir) != ""
	if hasWorkDir && manifest.storage.workDir == nil {
		return nil, fmt.Errorf("verified work directory handle is missing")
	}
	if hasWorkDir {
		resolvedWorkDir, resolveErr := ResolveRunWorkDir(manifest.WorkDir)
		if resolveErr != nil {
			return nil, fmt.Errorf("verify run workdir: %w", resolveErr)
		}
		if resolvedWorkDir != manifest.WorkDir {
			return nil, fmt.Errorf("run workdir changed from %q to %q after local verification", manifest.WorkDir, resolvedWorkDir)
		}
		expectedInfo, infoErr := manifest.storage.workDir.identityInfo()
		if infoErr != nil {
			return nil, fmt.Errorf("inspect verified workdir handle: %w", infoErr)
		}
		currentInfo, statErr := os.Stat(resolvedWorkDir)
		if statErr != nil {
			return nil, fmt.Errorf("verify run workdir: %w", statErr)
		}
		if !currentInfo.IsDir() || !os.SameFile(expectedInfo, currentInfo) {
			return nil, fmt.Errorf("run workdir %q no longer matches the verified directory", manifest.WorkDir)
		}
	}
	executableToResolve := command[0]
	if !verifiedStorage && !filepath.IsAbs(executableToResolve) && strings.ContainsAny(executableToResolve, `/\`) && strings.TrimSpace(manifest.WorkDir) != "" {
		baseDir := manifest.WorkDir
		if absoluteBase, absErr := filepath.Abs(baseDir); absErr == nil {
			baseDir = absoluteBase
		}
		executableToResolve = filepath.Join(baseDir, executableToResolve)
	}
	resolvedExecutable, err := ResolveRunExecutorExecutable(executableToResolve)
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
	var workDirClone *os.File
	initialDir := ""
	if hasWorkDir {
		workDirClone, err = manifest.storage.workDir.cloneHandle()
		if err != nil {
			return nil, fmt.Errorf("clone verified workdir handle: %w", err)
		}
		initialDir = procInitialDirPath(manifest.storage.workDir)
	}
	resultFile, err := dir.createExclusive("result.md")
	if err != nil {
		if workDirClone != nil {
			_ = workDirClone.Close()
		}
		return nil, fmt.Errorf("create anchored run result: %w", err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		if workDirClone != nil {
			_ = workDirClone.Close()
		}
		_ = dir.removeIfMatches("result.md", resultInfo)
		return nil, fmt.Errorf("inspect anchored run result: %w", err)
	}
	resultIdentity := fileSystemIdentity(resultFile, resultInfo)
	if verifiedStorage {
		manifest.storage.resultIdentity = resultIdentity
	} else {
		manifest.launchAnchor.resultIdentity = resultIdentity
	}
	dirClone, err := dir.cloneHandle()
	if err != nil {
		_ = resultFile.Close()
		if workDirClone != nil {
			_ = workDirClone.Close()
		}
		_ = dir.removeIfMatches("result.md", resultInfo)
		return nil, fmt.Errorf("clone verified directory handle: %w", err)
	}
	outputAlias, err := prepareExecutorOutputAlias(dir)
	if err != nil {
		_ = resultFile.Close()
		_ = dirClone.Close()
		if workDirClone != nil {
			_ = workDirClone.Close()
		}
		_ = dir.removeIfMatches("result.md", resultInfo)
		return nil, fmt.Errorf("prepare executor output alias: %w", err)
	}
	ackRead, ackWrite, err := os.Pipe()
	if err != nil {
		_ = outputAlias.cleanup()
		outputAlias.closeParent()
		_ = resultFile.Close()
		_ = dirClone.Close()
		if workDirClone != nil {
			_ = workDirClone.Close()
		}
		_ = dir.removeIfMatches("result.md", resultInfo)
		return nil, fmt.Errorf("create executor launch acknowledgement pipe: %w", err)
	}
	resolvedCommand := make([]string, len(command))
	for i, arg := range command {
		switch {
		case i == 0:
			resolvedCommand[i] = resolvedExecutable
		case arg == manifest.ResultPath:
			resolvedCommand[i] = VerifiedResultFDToken
		case hasWorkDir && arg == manifest.WorkDir:
			resolvedCommand[i] = VerifiedWorkDirFDToken
		default:
			resolvedCommand[i] = arg
		}
	}
	supervisorArgs := []string{"__verified-run-supervisor"}
	if !verifiedStorage {
		supervisorArgs = append(supervisorArgs, "--hold-result-only")
	}
	if hasWorkDir {
		supervisorArgs = append(supervisorArgs, "--workdir-fd=7", "--workdir-check="+manifest.WorkDir)
	}
	supervisorArgs = append(supervisorArgs,
		"--result-alias-name="+outputAlias.dirName,
		"--result-alias-dir-identity="+outputAlias.dirIdentity,
		"--result-alias-file-identity="+outputAlias.fileIdentity,
	)
	supervisorArgs = append(supervisorArgs, resolvedCommand...)
	aliasParent := outputAlias.parentDescriptor()
	extraFiles := []*os.File{resultFile, ackWrite, dirClone, aliasParent}
	parentFiles := []*os.File{resultFile, ackWrite, dirClone, aliasParent}
	if workDirClone != nil {
		extraFiles = append(extraFiles, workDirClone)
		parentFiles = append(parentFiles, workDirClone)
	}
	return &PreparedExecutor{
		Executable:     supervisorExecutable,
		Args:           supervisorArgs,
		InitialDir:     initialDir,
		ExtraFiles:     extraFiles,
		ackRead:        ackRead,
		parentFiles:    parentFiles,
		resultInfo:     resultInfo,
		dir:            dir,
		keepResult:     resultFile,
		outputAlias:    outputAlias,
		resultIdentity: resultIdentity,
	}, nil
}

// CloseParent closes the parent copies of the descriptors passed to the
// executor supervisor except the result descriptor. Keeping the result
// descriptor open until launch is acknowledged or aborted prevents the
// reserved inode from being recycled before ownership is checked.
func (p *PreparedExecutor) CloseParent() {
	if p == nil {
		return
	}
	var aliasParent *os.File
	if p.outputAlias != nil {
		aliasParent = p.outputAlias.parentDescriptor()
	}
	for _, file := range p.parentFiles {
		if file == nil || file == p.keepResult || (aliasParent != nil && file == aliasParent) {
			continue
		}
		_ = file.Close()
	}
	p.parentFiles = p.parentFiles[:0]
	p.parentFiles = nil
}

// ReleaseResult closes the parent copy of the reserved result descriptor
// after the supervisor has acknowledged launching the executor.
func (p *PreparedExecutor) ReleaseResult() {
	if p == nil {
		return
	}
	if p.keepResult != nil {
		_ = p.keepResult.Close()
		p.keepResult = nil
	}
	if p.outputAlias != nil {
		p.outputAlias.closeParent()
	}
}

// Abort releases the result reservation if startup fails. The reserved
// descriptor remains open until after the ownership-checked removal, so its
// inode cannot be recycled into a replacement file during the check.
func (p *PreparedExecutor) Abort() error {
	if p == nil {
		return nil
	}
	if p.ackRead != nil {
		_ = p.ackRead.Close()
		p.ackRead = nil
	}
	p.CloseParent()
	var aliasErr error
	if p.outputAlias != nil {
		aliasErr = p.outputAlias.cleanup()
	}
	var removeErr error
	var markerErr error
	if p.dir != nil && p.resultInfo != nil {
		pendingInfo, pendingFile, pendingErr := openResultTransferPendingMarker(p.dir)
		if pendingFile != nil {
			defer pendingFile.Close()
		}
		completeIdentity, _, completeInfo, completeFile, completeErr := openResultTransferCompleteMarkerInfo(p.dir)
		if completeFile != nil {
			defer completeFile.Close()
		}
		pending := pendingInfo != nil
		transferred := completeIdentity != "" && completeIdentity == p.resultIdentity
		if pendingErr != nil || completeErr != nil {
			markerErr = errors.Join(pendingErr, completeErr)
			removeErr = p.dir.removeIfMatches("result.md", p.resultInfo)
		} else if pending || transferred {
			dirClone, cloneErr := p.dir.cloneHandle()
			if cloneErr != nil {
				removeErr = cloneErr
			} else {
				removeErr = abandonSupervisorResultWithoutMarkerCleanup(p.keepResult, dirClone, false)
				p.keepResult = nil
			}
			if removeErr == nil {
				seal, sealInfo, sealFile, sealErr := openRunResultSealWithInfo(p.dir)
				if sealFile != nil {
					defer sealFile.Close()
				}
				if sealErr != nil {
					removeErr = fmt.Errorf("read run result seal during abort: %w", sealErr)
				} else if seal != nil {
					if seal.Identity != p.resultIdentity {
						removeErr = fmt.Errorf("run result seal identity changed during abort")
					} else if sealInfo == nil {
						removeErr = fmt.Errorf("run result seal identity is unavailable during abort")
					} else if err := p.dir.removeIfMatchesChecked(runResultSealName, sealInfo, false); err != nil {
						removeErr = err
					} else if exists, _, stateErr := p.dir.resultEntryState(runResultSealName); stateErr != nil {
						removeErr = fmt.Errorf("verify run result seal cleanup during abort: %w", stateErr)
					} else if exists {
						removeErr = fmt.Errorf("run result seal remained after abort cleanup")
					}
				}
			}
			if removeErr == nil {
				expected := map[string]os.FileInfo{}
				if pendingInfo != nil {
					expected[runResultTransferMarkerName] = pendingInfo
				}
				if completeInfo != nil {
					expected[runResultTransferredMarkerName] = completeInfo
				}
				removeErr = clearRunResultTransferMarkersChecked(p.dir, expected, nil)
			}
		} else {
			removeErr = p.dir.removeIfMatches("result.md", p.resultInfo)
		}
	}
	p.ReleaseResult()
	return errors.Join(aliasErr, markerErr, removeErr)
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
	if strings.HasPrefix(message, "OK ") {
		fields := strings.Fields(strings.TrimSpace(message))
		if len(fields) < 2 || len(fields) > 3 {
			return fmt.Errorf("executor launch acknowledgement %q", message)
		}
		pid, parseErr := strconv.Atoi(fields[1])
		if parseErr != nil || pid <= 0 {
			return fmt.Errorf("executor launch acknowledgement %q", message)
		}
		if len(fields) == 3 {
			p.executorIdentity = fields[2]
		}
		p.executorPID = pid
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
	holdResultOnly := false
	if args[0] == "--hold-result-only" {
		holdResultOnly = true
		args = args[1:]
		if len(args) == 0 {
			return reportFailure(fmt.Errorf("missing executor command"))
		}
	}
	hasWorkDir := false
	workDirCheck := ""
	if args[0] == "--workdir-fd=7" {
		hasWorkDir = true
		if len(args) < 2 || !strings.HasPrefix(args[1], "--workdir-check=") {
			return reportFailure(fmt.Errorf("missing verified workdir check path"))
		}
		workDirCheck = strings.TrimPrefix(args[1], "--workdir-check=")
		args = args[2:]
	}
	resultAliasName := ""
	resultAliasDirIdentity := ""
	resultAliasFileIdentity := ""
	for _, prefix := range []string{"--result-alias-name=", "--result-alias-dir-identity=", "--result-alias-file-identity="} {
		if len(args) == 0 || !strings.HasPrefix(args[0], prefix) {
			return reportFailure(fmt.Errorf("missing %s argument", strings.TrimSuffix(prefix, "=")))
		}
		value := strings.TrimPrefix(args[0], prefix)
		args = args[1:]
		switch prefix {
		case "--result-alias-name=":
			resultAliasName = value
		case "--result-alias-dir-identity=":
			resultAliasDirIdentity = value
		case "--result-alias-file-identity=":
			resultAliasFileIdentity = value
		}
	}
	if len(args) == 0 {
		return reportFailure(fmt.Errorf("missing executor command"))
	}
	dirFile := os.NewFile(5, "gira-verified-run-dir")
	if dirFile == nil {
		return reportFailure(fmt.Errorf("verified run directory descriptor is unavailable"))
	}
	aliasParent := os.NewFile(6, "gira-result-alias-parent")
	if aliasParent == nil {
		_ = dirFile.Close()
		return reportFailure(fmt.Errorf("executor output parent descriptor is unavailable"))
	}
	alias, aliasErr := openSupervisorResultAlias(aliasParent, resultAliasName, resultAliasDirIdentity, resultAliasFileIdentity)
	if aliasErr != nil {
		_ = dirFile.Close()
		return reportFailure(fmt.Errorf("prepare executor output alias: %w", aliasErr))
	}
	defer func() {
		if cleanupErr := alias.cleanup(); cleanupErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "gira executor output cleanup: %v\n", cleanupErr)
		}
	}()
	resultPath := alias.filePath
	workDirPath := ""
	var workDirFile *os.File
	if hasWorkDir {
		workDirFile = os.NewFile(7, "gira-verified-workdir")
		if workDirFile == nil {
			return reportFailure(fmt.Errorf("verified workdir descriptor is unavailable"))
		}
		defer workDirFile.Close()
		handleInfo, err := workDirFile.Stat()
		if err != nil {
			return reportFailure(fmt.Errorf("inspect verified workdir descriptor: %w", err))
		}
		pathInfo, err := os.Stat(workDirCheck)
		if err != nil {
			return reportFailure(fmt.Errorf("verify run workdir: %w", err))
		}
		if !pathInfo.IsDir() || !os.SameFile(handleInfo, pathInfo) {
			return reportFailure(fmt.Errorf("run workdir %q no longer matches the verified directory", workDirCheck))
		}
		workDirPath = fmt.Sprintf("/proc/%d/fd/7", os.Getpid())
	}
	resolved := make([]string, len(args))
	for i, arg := range args {
		switch arg {
		case VerifiedResultFDToken:
			resolved[i] = resultPath
		case VerifiedWorkDirFDToken:
			if !hasWorkDir {
				return reportFailure(fmt.Errorf("verified workdir descriptor is unavailable"))
			}
			resolved[i] = workDirPath
		default:
			resolved[i] = arg
		}
	}
	cmd := exec.Command(resolved[0], resolved[1:]...)
	if hasWorkDir {
		cmd.Dir = workDirPath
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return reportFailure(err)
	}
	executorIdentity := RunProcessIdentity(cmd.Process.Pid)
	if _, err := fmt.Fprintf(ack, "OK %d %s", cmd.Process.Pid, executorIdentity); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = ack.Close()
		return 1
	}
	_ = ack.Close()
	waitErr := cmd.Wait()
	exitCode := supervisorResultExitCode(waitErr)
	resultFile := os.NewFile(3, "gira-verified-result")
	if resultFile == nil {
		_, _ = fmt.Fprintf(os.Stderr, "gira executor output copy: result descriptor is unavailable\n")
		_ = dirFile.Close()
		if exitCode == 0 {
			exitCode = 1
		}
	} else {
		copyDigest := ""
		pendingCreated := false
		copyErr := markResultTransferPending(dirFile)
		if copyErr == nil {
			pendingCreated = true
			copyDigest, copyErr = alias.copyToResult(resultFile)
		}
		if copyErr != nil {
			_, _ = fmt.Fprintf(os.Stderr, "gira executor output copy: %v\n", copyErr)
			var abandonErr error
			if pendingCreated {
				abandonErr = abandonSupervisorResult(resultFile, dirFile, holdResultOnly)
			} else {
				// Pending-marker acquisition failed, so any existing transfer
				// markers belong to another operation; preserve them while
				// abandoning this supervisor's reserved result.
				abandonErr = abandonSupervisorResultWithoutMarkerCleanup(resultFile, dirFile, holdResultOnly)
			}
			if abandonErr != nil {
				_, _ = fmt.Fprintf(os.Stderr, "gira executor output abandon: %v\n", abandonErr)
			}
			if exitCode == 0 {
				exitCode = 1
			}
		} else {
			exitCode = finalizeTransferredSupervisorResult(resultFile, dirFile, exitCode, holdResultOnly, copyDigest)
		}
	}
	if exitCode == 0 {
		return 0
	}
	if exitCode < 0 || exitCode > 255 {
		return 1
	}
	return exitCode
}

func supervisorResultExitCode(waitErr error) int {
	if waitErr == nil {
		return 0
	}
	if exitErr, ok := waitErr.(*exec.ExitError); ok {
		if code := exitErr.ExitCode(); code > 0 {
			return code
		}
	}
	return 1
}

var (
	commitOrdinaryResultTransferFn     = commitOrdinaryResultTransfer
	cleanupHeldResultDescriptorFn      = cleanupHeldResultDescriptor
	cleanupVerifiedResultDescriptorsFn = cleanupVerifiedResultDescriptors
)

// commitOrdinaryResultTransfer verifies the reserved destination still matches
// the validated executor output, then publishes the completion marker and
// clears the pending marker that is the result-transfer commit point. Until the
// pending marker is removed, terminal recovery treats the transfer as
// incomplete even if the completion marker exists.
func commitOrdinaryResultTransfer(resultFile, dirFile *os.File, expectedDigest string) error {
	if resultFile == nil {
		return fmt.Errorf("transferred ordinary result descriptor is unavailable")
	}
	if err := verifyReservedResultDigest(resultFile, dirFile, expectedDigest); err != nil {
		return err
	}
	info, err := resultFile.Stat()
	if err != nil {
		return fmt.Errorf("inspect transferred ordinary result: %w", err)
	}
	if err := writeResultTransferCompleteMarker(dirFile, fileSystemIdentity(resultFile, info), expectedDigest); err != nil {
		return err
	}
	if err := clearResultTransferMarker(dirFile); err != nil {
		return err
	}
	return nil
}

func finalizeTransferredSupervisorResult(resultFile, dirFile *os.File, exitCode int, holdResultOnly bool, expectedDigest string) int {
	if holdResultOnly {
		if err := commitOrdinaryResultTransferFn(resultFile, dirFile, expectedDigest); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "gira executor output commit: %v\n", err)
			abandonErr := abandonSupervisorResult(resultFile, dirFile, true)
			if abandonErr != nil {
				_, _ = fmt.Fprintf(os.Stderr, "gira executor output abandon: %v\n", abandonErr)
			}
			if exitCode == 0 {
				exitCode = 1
			}
			return exitCode
		}
		if err := cleanupHeldResultDescriptorFn(resultFile, dirFile, expectedDigest); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "gira held result cleanup: %v\n", err)
			if exitCode == 0 {
				exitCode = 1
			}
		}
		return exitCode
	}
	if err := cleanupVerifiedResultDescriptorsFn(resultFile, dirFile, exitCode, expectedDigest); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "gira verified result cleanup: %v\n", err)
		if exitCode == 0 {
			exitCode = 1
		}
	}
	return exitCode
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
		data, readErr := io.ReadAll(file)
		_ = file.Close()
		if readErr != nil {
			return nil, readErr
		}
		if manifest.storage.promptSHA256 != "" && sha256HexBytes(data) != manifest.storage.promptSHA256 {
			return nil, fmt.Errorf("verified prompt file changed after capture")
		}
		return snapshotPromptBytes(data)
	}
	if manifest.launchAnchor != nil && manifest.launchAnchor.dir != nil {
		return manifest.launchAnchor.dir.openRead("prompt.json")
	}
	return os.Open(manifest.PromptPath)
}

func snapshotPromptBytes(data []byte) (*os.File, error) {
	file, err := os.CreateTemp("", "gira-verified-prompt-*")
	if err != nil {
		return nil, fmt.Errorf("create verified prompt snapshot: %w", err)
	}
	name := file.Name()
	cleanup := func() {
		_ = file.Close()
		_ = os.Remove(name)
	}
	if err := file.Chmod(0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("protect verified prompt snapshot: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		cleanup()
		return nil, fmt.Errorf("write verified prompt snapshot: %w", err)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		cleanup()
		return nil, fmt.Errorf("rewind verified prompt snapshot: %w", err)
	}
	// Remove the pathname so only the snapshot descriptor remains readable.
	if err := os.Remove(name); err != nil {
		cleanup()
		return nil, fmt.Errorf("unlink verified prompt snapshot: %w", err)
	}
	return file, nil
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
	if manifest.launchAnchor != nil && manifest.launchAnchor.dir != nil {
		return manifest.launchAnchor.dir.openAppend("events.jsonl")
	}
	return os.OpenFile(manifest.EventLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

// OpenRunStderrLogFile opens the stderr log through the verified run-directory
// handle when present.
func OpenRunStderrLogFile(manifest RunManifest) (*os.File, error) {
	if manifest.storage != nil {
		return manifest.storage.dir.createExclusive("stderr.log")
	}
	if manifest.launchAnchor != nil && manifest.launchAnchor.dir != nil {
		return manifest.launchAnchor.dir.openAppend("stderr.log")
	}
	return os.OpenFile(manifest.StderrLogPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}
