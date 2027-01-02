package gira

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/StatPan/gira/pkg/runbinding"
)

type runExitWatchInput struct {
	ManifestPath          string
	DirectoryID           string
	RunID                 string
	Repo                  string
	Ticket                int
	PID                   int
	PIDIdentity           string
	ResultIdentity        string
	ResultSealRequired    bool
	SupervisorPID         int
	SupervisorPIDIdentity string
	PollInterval          time.Duration
}

// RunExitWatcherBinding captures the launch-time run directory handle and
// identity before publication so the detached watcher cannot bind to a
// directory that replaced the launch target while the manifest was published.
type RunExitWatcherBinding struct {
	ManifestPath string
	DirectoryID  string
	RunID        string
	Repo         string
	Ticket       int
	runDir       *anchoredDir
	ownsDir      bool
}

type runLaunchAnchor struct {
	dir            *anchoredDir
	physicalDir    string
	dirIdentity    string
	resultIdentity string
}

func (a *runLaunchAnchor) verify() error {
	if a == nil || a.dir == nil {
		return fmt.Errorf("run launch directory binding is missing")
	}
	if err := verifyAnchoredDirPath(a.dir, a.physicalDir); err != nil {
		return fmt.Errorf("verify launch run directory: %w", err)
	}
	if currentIdentity := a.dir.identityString(); currentIdentity == "" || currentIdentity != a.dirIdentity {
		return fmt.Errorf("run directory identity changed after launch binding")
	}
	return nil
}

func (a *runLaunchAnchor) writeManifest(data []byte) error {
	if a == nil || a.dir == nil {
		return fmt.Errorf("run launch directory binding is missing")
	}
	return a.dir.writeFileAtomicChecked("manifest.json", data, a.verify)
}

// BindManifest returns a copy of manifest that publishes prompt, log, and
// manifest files through the binding's pinned directory handle. When the
// recorded run directory is a lexical symlink path, the in-memory manifest
// paths and command arguments are rebased onto the physical run directory so
// the executor result destination cannot be redirected by retargeting the
// symlink after launch.
func (b RunExitWatcherBinding) BindManifest(manifest RunManifest) RunManifest {
	if b.runDir == nil {
		return manifest
	}
	physicalDir := filepath.Dir(b.ManifestPath)
	oldDir := filepath.Dir(manifest.ManifestPath)
	resultIdentity := ""
	if manifest.launchAnchor != nil {
		resultIdentity = manifest.launchAnchor.resultIdentity
	}
	manifest.launchAnchor = &runLaunchAnchor{
		dir:            b.runDir,
		physicalDir:    physicalDir,
		dirIdentity:    b.DirectoryID,
		resultIdentity: resultIdentity,
	}
	if oldDir != physicalDir {
		manifest.ManifestPath = b.ManifestPath
		manifest.PromptPath = rebaseRunDirectoryPath(oldDir, physicalDir, manifest.PromptPath)
		manifest.EventLogPath = rebaseRunDirectoryPath(oldDir, physicalDir, manifest.EventLogPath)
		manifest.StderrLogPath = rebaseRunDirectoryPath(oldDir, physicalDir, manifest.StderrLogPath)
		manifest.ResultPath = rebaseRunDirectoryPath(oldDir, physicalDir, manifest.ResultPath)
		commandChanged := false
		rebasedCommand := make([]string, len(manifest.Command))
		for i, arg := range manifest.Command {
			rebased := arg
			if arg == oldDir {
				rebased = physicalDir
			} else if strings.HasPrefix(arg, oldDir+string(filepath.Separator)) {
				rebased = physicalDir + arg[len(oldDir):]
			}
			rebasedCommand[i] = rebased
			if rebased != arg {
				commandChanged = true
			}
		}
		if commandChanged {
			manifest.Command = rebasedCommand
		}
		if commandChanged && strings.TrimSpace(manifest.CommandSummary) != "" {
			manifest.CommandSummary = shellQuote(manifest.Command) + " < " + manifest.PromptPath + " > " + manifest.EventLogPath + " 2> " + manifest.StderrLogPath
		}
	}
	return manifest
}

func rebaseRunDirectoryPath(oldDir, physicalDir, path string) string {
	if strings.TrimSpace(path) == "" {
		return path
	}
	rel, err := filepath.Rel(oldDir, filepath.Clean(path))
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return path
	}
	return filepath.Join(physicalDir, rel)
}

// DetachRunLaunchAnchor clears the in-memory publication binding before a
// manifest copy is retained after the launcher releases its directory handle.
func DetachRunLaunchAnchor(manifest RunManifest) RunManifest {
	manifest.launchAnchor = nil
	return manifest
}

// VerifyRunLaunchBinding revalidates the pinned launch directory path and
// identity when the manifest carries a launch binding.
func (m RunManifest) VerifyRunLaunchBinding() error {
	if m.launchAnchor == nil {
		return nil
	}
	return m.launchAnchor.verify()
}

// BindRunExitWatcher resolves and pins the physical run directory for a
// launched run. It must be called before the running manifest is published so
// publication and watcher preparation use the same directory binding.
func BindRunExitWatcher(manifest RunManifest) (RunExitWatcherBinding, error) {
	manifestPath := strings.TrimSpace(manifest.ManifestPath)
	if manifestPath == "" || !filepath.IsAbs(manifestPath) || filepath.Base(manifestPath) != "manifest.json" {
		return RunExitWatcherBinding{}, fmt.Errorf("run manifest path must be an absolute path to manifest.json")
	}
	runID := strings.TrimSpace(manifest.RunID)
	repo := strings.TrimSpace(manifest.Repo)
	if runID == "" || repo == "" || manifest.Ticket <= 0 {
		return RunExitWatcherBinding{}, fmt.Errorf("run id, repo, and ticket are required for the exit watcher binding")
	}
	if manifest.launchAnchor != nil {
		anchor := manifest.launchAnchor
		if err := anchor.verify(); err != nil {
			return RunExitWatcherBinding{}, err
		}
		if filepath.Clean(anchor.physicalDir) != filepath.Clean(filepath.Dir(manifestPath)) {
			return RunExitWatcherBinding{}, fmt.Errorf("reused launch binding does not match the recorded manifest path")
		}
		return RunExitWatcherBinding{
			ManifestPath: filepath.Join(anchor.physicalDir, "manifest.json"),
			DirectoryID:  anchor.dirIdentity,
			RunID:        runID,
			Repo:         repo,
			Ticket:       manifest.Ticket,
			runDir:       anchor.dir,
			ownsDir:      false,
		}, nil
	}
	var runDir *anchoredDir
	ownsDir := false
	physicalManifestPath := ""
	if manifest.storage != nil && manifest.storage.dir != nil {
		if err := manifest.storage.verifyPath(); err != nil {
			return RunExitWatcherBinding{}, err
		}
		runDir = manifest.storage.dir
		physicalManifestPath = filepath.Join(runDir.path, "manifest.json")
	} else {
		physicalRunDir, err := runbinding.ResolveTargetPath(filepath.Dir(manifestPath))
		if err != nil {
			return RunExitWatcherBinding{}, fmt.Errorf("resolve run directory: %w", err)
		}
		opened, err := openVerifiedExistingDirPath(physicalRunDir)
		if err != nil {
			return RunExitWatcherBinding{}, fmt.Errorf("open run directory: %w", err)
		}
		runDir = opened
		ownsDir = true
		physicalManifestPath = filepath.Join(physicalRunDir, "manifest.json")
	}
	dirIdentity := runDir.identityString()
	if dirIdentity == "" {
		if ownsDir {
			_ = runDir.close()
		}
		return RunExitWatcherBinding{}, fmt.Errorf("run directory identity is unavailable")
	}
	return RunExitWatcherBinding{
		ManifestPath: physicalManifestPath,
		DirectoryID:  dirIdentity,
		RunID:        runID,
		Repo:         repo,
		Ticket:       manifest.Ticket,
		runDir:       runDir,
		ownsDir:      ownsDir,
	}, nil
}

// VerifyPublished verifies that the running manifest published for pid exists
// in the pinned launch directory with the same run, repository, ticket, and
// process identity binding.
func (b *RunExitWatcherBinding) VerifyPublished(manifest RunManifest, pid int) error {
	if b == nil || b.runDir == nil {
		return fmt.Errorf("run exit watcher binding is not initialized")
	}
	if pid <= 0 {
		return fmt.Errorf("published process id is required")
	}
	expectedPIDIdentity := strings.TrimSpace(manifest.PIDIdentity)
	if expectedPIDIdentity == "" {
		return fmt.Errorf("launched process identity is unavailable")
	}
	if err := verifyAnchoredDirPath(b.runDir, filepath.Dir(b.ManifestPath)); err != nil {
		return fmt.Errorf("verify published run directory: %w", err)
	}
	if currentIdentity := b.runDir.identityString(); currentIdentity == "" || currentIdentity != b.DirectoryID {
		return fmt.Errorf("run directory identity changed after launch binding")
	}
	published, err := readManifestFromAnchoredDir(b.runDir)
	if err != nil {
		return fmt.Errorf("read published run manifest: %w", err)
	}
	if published.RunID != b.RunID {
		return fmt.Errorf("published run manifest run_id %q does not match %q", published.RunID, b.RunID)
	}
	if !strings.EqualFold(strings.TrimSpace(published.Repo), b.Repo) || published.Ticket != b.Ticket {
		return fmt.Errorf("published run manifest binding does not match the launch binding")
	}
	if strings.ToLower(strings.TrimSpace(published.Status)) != "running" {
		return fmt.Errorf("published run manifest status is %q, want running", published.Status)
	}
	if published.PID != pid {
		return fmt.Errorf("published run manifest pid %d does not match %d", published.PID, pid)
	}
	if published.PIDIdentity != expectedPIDIdentity {
		return fmt.Errorf("published run manifest process identity does not match the launched process")
	}
	return nil
}

// Close releases a directory handle owned by the binding. A binding that uses
// an existing verified run storage anchor does not close the shared handle.
func (b *RunExitWatcherBinding) Close() error {
	if b == nil || !b.ownsDir || b.runDir == nil {
		return nil
	}
	err := b.runDir.close()
	b.runDir = nil
	return err
}

func readManifestFromAnchoredDir(runDir *anchoredDir) (RunManifest, error) {
	_, manifest, err := readManifestDataFromAnchoredDir(runDir)
	return manifest, err
}

func readManifestDataFromAnchoredDir(runDir *anchoredDir) ([]byte, RunManifest, error) {
	manifestFile, err := runDir.openRead("manifest.json")
	if err != nil {
		return nil, RunManifest{}, err
	}
	data, readErr := io.ReadAll(manifestFile)
	closeErr := manifestFile.Close()
	if readErr != nil {
		return nil, RunManifest{}, readErr
	}
	if closeErr != nil {
		return nil, RunManifest{}, closeErr
	}
	var manifest RunManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, RunManifest{}, err
	}
	return data, manifest, nil
}

// RunExitWatcher is the hidden entry point for the detached process that
// waits for an executed run to exit and then persists its refreshed status.
func RunExitWatcher(args []string) int {
	fs := flag.NewFlagSet("gira __run-exit-watcher", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	manifestPath := fs.String("manifest-path", "", "absolute physical path to the run manifest")
	dirIdentity := fs.String("dir-identity", "", "launch-time run directory identity")
	runID := fs.String("id", "", "local run id")
	repo := fs.String("repo", "", "run repository")
	ticket := fs.Int("ticket", 0, "run ticket number")
	pid := fs.Int("pid", 0, "launched executor process id")
	identity := fs.String("pid-identity", "", "launched executor process identity")
	resultIdentity := fs.String("result-identity", "", "launch-time reserved result identity")
	resultSealRequired := fs.Bool("result-seal-required", false, "whether the launch requires a verified result seal")
	supervisorPID := fs.Int("supervisor-pid", 0, "launch supervisor process id when present")
	supervisorIdentity := fs.String("supervisor-pid-identity", "", "launch supervisor process identity when present")
	pollInterval := fs.Duration("poll-interval", time.Second, "process liveness poll interval")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return 2
	}
	input := runExitWatchInput{
		ManifestPath:          strings.TrimSpace(*manifestPath),
		DirectoryID:           strings.TrimSpace(*dirIdentity),
		RunID:                 strings.TrimSpace(*runID),
		Repo:                  strings.TrimSpace(*repo),
		Ticket:                *ticket,
		PID:                   *pid,
		PIDIdentity:           strings.TrimSpace(*identity),
		ResultIdentity:        strings.TrimSpace(*resultIdentity),
		ResultSealRequired:    *resultSealRequired,
		SupervisorPID:         *supervisorPID,
		SupervisorPIDIdentity: strings.TrimSpace(*supervisorIdentity),
		PollInterval:          *pollInterval,
	}
	if input.ManifestPath == "" || input.DirectoryID == "" || input.RunID == "" || input.Repo == "" || input.Ticket <= 0 || input.PID <= 0 || input.PIDIdentity == "" || input.PollInterval <= 0 {
		return 2
	}
	if input.ResultIdentity == "" && VerifiedExecutorSupported() {
		return 2
	}
	if input.SupervisorPID < 0 || (input.SupervisorPID > 0 && input.SupervisorPIDIdentity == "") {
		return 2
	}
	if err := waitForRunExit(input); err != nil {
		fmt.Fprintf(os.Stderr, "gira run exit watcher: %v\n", err)
		return 1
	}
	return 0
}

func waitForRunExit(input runExitWatchInput) error {
	if input.ManifestPath == "" || input.DirectoryID == "" || input.RunID == "" || input.Repo == "" || input.Ticket <= 0 || input.PID <= 0 || input.PIDIdentity == "" {
		return fmt.Errorf("manifest path, directory identity, run binding, process id, and process identity are required")
	}
	if input.SupervisorPID < 0 || (input.SupervisorPID > 0 && input.SupervisorPIDIdentity == "") {
		return fmt.Errorf("launch supervisor process id requires its process identity")
	}
	pollInterval := input.PollInterval
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	for {
		if processProbeStillRunning(runProcessProbe(input.PID, input.PIDIdentity)) {
			time.Sleep(pollInterval)
			continue
		}
		if input.SupervisorPID > 0 && input.SupervisorPID != input.PID &&
			processProbeStillRunning(runProcessProbe(input.SupervisorPID, input.SupervisorPIDIdentity)) {
			time.Sleep(pollInterval)
			continue
		}
		manifest, matched, err := refreshExitedRunAtManifestPath(
			input.ManifestPath,
			input.DirectoryID,
			input.RunID,
			input.Repo,
			input.Ticket,
			input.PID,
			input.PIDIdentity,
			input.ResultIdentity,
			input.ResultSealRequired,
			input.SupervisorPID,
			input.SupervisorPIDIdentity,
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

func splitRawPathParent(raw string) (string, string, bool) {
	if raw == "" || !filepath.IsAbs(raw) {
		return "", "", false
	}
	volume := filepath.VolumeName(raw)
	rest := raw[len(volume):]
	index := strings.LastIndex(rest, string(filepath.Separator))
	if filepath.Separator == '\\' {
		if slash := strings.LastIndex(rest, "/"); slash > index {
			index = slash
		}
	}
	if index < 0 {
		return "", "", false
	}
	base := rest[index+1:]
	if base == "" {
		return "", "", false
	}
	parent := volume + rest[:index]
	if parent == "" || parent == volume {
		parent = volume + string(filepath.Separator)
	}
	return parent, base, true
}

func manifestPathsMatchRunDir(manifestPath, resultPath, physicalRunDir string) bool {
	manifestParent, manifestBase, ok := splitRawPathParent(strings.TrimSpace(manifestPath))
	if !ok || manifestBase != "manifest.json" {
		return false
	}
	resultParent, resultBase, ok := splitRawPathParent(strings.TrimSpace(resultPath))
	if !ok || resultBase != "result.md" {
		return false
	}
	physicalRunDir = filepath.Clean(physicalRunDir)
	manifestDir, err := runbinding.ResolveTargetPath(manifestParent)
	if err != nil || filepath.Clean(manifestDir) != physicalRunDir {
		return false
	}
	resultDir, err := runbinding.ResolveTargetPath(resultParent)
	if err != nil || filepath.Clean(resultDir) != physicalRunDir {
		return false
	}
	return true
}

func verifyTerminalResultForPublish(runDir *anchoredDir, manifest RunManifest, snapshot runResultSnapshot) error {
	status := strings.ToLower(strings.TrimSpace(manifest.Status))
	if status == "running" {
		return nil
	}
	exists, hasContent, digest, identity, exitCode, err := inspectRunResultInDir(manifest, runDir, manifest.ResultSealRequired, true)
	if err != nil {
		return fmt.Errorf("revalidate run result before manifest write: %w", err)
	}
	switch status {
	case "completed", RunStatusNotReviewed:
		if !exists || !hasContent {
			return fmt.Errorf("run result disappeared before manifest write")
		}
		if exitCode != 0 {
			return fmt.Errorf("run result exit code changed before manifest write")
		}
		if manifest.ResultSHA256 == "" || digest != manifest.ResultSHA256 {
			return fmt.Errorf("run result content changed before manifest write")
		}
		if manifest.ResultIdentity != "" && identity != manifest.ResultIdentity {
			return fmt.Errorf("run result identity changed before manifest write")
		}
	case "exited":
		if snapshot.exists && !snapshot.hasContent && snapshot.digest == sha256HexBytes(nil) && !manifest.ResultSealRequired && manifest.ResultIdentity != "" {
			if exists {
				return fmt.Errorf("run result entry reappeared before manifest write")
			}
			return nil
		}
		if exists != snapshot.exists || hasContent != snapshot.hasContent || digest != snapshot.digest ||
			identity != snapshot.identity || exitCode != snapshot.exitCode {
			return fmt.Errorf("run result changed before manifest write")
		}
	}
	return nil
}

func openEmptyOrdinaryReservationInfo(runDir *anchoredDir, manifest RunManifest) (os.FileInfo, *os.File, bool, error) {
	if manifest.ResultSealRequired || manifest.ResultIdentity == "" {
		return nil, nil, false, nil
	}
	file, err := runDir.openRead("result.md")
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return nil, nil, false, nil
		}
		return nil, nil, false, fmt.Errorf("inspect empty result reservation: %w", err)
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return nil, nil, false, fmt.Errorf("inspect empty result reservation entry: %w", statErr)
	}
	identity := fileSystemIdentity(file, info)
	if info.Size() != 0 {
		_ = file.Close()
		return nil, nil, false, nil
	}
	if identity == "" || identity != manifest.ResultIdentity {
		_ = file.Close()
		return nil, nil, false, fmt.Errorf("run result identity changed before empty reservation cleanup")
	}
	return info, file, true, nil
}

func emptyOrdinaryReservationInfo(runDir *anchoredDir, manifest RunManifest) (os.FileInfo, bool, error) {
	info, file, eligible, err := openEmptyOrdinaryReservationInfo(runDir, manifest)
	if file != nil {
		_ = file.Close()
	}
	return info, eligible, err
}

func ordinaryEmptyReservationEligible(runDir *anchoredDir, manifest RunManifest) (bool, error) {
	_, eligible, err := emptyOrdinaryReservationInfo(runDir, manifest)
	return eligible, err
}

type emptyOrdinaryTransferMarkerState struct {
	info     os.FileInfo
	file     *os.File
	present  bool
	eligible bool
}

func openEmptyOrdinaryTransferMarkerState(runDir *anchoredDir, manifest RunManifest) (emptyOrdinaryTransferMarkerState, error) {
	identity, digest, info, file, err := openResultTransferCompleteMarkerInfo(runDir)
	if err != nil {
		return emptyOrdinaryTransferMarkerState{}, fmt.Errorf("inspect result transfer completion marker: %w", err)
	}
	if file == nil {
		return emptyOrdinaryTransferMarkerState{}, nil
	}
	state := emptyOrdinaryTransferMarkerState{info: info, file: file, present: true}
	if err := validateCommittedResultTransferCompleteMarker(identity, digest); err != nil {
		_ = file.Close()
		state.file = nil
		return state, fmt.Errorf("inspect committed result transfer completion marker: %w", err)
	}
	if manifest.ResultSealRequired || manifest.ResultIdentity == "" {
		return state, nil
	}
	if !strings.EqualFold(digest, sha256HexBytes(nil)) {
		return state, nil
	}
	if identity != manifest.ResultIdentity {
		_ = file.Close()
		state.file = nil
		return state, fmt.Errorf("empty result transfer completion marker does not match reserved result identity")
	}
	state.eligible = true
	return state, nil
}

// verifyDryRunTransferMarkerProjection non-destructively checks whether an
// apply of the same external completion would still leave a transfer marker
// after reconciling interrupted transfers and committed empty reservations.
// Dry-run must refuse a projection that apply would reject for remaining
// markers, while still previewing recoverable pending or empty-output states.
func verifyDryRunTransferMarkerProjection(runDir *anchoredDir, manifest RunManifest, pendingHandled, reconcileEmpty bool) error {
	if pendingHandled {
		return nil
	}
	pendingInfo, pendingFile, err := openResultTransferPendingMarker(runDir)
	if pendingFile != nil {
		_ = pendingFile.Close()
	}
	if err != nil {
		return fmt.Errorf("inspect result transfer marker: %w", err)
	}
	if pendingInfo != nil {
		return fmt.Errorf("result transfer marker %q remains; reconcile it before recording an external result", runResultTransferMarkerName)
	}
	markerState, err := openEmptyOrdinaryTransferMarkerState(runDir, manifest)
	if markerState.file != nil {
		_ = markerState.file.Close()
	}
	if err != nil {
		return err
	}
	if !markerState.present {
		return nil
	}
	if !reconcileEmpty || !markerState.eligible {
		return fmt.Errorf("result transfer marker %q remains; reconcile it before recording an external result", runResultTransferredMarkerName)
	}
	_, resultFile, resultEligible, err := openEmptyOrdinaryReservationInfo(runDir, manifest)
	if resultFile != nil {
		_ = resultFile.Close()
	}
	if err != nil {
		return err
	}
	if resultEligible {
		// Apply removes both the eligible empty reservation and marker.
		return nil
	}
	exists, _, err := runDir.resultEntryState("result.md")
	if err != nil {
		return fmt.Errorf("inspect run result before empty transfer marker cleanup: %w", err)
	}
	if exists {
		// Apply leaves the marker while a non-eligible result entry remains.
		return fmt.Errorf("result transfer marker %q remains; reconcile it before recording an external result", runResultTransferredMarkerName)
	}
	return nil
}

func reconcileEmptyOrdinaryReservation(runDir *anchoredDir, manifest RunManifest) error {
	return reconcileEmptyOrdinaryReservationChecked(runDir, manifest, nil)
}

func reconcileEmptyOrdinaryReservationChecked(runDir *anchoredDir, manifest RunManifest, beforeDestructive func() error) error {
	info, resultFile, eligible, err := openEmptyOrdinaryReservationInfo(runDir, manifest)
	if err != nil {
		return err
	}
	if resultFile != nil {
		defer resultFile.Close()
	}
	markerState, err := openEmptyOrdinaryTransferMarkerState(runDir, manifest)
	if err != nil {
		return err
	}
	if markerState.file != nil {
		defer markerState.file.Close()
	}
	if !eligible && !markerState.eligible {
		return nil
	}
	if eligible && markerState.present && !markerState.eligible {
		return fmt.Errorf("run result reservation is empty but the transfer completion marker does not match an empty committed transfer; refusing cleanup")
	}
	if beforeDestructive != nil {
		if err := beforeDestructive(); err != nil {
			return fmt.Errorf("verify run manifest before empty reservation cleanup: %w", err)
		}
	}
	if eligible {
		if err := runDir.removeIfMatchesChecked("result.md", info, true); err != nil {
			return fmt.Errorf("remove empty result reservation: %w", err)
		}
		remaining, openErr := runDir.openRead("result.md")
		if openErr == nil {
			remainingInfo, remainingStatErr := remaining.Stat()
			_ = remaining.Close()
			if remainingStatErr != nil {
				return fmt.Errorf("verify empty result reservation cleanup entry: %w", remainingStatErr)
			}
			return fmt.Errorf("run result entry changed during empty reservation cleanup (size %d)", remainingInfo.Size())
		}
		if !errors.Is(openErr, fs.ErrNotExist) && !os.IsNotExist(openErr) {
			return fmt.Errorf("verify empty result reservation cleanup: %w", openErr)
		}
	}
	if markerState.eligible {
		exists, _, stateErr := runDir.resultEntryState("result.md")
		if stateErr != nil {
			return fmt.Errorf("inspect run result before empty transfer marker cleanup: %w", stateErr)
		}
		if exists {
			return nil
		}
		if beforeDestructive != nil {
			if err := beforeDestructive(); err != nil {
				return fmt.Errorf("verify run manifest before empty transfer marker cleanup: %w", err)
			}
		}
		if err := runDir.removeIfMatchesChecked(runResultTransferredMarkerName, markerState.info, false); err != nil {
			return fmt.Errorf("remove empty result transfer completion marker: %w", err)
		}
		if exists, _, stateErr := runDir.resultEntryState(runResultTransferredMarkerName); stateErr != nil {
			return fmt.Errorf("verify empty result transfer marker cleanup: %w", stateErr)
		} else if exists {
			return fmt.Errorf("empty result transfer completion marker remained after cleanup")
		}
	}
	return nil
}

type incompleteResultTransferInspection struct {
	pending      bool
	pendingInfo  os.FileInfo
	pendingFile  *os.File
	completeInfo os.FileInfo
	completeFile *os.File
	resultInfo   os.FileInfo
	resultFile   *os.File
	sealInfo     os.FileInfo
	sealFile     *os.File
}

func closeIncompleteResultTransferInspection(state incompleteResultTransferInspection) {
	if state.pendingFile != nil {
		_ = state.pendingFile.Close()
	}
	if state.completeFile != nil {
		_ = state.completeFile.Close()
	}
	if state.resultFile != nil {
		_ = state.resultFile.Close()
	}
	if state.sealFile != nil {
		_ = state.sealFile.Close()
	}
}

// inspectIncompleteResultTransferLocked reports whether a pending-transfer
// marker identifies an interrupted transfer whose identity-matching partial
// result and seal may be reconciled. It never mutates the run directory.
// Callers hold the run-directory transition lock.
func inspectIncompleteResultTransferLocked(runDir *anchoredDir, manifest RunManifest) (bool, error) {
	state, err := inspectIncompleteResultTransferStateLocked(runDir, manifest)
	closeIncompleteResultTransferInspection(state)
	return state.pending, err
}

func inspectIncompleteResultTransferStateLocked(runDir *anchoredDir, manifest RunManifest) (incompleteResultTransferInspection, error) {
	pendingInfo, pendingFile, err := openResultTransferPendingMarker(runDir)
	if err != nil {
		return incompleteResultTransferInspection{}, fmt.Errorf("inspect result transfer marker: %w", err)
	}
	if pendingInfo == nil {
		return incompleteResultTransferInspection{}, nil
	}
	state := incompleteResultTransferInspection{pending: true, pendingInfo: pendingInfo, pendingFile: pendingFile}
	if runManifestProcessAlive(manifest) {
		closeIncompleteResultTransferInspection(state)
		return incompleteResultTransferInspection{}, fmt.Errorf("run result transfer is still in progress while supervisor is live")
	}
	resultFile, openErr := runDir.openRead("result.md")
	if openErr == nil {
		state.resultFile = resultFile
		info, statErr := resultFile.Stat()
		identity := ""
		if statErr == nil {
			identity = fileSystemIdentity(resultFile, info)
		}
		if statErr != nil {
			closeIncompleteResultTransferInspection(state)
			return incompleteResultTransferInspection{}, fmt.Errorf("inspect interrupted result: %w", statErr)
		}
		if manifest.ResultIdentity == "" || identity != manifest.ResultIdentity {
			closeIncompleteResultTransferInspection(state)
			return incompleteResultTransferInspection{}, fmt.Errorf("run result identity changed before interrupted transfer cleanup")
		}
		state.resultInfo = info
	} else if !errors.Is(openErr, fs.ErrNotExist) && !os.IsNotExist(openErr) {
		closeIncompleteResultTransferInspection(state)
		return incompleteResultTransferInspection{}, fmt.Errorf("inspect interrupted result: %w", openErr)
	}
	seal, sealInfo, sealFile, sealErr := openRunResultSealWithInfo(runDir)
	if sealErr != nil {
		closeIncompleteResultTransferInspection(state)
		return incompleteResultTransferInspection{}, fmt.Errorf("inspect seal for interrupted result: %w", sealErr)
	}
	if seal != nil && (manifest.ResultIdentity == "" || seal.Identity != manifest.ResultIdentity) {
		if sealFile != nil {
			_ = sealFile.Close()
		}
		closeIncompleteResultTransferInspection(state)
		return incompleteResultTransferInspection{}, fmt.Errorf("run result seal does not match interrupted transfer")
	}
	state.sealInfo = sealInfo
	state.sealFile = sealFile
	_, _, completeInfo, completeFile, completeErr := openResultTransferCompleteMarkerInfo(runDir)
	if completeErr != nil {
		if completeFile != nil {
			_ = completeFile.Close()
		}
		closeIncompleteResultTransferInspection(state)
		return incompleteResultTransferInspection{}, fmt.Errorf("inspect result transfer completion marker: %w", completeErr)
	}
	state.completeInfo = completeInfo
	state.completeFile = completeFile
	return state, nil
}

// reconcileIncompleteResultTransferLocked removes a partial reservation left
// behind when a supervisor was killed after creating the pending-transfer
// marker but before the full result and its markers were committed. Callers
// hold the run-directory transition lock.
func reconcileIncompleteResultTransferLocked(runDir *anchoredDir, manifest RunManifest) error {
	return reconcileIncompleteResultTransferLockedChecked(runDir, manifest, nil)
}

func reconcileIncompleteResultTransferLockedChecked(runDir *anchoredDir, manifest RunManifest, beforeDestructive func() error) error {
	state, err := inspectIncompleteResultTransferStateLocked(runDir, manifest)
	if err != nil {
		return err
	}
	defer closeIncompleteResultTransferInspection(state)
	if !state.pending {
		return nil
	}
	if beforeDestructive != nil {
		if err := beforeDestructive(); err != nil {
			return fmt.Errorf("verify run manifest before interrupted transfer cleanup: %w", err)
		}
	}
	if state.resultInfo != nil {
		if beforeDestructive != nil {
			if err := beforeDestructive(); err != nil {
				return fmt.Errorf("verify run manifest before interrupted result removal: %w", err)
			}
		}
		if err := runDir.removeIfMatchesChecked("result.md", state.resultInfo, false); err != nil {
			return fmt.Errorf("remove interrupted result: %w", err)
		}
		if exists, _, stateErr := runDir.resultEntryState("result.md"); stateErr != nil {
			return fmt.Errorf("verify interrupted result cleanup: %w", stateErr)
		} else if exists {
			return fmt.Errorf("interrupted result remained after cleanup")
		}
	}
	if state.sealInfo != nil {
		if beforeDestructive != nil {
			if err := beforeDestructive(); err != nil {
				return fmt.Errorf("verify run manifest before interrupted seal removal: %w", err)
			}
		}
		if err := runDir.removeIfMatchesChecked(runResultSealName, state.sealInfo, false); err != nil {
			return fmt.Errorf("remove seal for interrupted result: %w", err)
		}
		if exists, _, stateErr := runDir.resultEntryState(runResultSealName); stateErr != nil {
			return fmt.Errorf("verify interrupted seal cleanup: %w", stateErr)
		} else if exists {
			return fmt.Errorf("interrupted result seal remained after cleanup")
		}
	}
	expected := map[string]os.FileInfo{}
	if state.pendingInfo != nil {
		expected[runResultTransferMarkerName] = state.pendingInfo
	}
	if state.completeInfo != nil {
		expected[runResultTransferredMarkerName] = state.completeInfo
	}
	var markerCheck func(name string, info os.FileInfo) error
	if beforeDestructive != nil {
		markerCheck = func(string, os.FileInfo) error {
			return beforeDestructive()
		}
	}
	if err := clearRunResultTransferMarkersChecked(runDir, expected, markerCheck); err != nil {
		return fmt.Errorf("clear interrupted result transfer markers: %w", err)
	}
	return nil
}

// refreshExitedRunAtManifestPath refreshes the exact physical manifest bound
// at launch. It only writes when the directory identity and freshly reloaded
// run binding still match the launch-time binding and the run is still running
// with the recorded process identity, so it cannot overwrite a completed run,
// a replaced run directory, a changed task binding, or a different process
// that reused the run id.
func refreshExitedRunAtManifestPath(manifestPath, dirIdentity, runID, repo string, ticket, pid int, identity, expectedResultIdentity string, expectedSealRequired bool, expectedSupervisorPID int, expectedSupervisorIdentity string, now time.Time) (RunManifest, bool, error) {
	manifestPath = strings.TrimSpace(manifestPath)
	if manifestPath == "" || !filepath.IsAbs(manifestPath) || filepath.Base(manifestPath) != "manifest.json" {
		return RunManifest{}, false, fmt.Errorf("run manifest path must be an absolute path to manifest.json")
	}
	dirIdentity = strings.TrimSpace(dirIdentity)
	repo = strings.TrimSpace(repo)
	expectedResultIdentity = strings.TrimSpace(expectedResultIdentity)
	if dirIdentity == "" || strings.TrimSpace(runID) == "" || repo == "" || ticket <= 0 || pid <= 0 || strings.TrimSpace(identity) == "" {
		return RunManifest{}, false, fmt.Errorf("directory identity, run binding, process id, and process identity are required")
	}
	runDirPath := filepath.Dir(manifestPath)
	runDir, err := openRunDirForManifest(RunManifest{ManifestPath: manifestPath})
	if err != nil {
		return RunManifest{}, false, fmt.Errorf("open run directory: %w", err)
	}
	defer runDir.close()
	if currentIdentity := runDir.identityString(); currentIdentity == "" || currentIdentity != dirIdentity {
		return RunManifest{}, false, fmt.Errorf("run directory identity changed after launch")
	}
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
	manifestData, current, err := readManifestDataFromAnchoredDir(runDir)
	if err != nil {
		return RunManifest{}, false, fmt.Errorf("read run manifest: %w", err)
	}
	if current.RunID != runID {
		return RunManifest{}, false, fmt.Errorf("run manifest run_id %q does not match %q", current.RunID, runID)
	}
	if !strings.EqualFold(strings.TrimSpace(current.Repo), repo) || current.Ticket != ticket {
		return RunManifest{}, false, fmt.Errorf("run manifest binding changed after launch")
	}
	if strings.ToLower(strings.TrimSpace(current.Status)) != "running" || current.PID != pid || current.PIDIdentity != identity {
		current.runDir = nil
		return current, false, nil
	}
	if current.SupervisorPID != expectedSupervisorPID || strings.TrimSpace(current.SupervisorPIDIdentity) != expectedSupervisorIdentity {
		return RunManifest{}, false, fmt.Errorf("run manifest supervisor binding changed after launch")
	}
	if !manifestPathsMatchRunDir(current.ManifestPath, current.ResultPath, runDirPath) {
		return RunManifest{}, false, fmt.Errorf("run manifest binding changed after launch")
	}
	if strings.TrimSpace(current.ResultIdentity) != expectedResultIdentity {
		return RunManifest{}, false, fmt.Errorf("run manifest result binding changed after launch")
	}
	if current.ResultSealRequired != expectedSealRequired {
		return RunManifest{}, false, fmt.Errorf("run manifest result seal binding changed after launch")
	}
	current.ManifestPath = manifestPath
	current.ResultPath = filepath.Join(runDirPath, "result.md")
	current.runDir = runDir
	updated, changed, snapshot, err := refreshRunManifestObserved(current, now, inspectRunResult)
	if err != nil {
		return RunManifest{}, false, err
	}
	if !changed {
		updated.runDir = nil
		return updated, true, nil
	}
	verifyManifestBeforeWrite := func() error {
		if err := verifyAnchoredDirPath(runDir, runDirPath); err != nil {
			return fmt.Errorf("verify run directory before write: %w", err)
		}
		if currentIdentity := runDir.identityString(); currentIdentity == "" || currentIdentity != dirIdentity {
			return fmt.Errorf("run directory identity changed before write")
		}
		latestData, _, err := readManifestDataFromAnchoredDir(runDir)
		if err != nil {
			return fmt.Errorf("reread run manifest before write: %w", err)
		}
		if !bytes.Equal(latestData, manifestData) {
			return fmt.Errorf("run manifest changed during watcher refresh")
		}
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(updated.Status), "exited") {
		if err := verifyManifestBeforeWrite(); err != nil {
			updated.runDir = nil
			return RunManifest{}, false, fmt.Errorf("verify run manifest before reconciliation: %w", err)
		}
		if err := reconcileIncompleteResultTransferLockedChecked(runDir, updated, verifyManifestBeforeWrite); err != nil {
			updated.runDir = nil
			return RunManifest{}, false, err
		}
		if !updated.ResultSealRequired {
			if err := reconcileEmptyOrdinaryReservationChecked(runDir, updated, verifyManifestBeforeWrite); err != nil {
				updated.runDir = nil
				return RunManifest{}, false, err
			}
		}
	}
	terminal := !strings.EqualFold(strings.TrimSpace(updated.Status), "running")
	encoded, err := json.MarshalIndent(updated, "", "  ")
	if err != nil {
		updated.runDir = nil
		return RunManifest{}, false, fmt.Errorf("encode run manifest: %w", err)
	}
	encoded = append(encoded, '\n')
	if err := runDir.writeFileAtomicChecked("manifest.json", encoded, func() error {
		if err := verifyManifestBeforeWrite(); err != nil {
			return err
		}
		if terminal {
			if err := verifyTerminalResultForPublish(runDir, updated, snapshot); err != nil {
				return err
			}
			if err := verifyManifestBeforeWrite(); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		updated.runDir = nil
		return RunManifest{}, false, fmt.Errorf("write run manifest: %w", err)
	}
	updated.runDir = nil
	return updated, true, nil
}
