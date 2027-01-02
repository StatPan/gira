package gira

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/StatPan/gira/pkg/runbinding"
)

const (
	RunManifestSchemaVersion = "gira-run/v1"
	RunStartReportVersion    = "gira-run-start-report/v1"
	RunStatusReportVersion   = "gira-run-status-report/v1"
)

type RunManifest struct {
	SchemaVersion         string   `json:"schema_version"`
	RunID                 string   `json:"run_id"`
	Name                  string   `json:"name,omitempty"`
	Repo                  string   `json:"repo"`
	Ticket                int      `json:"ticket,omitempty"`
	Role                  string   `json:"role,omitempty"`
	Profile               string   `json:"profile,omitempty"`
	Executor              string   `json:"executor"`
	Status                string   `json:"status"`
	StartedAt             string   `json:"started_at"`
	FinishedAt            string   `json:"finished_at,omitempty"`
	WorkDir               string   `json:"work_dir,omitempty"`
	ManifestPath          string   `json:"manifest_path,omitempty"`
	PromptPath            string   `json:"prompt_path,omitempty"`
	EventLogPath          string   `json:"event_log_path,omitempty"`
	StderrLogPath         string   `json:"stderr_log_path,omitempty"`
	ResultPath            string   `json:"result_path,omitempty"`
	PullRequest           int      `json:"pull_request,omitempty"`
	HeadSHA               string   `json:"head_sha,omitempty"`
	BaseRef               string   `json:"base_ref,omitempty"`
	BaseSHA               string   `json:"base_sha,omitempty"`
	Command               []string `json:"command,omitempty"`
	CommandSummary        string   `json:"command_summary,omitempty"`
	PID                   int      `json:"pid,omitempty"`
	PIDIdentity           string   `json:"pid_identity,omitempty"`
	SupervisorPID         int      `json:"supervisor_pid,omitempty"`
	SupervisorPIDIdentity string   `json:"supervisor_pid_identity,omitempty"`
	LastObservedAt        string   `json:"last_observed_at,omitempty"`
	PublicSafe            bool     `json:"public_safe"`
	PrivateStorage        bool     `json:"private_storage"`
	SafeSummary           string   `json:"safe_summary,omitempty"`
	ResultIdentity        string   `json:"result_identity,omitempty"`
	ResultSHA256          string   `json:"result_sha256,omitempty"`
	ResultSealRequired    bool     `json:"result_seal_required,omitempty"`
	ExitCode              int      `json:"exit_code,omitempty"`
	storage               *runStorageAnchor
	runDirInfo            os.FileInfo
	runDir                *anchoredDir
	launchAnchor          *runLaunchAnchor
}

type RunStartInput struct {
	Repo              RepoRef
	Ticket            int
	Role              string
	Profile           string
	Name              string
	StateRoot         string
	WorkDir           string
	WorkDirExpression string
	Prompt            []byte
	DryRun            bool
	Apply             bool
	Exec              bool
	// ExecRequested carries CLI --exec intent into preflight without marking
	// the initial manifest status as running.
	ExecRequested bool
	Now           time.Time
	RunID         string
	Command       []string
	PID           int
	SafeSummary   string
	PromptSummary *RunPromptSummary
	PullRequest   int
	HeadSHA       string
	BaseRef       string
	BaseSHA       string
	VerifyLocal   bool
	// ExpectedLocalBinding is the binding recorded by a verified preview.
	// Apply refuses before any write or execution when the current binding
	// differs.
	ExpectedLocalBinding *runbinding.Binding
}

type RunStartReport struct {
	SchemaVersion string              `json:"schema_version"`
	DryRun        bool                `json:"dry_run"`
	Exec          bool                `json:"exec"`
	Manifest      RunManifest         `json:"manifest"`
	PromptSummary *RunPromptSummary   `json:"prompt_summary,omitempty"`
	LocalBinding  *runbinding.Binding `json:"local_binding,omitempty"`
	NextStep      string              `json:"next_step"`
}

type RunPromptSummary struct {
	SchemaVersion        string   `json:"schema_version,omitempty"`
	Role                 string   `json:"role,omitempty"`
	Profile              string   `json:"profile,omitempty"`
	Readiness            string   `json:"readiness,omitempty"`
	NextAction           string   `json:"next_action,omitempty"`
	NextSafeCommand      string   `json:"next_safe_command,omitempty"`
	IncludedContext      []string `json:"included_context,omitempty"`
	GuidancePointers     []string `json:"guidance_pointers,omitempty"`
	ExtraContextCount    int      `json:"extra_context_count,omitempty"`
	PublicSafe           bool     `json:"public_safe"`
	PrivateStorage       bool     `json:"private_storage"`
	PrivateStorageNotice string   `json:"private_storage_notice,omitempty"`
}

type RunSelectInput struct {
	Repo      RepoRef
	Ticket    int
	RunID     string
	Latest    bool
	StateRoot string
}

type RunStatusReport struct {
	SchemaVersion string        `json:"schema_version"`
	Manifest      *RunManifest  `json:"manifest,omitempty"`
	Matches       []RunManifest `json:"matches,omitempty"`
	NextStep      string        `json:"next_step"`
}

func BuildRunStartReport(input RunStartInput) (RunStartReport, error) {
	if !input.DryRun && !input.Apply {
		return RunStartReport{}, fmt.Errorf("run start requires --dry-run or --apply")
	}
	if input.DryRun && input.Apply {
		return RunStartReport{}, fmt.Errorf("use only one of --dry-run or --apply")
	}
	if !repoRefIsSet(input.Repo) {
		return RunStartReport{}, fmt.Errorf("repo is required")
	}
	if input.Ticket <= 0 {
		return RunStartReport{}, fmt.Errorf("ticket is required")
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	stateRootExpr, err := runStateRootExpression(input.StateRoot)
	if err != nil {
		return RunStartReport{}, err
	}
	root, err := runbinding.ResolveTargetPath(stateRootExpr)
	if err != nil {
		return RunStartReport{}, err
	}
	var localBinding *runbinding.Binding
	if input.DryRun && input.ExpectedLocalBinding != nil {
		return RunStartReport{}, fmt.Errorf("local binding verification requires --apply")
	}
	captureWorkDir := input.WorkDir
	if strings.TrimSpace(input.WorkDirExpression) != "" {
		captureWorkDir = input.WorkDirExpression
	}
	if input.Apply && (input.VerifyLocal || input.ExpectedLocalBinding != nil) {
		if input.ExpectedLocalBinding == nil {
			return RunStartReport{}, fmt.Errorf("--verify-local requires a preview with local_binding; re-run the preview with --verify-local")
		}
		if err := runbinding.Validate(*input.ExpectedLocalBinding); err != nil {
			return RunStartReport{}, fmt.Errorf("invalid preview local_binding: %w", err)
		}
		// Capture resolves the original state-root and workdir expressions
		// again after the final lookup, so retargeting either symlink while
		// capture is reading instructions is compared rather than masked by an
		// earlier resolution.
		current, err := runbinding.Capture(runbinding.Options{
			WorkDir:   captureWorkDir,
			StateRoot: stateRootExpr,
			Prompt:    input.Prompt,
		})
		if err != nil {
			return RunStartReport{}, fmt.Errorf("verify local binding: %v; nothing was written or executed", err)
		}
		if mismatches := runbinding.Compare(*input.ExpectedLocalBinding, current, runbinding.CompareOptions{}); len(mismatches) > 0 {
			return RunStartReport{}, fmt.Errorf("run start local binding mismatch: %s; nothing was written or executed, re-run the preview for the current local state", strings.Join(mismatches, "; "))
		}
		localBinding = &current
	}
	if input.DryRun && input.VerifyLocal {
		current, err := runbinding.Capture(runbinding.Options{
			WorkDir:   captureWorkDir,
			StateRoot: stateRootExpr,
			Prompt:    input.Prompt,
		})
		if err != nil {
			return RunStartReport{}, fmt.Errorf("capture local binding: %v", err)
		}
		localBinding = &current
	}
	runsRoot := filepath.Join(root, "runs")
	if localBinding != nil {
		// Keep the manifest workdir and runs allocation identical to the
		// verified physical paths; a symlink retarget after capture cannot
		// redirect later writes.
		input.WorkDir = localBinding.WorkDir
		runsRoot = localBinding.RunsDir
	}
	customRunID := strings.TrimSpace(input.RunID) != ""
	runID := strings.TrimSpace(input.RunID)
	if runID == "" {
		runID = generateRunID(now, input.Repo, input.Ticket)
	}
	if !isSafeRunID(runID) {
		return RunStartReport{}, fmt.Errorf("run id must contain only letters, digits, dot, underscore, or dash")
	}
	var verifiedRunDir *anchoredDir
	var verifiedWorkDir *anchoredDir
	if input.Apply && localBinding != nil {
		if input.Exec || input.ExecRequested {
			if !verifiedExecutorBindingSupported() {
				return RunStartReport{}, fmt.Errorf("verify local execution is not supported on this platform; nothing was written or executed")
			}
			executorName := "codex"
			if len(input.Command) > 0 {
				executorName = input.Command[0]
			}
			if _, err := ResolveRunExecutorExecutable(executorName); err != nil {
				return RunStartReport{}, fmt.Errorf("verify local executor: %v; nothing was written or executed", err)
			}
		}
		verifiedWorkDir, err = openVerifiedExistingDirPath(localBinding.WorkDir)
		if err != nil {
			return RunStartReport{}, fmt.Errorf("verify local workdir: %v; nothing was written or executed", err)
		}
		workDirInfo, infoErr := verifiedWorkDir.identityInfo()
		if infoErr != nil || !localBinding.MatchesWorkDir(workDirInfo) {
			_ = verifiedWorkDir.close()
			if infoErr != nil {
				return RunStartReport{}, fmt.Errorf("inspect verified workdir: %v; nothing was written or executed", infoErr)
			}
			return RunStartReport{}, fmt.Errorf("workdir %q no longer matches the verified local binding; nothing was written or executed", localBinding.WorkDir)
		}
		runsDirHandle, err := openVerifiedStorageDirs(localBinding.StateRoot, localBinding.RunsDir)
		if err != nil {
			_ = verifiedWorkDir.close()
			return RunStartReport{}, fmt.Errorf("verify local storage: %v; nothing was written or executed", err)
		}
		allocatedRunID, runDirHandle, allocErr := allocateRunIDAnchored(runsDirHandle, runID, input.Repo, input.Ticket, now, customRunID)
		closeErr := runsDirHandle.close()
		if allocErr != nil {
			_ = verifiedWorkDir.close()
			return RunStartReport{}, allocErr
		}
		if closeErr != nil {
			_ = runDirHandle.close()
			_ = verifiedWorkDir.close()
			return RunStartReport{}, fmt.Errorf("close verified runs directory: %w", closeErr)
		}
		runID = allocatedRunID
		verifiedRunDir = runDirHandle
	}
	if input.Apply && localBinding == nil {
		allocatedRunID, err := allocateRunID(runsRoot, runID, input.Repo, input.Ticket, now, customRunID)
		if err != nil {
			return RunStartReport{}, err
		}
		runID = allocatedRunID
	}
	runDir := filepath.Join(runsRoot, runID)
	manifestPath := filepath.Join(runDir, "manifest.json")
	promptPath := filepath.Join(runDir, "prompt.json")
	eventLogPath := filepath.Join(runDir, "events.jsonl")
	stderrLogPath := filepath.Join(runDir, "stderr.log")
	resultPath := filepath.Join(runDir, "result.md")
	status := "prepared"
	if input.DryRun {
		status = "dry-run"
	}
	if input.Exec {
		status = "running"
	}
	command := input.Command
	if len(command) == 0 {
		command = DefaultCodexRunCommand(input.WorkDir, resultPath)
	}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
		Name:           strings.TrimSpace(input.Name),
		Repo:           input.Repo.FullName(),
		Ticket:         input.Ticket,
		Role:           strings.TrimSpace(input.Role),
		Profile:        strings.TrimSpace(input.Profile),
		Executor:       "codex",
		Status:         status,
		StartedAt:      now.Format(time.RFC3339Nano),
		WorkDir:        filepath.Clean(input.WorkDir),
		ManifestPath:   manifestPath,
		PromptPath:     promptPath,
		EventLogPath:   eventLogPath,
		StderrLogPath:  stderrLogPath,
		ResultPath:     resultPath,
		PullRequest:    input.PullRequest,
		HeadSHA:        strings.TrimSpace(input.HeadSHA),
		BaseRef:        trimASCIIWhitespace(input.BaseRef),
		BaseSHA:        strings.TrimSpace(input.BaseSHA),
		Command:        command,
		CommandSummary: shellQuote(command) + " < " + promptPath + " > " + eventLogPath + " 2> " + stderrLogPath,
		PID:            input.PID,
		PublicSafe:     false,
		PrivateStorage: true,
		SafeSummary:    strings.TrimSpace(input.SafeSummary),
	}
	if verifiedRunDir != nil {
		manifest.storage = &runStorageAnchor{dir: verifiedRunDir, workDir: verifiedWorkDir, path: runDir}
	}
	report := RunStartReport{
		SchemaVersion: RunStartReportVersion,
		DryRun:        input.DryRun,
		Exec:          input.Exec,
		Manifest:      manifest,
		PromptSummary: input.PromptSummary,
		LocalBinding:  localBinding,
		NextStep:      fmt.Sprintf("gira run status --id %s", runID),
	}
	if input.DryRun {
		return report, nil
	}
	if manifest.storage != nil {
		if len(input.Prompt) > 0 {
			if err := manifest.storage.writeFileExclusive("prompt.json", input.Prompt); err != nil {
				_ = manifest.storage.Close()
				return RunStartReport{}, fmt.Errorf("write run prompt: %w", err)
			}
			manifest.storage.promptSHA256 = sha256HexBytes(input.Prompt)
		}
		if err := WriteRunManifest(manifest); err != nil {
			_ = manifest.storage.Close()
			return RunStartReport{}, err
		}
		return report, nil
	}
	if len(input.Prompt) > 0 {
		if err := os.WriteFile(promptPath, input.Prompt, 0o600); err != nil {
			return RunStartReport{}, fmt.Errorf("write run prompt: %w", err)
		}
	}
	if err := WriteRunManifest(manifest); err != nil {
		return RunStartReport{}, err
	}
	return report, nil
}

func allocateRunID(runsRoot string, initialRunID string, repo RepoRef, ticket int, now time.Time, customRunID bool) (string, error) {
	if err := os.MkdirAll(runsRoot, 0o700); err != nil {
		return "", fmt.Errorf("create run root: %w", err)
	}
	runID := initialRunID
	for attempt := 0; attempt < 5; attempt++ {
		runDir := filepath.Join(runsRoot, runID)
		if err := os.Mkdir(runDir, 0o700); err == nil {
			return runID, nil
		} else if !os.IsExist(err) {
			return "", fmt.Errorf("create run directory: %w", err)
		}
		if customRunID {
			return "", fmt.Errorf("run id %q already exists", runID)
		}
		runID = generateRunID(now, repo, ticket)
	}
	return "", fmt.Errorf("could not allocate unique run id")
}

func DefaultCodexRunCommand(workDir string, resultPath string) []string {
	args := []string{"codex", "exec", "--json"}
	if strings.TrimSpace(workDir) != "" {
		args = append(args, "-C", filepath.Clean(workDir))
	}
	if strings.TrimSpace(resultPath) != "" {
		args = append(args, "-o", filepath.Clean(resultPath))
	}
	return append(args, "-")
}

func WriteRunManifest(manifest RunManifest) error {
	if strings.TrimSpace(manifest.ManifestPath) == "" {
		return fmt.Errorf("manifest path is required")
	}
	if manifest.storage != nil && manifest.ResultIdentity == "" {
		manifest.ResultIdentity = manifest.storage.resultIdentity
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode run manifest: %w", err)
	}
	data = append(data, '\n')
	if manifest.launchAnchor != nil {
		return manifest.launchAnchor.writeManifest(data)
	}
	if manifest.storage != nil {
		return manifest.storage.writeManifest(manifest.ManifestPath, data)
	}
	if err := writeRunManifestFileAtomic(manifest.ManifestPath, data); err != nil {
		return fmt.Errorf("write run manifest: %w", err)
	}
	return nil
}

func writeRunManifestFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create run manifest directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".manifest.json.tmp-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

// LockRunManifest locks the run directory for a manifest state transition.
// Verified manifests and pinned launch bindings use their anchored handle;
// other ordinary manifests lock the directory path so launchers serialize with
// completion and status updates.
func LockRunManifest(manifest RunManifest) (func(), error) {
	if manifest.storage != nil && manifest.storage.dir != nil {
		return manifest.storage.dir.lock()
	}
	if manifest.launchAnchor != nil {
		if err := manifest.launchAnchor.verify(); err != nil {
			return nil, err
		}
		return manifest.launchAnchor.dir.lock()
	}
	if strings.TrimSpace(manifest.ManifestPath) == "" {
		return nil, fmt.Errorf("run manifest path is required for locking")
	}
	return lockRunDirectoryPath(filepath.Dir(manifest.ManifestPath))
}

// ReloadLockedRunManifest reads the persisted manifest while the caller holds
// LockRunManifest and verifies its run identity against the in-memory copy.
func ReloadLockedRunManifest(manifest RunManifest) (RunManifest, error) {
	var data []byte
	if manifest.storage != nil && manifest.storage.dir != nil {
		if err := manifest.storage.verifyPath(); err != nil {
			return RunManifest{}, err
		}
		file, err := manifest.storage.dir.openRead("manifest.json")
		if err != nil {
			return RunManifest{}, fmt.Errorf("open persisted run manifest: %w", err)
		}
		readData, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil {
			return RunManifest{}, fmt.Errorf("read persisted run manifest: %w", readErr)
		}
		if closeErr != nil {
			return RunManifest{}, fmt.Errorf("close persisted run manifest: %w", closeErr)
		}
		data = readData
	} else if manifest.launchAnchor != nil {
		if err := manifest.launchAnchor.verify(); err != nil {
			return RunManifest{}, err
		}
		file, err := manifest.launchAnchor.dir.openRead("manifest.json")
		if err != nil {
			return RunManifest{}, fmt.Errorf("open persisted run manifest: %w", err)
		}
		readData, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil {
			return RunManifest{}, fmt.Errorf("read persisted run manifest: %w", readErr)
		}
		if closeErr != nil {
			return RunManifest{}, fmt.Errorf("close persisted run manifest: %w", closeErr)
		}
		data = readData
	} else {
		if strings.TrimSpace(manifest.ManifestPath) == "" {
			return RunManifest{}, fmt.Errorf("run manifest path is required for reload")
		}
		readData, err := os.ReadFile(manifest.ManifestPath)
		if err != nil {
			return RunManifest{}, fmt.Errorf("read persisted run manifest: %w", err)
		}
		data = readData
	}
	var current RunManifest
	if err := json.Unmarshal(data, &current); err != nil {
		return RunManifest{}, fmt.Errorf("decode persisted run manifest: %w", err)
	}
	if current.RunID != manifest.RunID {
		return RunManifest{}, fmt.Errorf("persisted run manifest run_id %q does not match %q", current.RunID, manifest.RunID)
	}
	if !strings.EqualFold(strings.TrimSpace(current.Repo), strings.TrimSpace(manifest.Repo)) {
		return RunManifest{}, fmt.Errorf("persisted run manifest repo %q does not match %q", current.Repo, manifest.Repo)
	}
	if manifest.Ticket > 0 && current.Ticket != manifest.Ticket {
		return RunManifest{}, fmt.Errorf("persisted run manifest ticket #%d does not match #%d", current.Ticket, manifest.Ticket)
	}
	current.storage = manifest.storage
	current.runDir = manifest.runDir
	current.runDirInfo = manifest.runDirInfo
	current.launchAnchor = manifest.launchAnchor
	return current, nil
}

// FillStoredResultIdentity copies the verified result identity recorded by
// the launcher into the manifest before it is written or reported.
func (m *RunManifest) FillStoredResultIdentity() {
	if m == nil || m.ResultIdentity != "" {
		return
	}
	if m.storage != nil && m.storage.resultIdentity != "" {
		m.ResultIdentity = m.storage.resultIdentity
		return
	}
	if m.launchAnchor != nil && m.launchAnchor.resultIdentity != "" {
		m.ResultIdentity = m.launchAnchor.resultIdentity
	}
}

func writeSelectedRunManifest(manifest RunManifest) error {
	return withRunDir(manifest, func(runDir *anchoredDir) error {
		if manifest.ManifestPath != filepath.Join(runDir.path, "manifest.json") {
			return fmt.Errorf("run manifest path %q does not match selected run directory %q", manifest.ManifestPath, runDir.path)
		}
		data, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return fmt.Errorf("encode run manifest: %w", err)
		}
		data = append(data, '\n')
		return runDir.writeFileAtomic("manifest.json", data)
	})
}

// CloseRunStorage releases the verified run-directory handle, if any.
func (m *RunManifest) CloseRunStorage() error {
	if m == nil || m.storage == nil {
		return nil
	}
	err := m.storage.Close()
	m.storage = nil
	return err
}

func BuildRunStatusReport(input RunSelectInput) (RunStatusReport, error) {
	manifest, matches, err := selectRunManifest(input)
	if err != nil {
		return RunStatusReport{}, err
	}
	next := "run is ready for collection"
	if manifest != nil {
		refreshed, err := refreshAndPersistSelectedRunManifest(*manifest, time.Now().UTC())
		if err != nil {
			_ = manifest.CloseSelectedRun()
			return RunStatusReport{}, err
		}
		for i := range matches {
			if matches[i].RunID == refreshed.RunID {
				matches[i] = refreshed
				break
			}
		}
		manifest = &refreshed
		if manifest.Status == RunStatusNotReviewed {
			next = fmt.Sprintf("run %s is not reviewed because no tool execution was recorded; start a new reviewer run and do not create a receipt", manifest.RunID)
		} else {
			next = fmt.Sprintf("gira run collect --id %s", manifest.RunID)
		}
	}
	return RunStatusReport{SchemaVersion: RunStatusReportVersion, Manifest: manifest, Matches: matches, NextStep: next}, nil
}

func refreshAndPersistSelectedRunManifest(manifest RunManifest, now time.Time) (RunManifest, error) {
	var refreshed RunManifest
	err := withRunDir(manifest, func(runDir *anchoredDir) error {
		afterSelectedRunVerifyBeforeLock()
		unlock, err := runDir.lock()
		if err != nil {
			return fmt.Errorf("lock selected run directory: %w", err)
		}
		defer unlock()
		if err := verifySelectedRunPath(manifest); err != nil {
			return fmt.Errorf("selected run directory changed while waiting for lock: %w", err)
		}
		manifestFile, err := runDir.openRead("manifest.json")
		if err != nil {
			return fmt.Errorf("open selected run manifest: %w", err)
		}
		data, readErr := io.ReadAll(manifestFile)
		closeErr := manifestFile.Close()
		if readErr != nil {
			return fmt.Errorf("read selected run manifest: %w", readErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close selected run manifest: %w", closeErr)
		}
		var current RunManifest
		if err := json.Unmarshal(data, &current); err != nil {
			return fmt.Errorf("read selected run manifest: %w", err)
		}
		if current.RunID != manifest.RunID {
			return fmt.Errorf("selected run manifest run_id %q does not match %q", current.RunID, manifest.RunID)
		}
		if current.Ticket != manifest.Ticket || !strings.EqualFold(strings.TrimSpace(current.Repo), strings.TrimSpace(manifest.Repo)) {
			return fmt.Errorf("selected run manifest binding changed after selection")
		}
		current.ManifestPath = manifest.ManifestPath
		current.ResultPath = manifest.ResultPath
		current.runDir = manifest.runDir
		current.runDirInfo = manifest.runDirInfo
		updated, changed, snapshot, err := refreshRunManifestObserved(current, now, func(m RunManifest, requireSeal, finalized bool) (bool, bool, string, string, int, error) {
			return inspectRunResultInDir(m, runDir, requireSeal, finalized)
		})
		if err != nil {
			return err
		}
		verifyManifestBeforeWrite := func() error {
			if err := verifySelectedRunPath(manifest); err != nil {
				return fmt.Errorf("verify selected run directory before write: %w", err)
			}
			latest, _, err := readManifestDataFromAnchoredDir(runDir)
			if err != nil {
				return fmt.Errorf("reread selected run manifest before write: %w", err)
			}
			if !bytes.Equal(latest, data) {
				return fmt.Errorf("selected run manifest changed during status refresh")
			}
			return nil
		}
		if strings.EqualFold(strings.TrimSpace(updated.Status), "exited") {
			if err := reconcileIncompleteResultTransferLockedChecked(runDir, updated, verifyManifestBeforeWrite); err != nil {
				return err
			}
			if !updated.ResultSealRequired {
				if err := reconcileEmptyOrdinaryReservationChecked(runDir, updated, verifyManifestBeforeWrite); err != nil {
					return err
				}
			}
		}
		refreshed = updated
		if !changed {
			return nil
		}
		encoded, err := json.MarshalIndent(refreshed, "", "  ")
		if err != nil {
			return fmt.Errorf("encode run manifest: %w", err)
		}
		encoded = append(encoded, '\n')
		terminal := !strings.EqualFold(strings.TrimSpace(refreshed.Status), "running")
		if err := runDir.writeFileAtomicChecked("manifest.json", encoded, func() error {
			if err := verifyManifestBeforeWrite(); err != nil {
				return err
			}
			if terminal {
				if err := verifyTerminalResultForPublish(runDir, refreshed, snapshot); err != nil {
					return err
				}
				if err := verifyManifestBeforeWrite(); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("write run manifest: %w", err)
		}
		return nil
	})
	if err != nil {
		return RunManifest{}, err
	}
	return refreshed, nil
}

// Test hooks used by package tests to simulate result/liveness races.
var (
	runProcessRunning                = processRunning
	afterRunResultInspect            = func() {}
	afterRunResultFileStat           = func() {}
	afterSelectOpenRunsDir           = func() {}
	afterSelectedRunVerifyBeforeLock = func() {}
)

func RefreshRunManifest(manifest RunManifest, now time.Time) (RunManifest, bool, error) {
	return refreshRunManifest(manifest, now, inspectRunResult)
}

type runResultSnapshot struct {
	exists     bool
	hasContent bool
	digest     string
	identity   string
	exitCode   int
}

func runManifestProcessAlive(manifest RunManifest) bool {
	if manifest.PID > 0 && runProcessRunning(manifest.PID, manifest.PIDIdentity) {
		return true
	}
	if manifest.SupervisorPID > 0 && manifest.SupervisorPID != manifest.PID &&
		runProcessRunning(manifest.SupervisorPID, manifest.SupervisorPIDIdentity) {
		return true
	}
	return false
}

func refreshRunManifest(manifest RunManifest, now time.Time, inspect func(RunManifest, bool, bool) (bool, bool, string, string, int, error)) (RunManifest, bool, error) {
	refreshed, changed, _, err := refreshRunManifestObserved(manifest, now, inspect)
	return refreshed, changed, err
}

func refreshRunManifestObserved(manifest RunManifest, now time.Time, inspect func(RunManifest, bool, bool) (bool, bool, string, string, int, error)) (RunManifest, bool, runResultSnapshot, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	normalizedStatus := strings.ToLower(strings.TrimSpace(manifest.Status))
	if normalizedStatus != "running" {
		if normalizedStatus == "completed" || normalizedStatus == RunStatusNotReviewed {
			exists, hasContent, digest, identity, exitCode, err := inspect(manifest, manifest.ResultSealRequired, true)
			snapshot := runResultSnapshot{exists: exists, hasContent: hasContent, digest: digest, identity: identity, exitCode: exitCode}
			if err != nil {
				return manifest, false, snapshot, fmt.Errorf("verify completed run result: %w", err)
			}
			if !exists || !hasContent {
				return manifest, false, snapshot, fmt.Errorf("completed run result is missing or empty")
			}
			if exitCode != 0 {
				return manifest, false, snapshot, fmt.Errorf("completed run result came from an unsuccessful executor (exit code %d)", exitCode)
			}
			if manifest.ResultSHA256 != "" && digest != manifest.ResultSHA256 {
				return manifest, false, snapshot, fmt.Errorf("completed run result changed after completion")
			}
			changed := false
			if manifest.ResultIdentity == "" && identity != "" {
				manifest.ResultIdentity = identity
				changed = true
			}
			if manifest.ResultSHA256 == "" {
				manifest.ResultSHA256 = digest
				changed = true
			}
			canonicalStatus := normalizedStatus
			if normalizedStatus == "completed" {
				notReviewed, err := reviewerRunRecordedWithoutTools(manifest)
				if err != nil {
					return manifest, false, snapshot, err
				}
				if notReviewed {
					canonicalStatus = RunStatusNotReviewed
				}
			}
			if manifest.Status != canonicalStatus {
				manifest.Status = canonicalStatus
				changed = true
			}
			return manifest, changed, snapshot, nil
		}
		return manifest, false, runResultSnapshot{}, nil
	}
	refreshed := manifest
	if refreshed.Status != "running" {
		refreshed.Status = "running"
	}
	refreshed.LastObservedAt = now.Format(time.RFC3339)
	processAlive := runManifestProcessAlive(manifest)
	finalized := !processAlive
	exists, hasContent, digest, identity, exitCode, err := inspect(manifest, manifest.ResultSealRequired && finalized, finalized)
	afterRunResultInspect()
	snapshot := runResultSnapshot{exists: exists, hasContent: hasContent, digest: digest, identity: identity, exitCode: exitCode}
	if err != nil {
		return manifest, false, snapshot, fmt.Errorf("verify running run result: %w", err)
	}
	if exists && hasContent && finalized && exitCode == 0 {
		status := "completed"
		notReviewed, err := reviewerRunRecordedWithoutTools(manifest)
		if err != nil {
			return manifest, false, snapshot, err
		}
		if notReviewed {
			status = RunStatusNotReviewed
		}
		refreshed.Status = status
		refreshed.ResultSHA256 = digest
		if identity != "" && refreshed.ResultIdentity == "" {
			refreshed.ResultIdentity = identity
		}
		refreshed.FinishedAt = refreshed.LastObservedAt
		return refreshed, true, snapshot, nil
	}
	if manifest.PID > 0 && !processAlive {
		refreshed.Status = "exited"
		refreshed.ExitCode = exitCode
		refreshed.ResultSHA256 = ""
		refreshed.FinishedAt = refreshed.LastObservedAt
		return refreshed, true, snapshot, nil
	}
	return refreshed, refreshed.LastObservedAt != manifest.LastObservedAt, snapshot, nil
}

func FormatRunStart(report RunStartReport) string {
	m := report.Manifest
	mode := "prepared"
	if report.DryRun {
		mode = "dry-run"
	} else if report.Exec {
		mode = "running"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "run start: %s status=%s repo=%s ticket=#%d\n", m.RunID, mode, m.Repo, m.Ticket)
	fmt.Fprintf(&b, "manifest: %s\n", m.ManifestPath)
	fmt.Fprintf(&b, "prompt: %s\n", m.PromptPath)
	fmt.Fprintf(&b, "events: %s\n", m.EventLogPath)
	fmt.Fprintf(&b, "stderr: %s\n", m.StderrLogPath)
	fmt.Fprintf(&b, "result: %s\n", m.ResultPath)
	if m.PID > 0 {
		fmt.Fprintf(&b, "pid: %d\n", m.PID)
	}
	if report.PromptSummary != nil {
		summary := report.PromptSummary
		fmt.Fprintf(&b, "handoff: schema=%s role=%s readiness=%s next=%s\n", valueOrUnknown(summary.SchemaVersion), valueOrUnknown(summary.Role), valueOrUnknown(summary.Readiness), valueOrUnknown(summary.NextAction))
		if len(summary.IncludedContext) > 0 {
			fmt.Fprintf(&b, "context included: %s\n", strings.Join(summary.IncludedContext, ", "))
		}
		if len(summary.GuidancePointers) > 0 {
			fmt.Fprintf(&b, "policy pointers: %s\n", strings.Join(summary.GuidancePointers, ", "))
		}
		if summary.ExtraContextCount > 0 {
			fmt.Fprintf(&b, "extra context notes: %d\n", summary.ExtraContextCount)
		}
		if strings.TrimSpace(summary.PrivateStorageNotice) != "" {
			fmt.Fprintf(&b, "storage: %s\n", summary.PrivateStorageNotice)
		}
	}
	fmt.Fprintf(&b, "command: %s\n", m.CommandSummary)
	fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	return b.String()
}

func SummarizeTicketHandoffPrompt(handoff TicketHandoffReport) RunPromptSummary {
	included := []string{
		"ticket metadata",
		"ticket body",
		"goal/scope/acceptance",
		"expected evidence",
		"branch policy",
		"linked PR state",
		"next Gira action",
		"public-safe/private-storage flags",
	}
	if strings.TrimSpace(handoff.WorkOrder.ExpectedDelivery) != "" {
		included = append(included, "expected delivery")
	}
	if strings.TrimSpace(handoff.WorkOrder.ReviewGuidance) != "" {
		included = append(included, "review guidance")
	}
	if handoff.RolePacket != nil {
		included = append(included, "role packet")
	}
	if len(handoff.OperatorContext) > 0 {
		included = append(included, "operator extra notes")
	}
	guidance := []string{}
	for _, item := range handoff.Guidance {
		path := strings.TrimSpace(item.Path)
		if path == "" {
			continue
		}
		status := strings.TrimSpace(item.Status)
		if status != "" {
			path += " (" + status + ")"
		}
		guidance = append(guidance, path)
	}
	notice := strings.TrimSpace(handoff.StorageNotice)
	if notice == "" {
		notice = "prompt is written to private local Gira state; it is not public-safe by default"
	}
	return RunPromptSummary{
		SchemaVersion:        handoff.SchemaVersion,
		Role:                 handoff.Role,
		Profile:              handoff.Profile,
		Readiness:            handoff.Readiness.Readiness,
		NextAction:           handoff.NextAction,
		NextSafeCommand:      handoff.NextSafeCommand,
		IncludedContext:      included,
		GuidancePointers:     guidance,
		ExtraContextCount:    len(handoff.OperatorContext),
		PublicSafe:           handoff.PublicSafe,
		PrivateStorage:       handoff.PrivateStorage,
		PrivateStorageNotice: notice,
	}
}

func FormatRunStatus(report RunStatusReport) string {
	if report.Manifest == nil {
		return "run status: no matching local runs\n"
	}
	m := report.Manifest
	var b strings.Builder
	fmt.Fprintf(&b, "run status: %s status=%s repo=%s ticket=#%d\n", m.RunID, m.Status, m.Repo, m.Ticket)
	if m.PID > 0 {
		fmt.Fprintf(&b, "pid: %d\n", m.PID)
	}
	fmt.Fprintf(&b, "manifest: %s\n", m.ManifestPath)
	fmt.Fprintf(&b, "result: %s\n", m.ResultPath)
	if strings.TrimSpace(m.SafeSummary) != "" {
		fmt.Fprintf(&b, "summary: %s\n", m.SafeSummary)
	}
	fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	return b.String()
}

func openRunDirForManifest(manifest RunManifest) (*anchoredDir, error) {
	manifestPath := strings.TrimSpace(manifest.ManifestPath)
	if manifestPath == "" {
		resultPath := strings.TrimSpace(manifest.ResultPath)
		if resultPath == "" {
			return nil, fmt.Errorf("run result path is missing")
		}
		if filepath.Base(resultPath) != "result.md" {
			return nil, fmt.Errorf("run result path %q is not a run result file", resultPath)
		}
		manifestPath = filepath.Join(filepath.Dir(resultPath), "manifest.json")
	}
	runDirPath := filepath.Dir(manifestPath)
	if !filepath.IsAbs(runDirPath) {
		return nil, fmt.Errorf("run directory %q is not absolute", runDirPath)
	}
	runDir, err := openVerifiedExistingDirPath(runDirPath)
	if err != nil {
		return nil, err
	}
	if manifest.runDirInfo != nil {
		currentInfo, infoErr := runDir.identityInfo()
		if infoErr != nil || !os.SameFile(manifest.runDirInfo, currentInfo) {
			_ = runDir.close()
			if infoErr != nil {
				return nil, fmt.Errorf("inspect selected run directory: %w", infoErr)
			}
			return nil, fmt.Errorf("selected run directory %q changed after selection", runDirPath)
		}
	}
	return runDir, nil
}

func verifySelectedRunPath(manifest RunManifest) error {
	if manifest.runDir == nil {
		return nil
	}
	runDirPath := filepath.Dir(manifest.ManifestPath)
	current, err := openVerifiedExistingDirPath(runDirPath)
	if err != nil {
		return fmt.Errorf("selected run directory %q is no longer available: %w", runDirPath, err)
	}
	defer current.close()
	pinnedInfo, err := manifest.runDir.identityInfo()
	if err != nil {
		return fmt.Errorf("inspect selected run directory: %w", err)
	}
	currentInfo, err := current.identityInfo()
	if err != nil {
		return fmt.Errorf("inspect selected run directory path: %w", err)
	}
	if !os.SameFile(pinnedInfo, currentInfo) {
		return fmt.Errorf("selected run directory %q changed after selection", runDirPath)
	}
	return nil
}

func withRunDir(manifest RunManifest, fn func(*anchoredDir) error) error {
	if manifest.runDir != nil {
		if err := verifySelectedRunPath(manifest); err != nil {
			return err
		}
		return fn(manifest.runDir)
	}
	runDir, err := openRunDirForManifest(manifest)
	if err != nil {
		return err
	}
	defer runDir.close()
	return fn(runDir)
}

func checkResultIdentity(manifest RunManifest, file *os.File, info os.FileInfo) error {
	if manifest.ResultIdentity == "" {
		return nil
	}
	current := fileSystemIdentity(file, info)
	if current == "" || current != manifest.ResultIdentity {
		return fmt.Errorf("run result file identity changed after launcher reservation")
	}
	return nil
}

func readRunResultBytes(manifest RunManifest) ([]byte, error) {
	var data []byte
	err := withRunDir(manifest, func(runDir *anchoredDir) error {
		file, err := runDir.openRead("result.md")
		if err != nil {
			return err
		}
		info, statErr := file.Stat()
		if statErr != nil {
			_ = file.Close()
			return statErr
		}
		if err := checkResultIdentity(manifest, file, info); err != nil {
			_ = file.Close()
			return err
		}
		identity := fileSystemIdentity(file, info)
		readData, readErr := io.ReadAll(file)
		afterInfo, afterStatErr := file.Stat()
		closeErr := file.Close()
		if readErr != nil {
			return readErr
		}
		if afterStatErr != nil {
			return afterStatErr
		}
		if closeErr != nil {
			return closeErr
		}
		if afterInfo.Size() != info.Size() || int64(len(readData)) != info.Size() {
			return fmt.Errorf("run result changed during inspection")
		}
		seal, err := readRunResultSeal(runDir)
		if err != nil {
			return fmt.Errorf("read run result seal: %w", err)
		}
		if seal == nil && manifest.ResultSealRequired {
			return fmt.Errorf("verified executor result is missing supervisor seal")
		}
		if err := verifyRunResultSeal(seal, identity, info.Size(), sha256HexBytes(readData)); err != nil {
			return err
		}
		if seal != nil && seal.ExitCode != 0 {
			return fmt.Errorf("verified executor result came from an unsuccessful executor (exit code %d)", seal.ExitCode)
		}
		data = readData
		return nil
	})
	if err != nil {
		return nil, err
	}
	if manifest.ResultSHA256 != "" && sha256HexBytes(data) != manifest.ResultSHA256 {
		return nil, fmt.Errorf("run result digest changed after completion")
	}
	return data, nil
}

func verifyResultEntryMatches(runDir *anchoredDir, expected os.FileInfo, checkSize bool) error {
	entry, err := runDir.openRead("result.md")
	if err != nil {
		return fmt.Errorf("verify run result directory entry: %w", err)
	}
	entryInfo, statErr := entry.Stat()
	closeErr := entry.Close()
	if statErr != nil {
		return fmt.Errorf("inspect run result directory entry: %w", statErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close run result directory entry: %w", closeErr)
	}
	if !os.SameFile(expected, entryInfo) {
		return fmt.Errorf("run result directory entry changed during inspection")
	}
	if checkSize && entryInfo.Size() != expected.Size() {
		return fmt.Errorf("run result directory entry size changed during inspection")
	}
	return nil
}

func inspectRunResultInDir(manifest RunManifest, runDir *anchoredDir, requireSeal bool, finalized bool) (bool, bool, string, string, int, error) {
	pending, pendingErr := runResultTransferPending(runDir)
	if pendingErr != nil {
		return false, false, "", "", 0, fmt.Errorf("inspect run result transfer marker: %w", pendingErr)
	}
	if pending {
		return false, false, "", "", 0, nil
	}
	seal, sealErr := readRunResultSeal(runDir)
	if sealErr != nil {
		return false, false, "", "", 0, fmt.Errorf("read run result seal: %w", sealErr)
	}
	file, err := runDir.openRead("result.md")
	if err != nil {
		if os.IsNotExist(err) {
			if seal != nil {
				return false, false, "", "", 0, fmt.Errorf("sealed run result is missing")
			}
			markerIdentity, markerDigest, markerInfo, markerErr := readResultTransferCompleteMarkerInfo(runDir)
			if markerErr != nil {
				return false, false, "", "", 0, fmt.Errorf("inspect missing run result transfer completion marker: %w", markerErr)
			}
			if markerInfo != nil {
				if err := validateCommittedResultTransferCompleteMarker(markerIdentity, markerDigest); err != nil {
					return false, false, "", "", 0, fmt.Errorf("inspect missing run result transfer completion marker: %w", err)
				}
				if manifest.ResultSealRequired || manifest.ResultIdentity == "" ||
					markerIdentity != manifest.ResultIdentity ||
					!strings.EqualFold(markerDigest, sha256HexBytes(nil)) {
					return false, false, "", "", 0, fmt.Errorf("run result is missing for committed transfer completion marker")
				}
			}
			return false, false, "", "", 0, nil
		}
		return false, false, "", "", 0, err
	}
	info, statErr := file.Stat()
	if statErr != nil {
		_ = file.Close()
		return false, false, "", "", 0, statErr
	}
	if err := checkResultIdentity(manifest, file, info); err != nil {
		_ = file.Close()
		return false, false, "", "", 0, err
	}
	identity := fileSystemIdentity(file, info)
	afterRunResultFileStat()
	data, readErr := io.ReadAll(file)
	afterInfo, afterStatErr := file.Stat()
	closeErr := file.Close()
	if readErr != nil {
		return false, false, "", "", 0, readErr
	}
	if afterStatErr != nil {
		return false, false, "", "", 0, afterStatErr
	}
	if closeErr != nil {
		return false, false, "", "", 0, closeErr
	}
	digest := sha256HexBytes(data)
	hasContent := len(strings.TrimSpace(string(data))) > 0
	exitCode := 0
	if seal != nil {
		exitCode = seal.ExitCode
	}
	pendingAfter, pendingAfterErr := runResultTransferPending(runDir)
	if pendingAfterErr != nil {
		return false, false, "", "", 0, fmt.Errorf("inspect run result transfer marker after read: %w", pendingAfterErr)
	}
	if pendingAfter {
		return false, false, "", "", 0, nil
	}
	if entryErr := verifyResultEntryMatches(runDir, info, finalized); entryErr != nil {
		if !finalized {
			// A live supervisor may remove or finalize the transient reservation
			// while an unfinalized result is being inspected. Keep the run live
			// and enforce strict identity checks after process exit.
			return false, false, "", "", 0, nil
		}
		return false, false, "", "", 0, entryErr
	}
	sealAfter, sealAfterErr := readRunResultSeal(runDir)
	if sealAfterErr != nil {
		return false, false, "", "", 0, fmt.Errorf("read run result seal after inspection: %w", sealAfterErr)
	}
	if !finalized {
		// A live supervisor may publish its seal while an unfinalized result is
		// being inspected. Keep reporting the running state; the finalized
		// refresh after supervisor exit enforces the strict seal checks.
		if sealAfter != nil {
			exitCode = sealAfter.ExitCode
		}
		return true, hasContent, digest, identity, exitCode, nil
	}
	if (seal == nil) != (sealAfter == nil) {
		return false, false, "", "", 0, fmt.Errorf("run result seal changed during inspection")
	}
	if seal != nil && *seal != *sealAfter {
		return false, false, "", "", 0, fmt.Errorf("run result seal changed during inspection")
	}
	if afterInfo.Size() != info.Size() || int64(len(data)) != info.Size() {
		return false, false, "", "", 0, fmt.Errorf("run result changed during inspection")
	}
	if seal == nil && requireSeal && len(data) > 0 {
		return false, false, "", "", 0, fmt.Errorf("verified executor result is missing supervisor seal")
	}
	if err := verifyRunResultSeal(seal, identity, info.Size(), digest); err != nil {
		return false, false, "", "", 0, err
	}
	markerIdentity, markerDigest, markerInfo, markerErr := readResultTransferCompleteMarkerInfo(runDir)
	if markerErr != nil {
		return false, false, "", "", 0, fmt.Errorf("read result transfer completion marker: %w", markerErr)
	}
	if markerInfo != nil {
		if err := validateCommittedResultTransferCompleteMarker(markerIdentity, markerDigest); err != nil {
			return false, false, "", "", 0, fmt.Errorf("read result transfer completion marker: %w", err)
		}
		if markerIdentity != identity {
			return false, false, "", "", 0, fmt.Errorf("run result identity does not match transfer completion marker")
		}
		if !strings.EqualFold(markerDigest, digest) {
			return false, false, "", "", 0, fmt.Errorf("run result content does not match transfer completion marker")
		}
	}
	return true, hasContent, digest, identity, exitCode, nil
}

func inspectRunResult(manifest RunManifest, requireSeal bool, finalized bool) (bool, bool, string, string, int, error) {
	var exists, hasContent bool
	var digest, identity string
	var exitCode int
	err := withRunDir(manifest, func(runDir *anchoredDir) error {
		var inspectErr error
		exists, hasContent, digest, identity, exitCode, inspectErr = inspectRunResultInDir(manifest, runDir, requireSeal, finalized)
		return inspectErr
	})
	if err != nil {
		return false, false, "", "", 0, err
	}
	return exists, hasContent, digest, identity, exitCode, nil
}

func ReadRunResult(manifest RunManifest) (string, error) {
	if strings.TrimSpace(manifest.ResultPath) == "" {
		return "", fmt.Errorf("run result path is missing")
	}
	data, err := readRunResultBytes(manifest)
	if err != nil {
		return "", fmt.Errorf("read run result: %w", err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return "", fmt.Errorf("run result is empty; wait for the run to write its result")
	}
	return string(data), nil
}

func selectRunManifest(input RunSelectInput) (*RunManifest, []RunManifest, error) {
	root, err := runStateRoot(input.StateRoot)
	if err != nil {
		return nil, nil, err
	}
	runsRoot := filepath.Join(root, "runs")
	physicalRunsRoot, err := runbinding.ResolveTargetPath(runsRoot)
	if err != nil {
		return nil, nil, err
	}
	runsHandle, err := openVerifiedExistingDirPath(physicalRunsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("open runs directory: %w", err)
	}
	defer runsHandle.close()
	afterSelectOpenRunsDir()
	entries, err := runsHandle.readDir()
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("read run root: %w", err)
	}
	if err := verifyAnchoredDirPath(runsHandle, physicalRunsRoot); err != nil {
		return nil, nil, fmt.Errorf("verify runs directory: %w", err)
	}
	var manifests []RunManifest
	var bestDir *anchoredDir
	var bestManifest RunManifest
	haveBest := false
	closeBest := func() {
		if bestDir != nil {
			_ = bestDir.close()
			bestDir = nil
		}
	}
	for _, entry := range entries {
		if !entry.IsDir() || !isSafeRunID(entry.Name()) {
			continue
		}
		if strings.TrimSpace(input.RunID) != "" && entry.Name() != strings.TrimSpace(input.RunID) {
			continue
		}
		runDirHandle, err := runsHandle.openSubdir(entry.Name())
		if err != nil {
			if isFDExhaustion(err) {
				closeBest()
				return nil, nil, fmt.Errorf("open run directory: %w", err)
			}
			continue
		}
		manifestFile, err := runDirHandle.openRead("manifest.json")
		if err != nil {
			_ = runDirHandle.close()
			if isFDExhaustion(err) {
				closeBest()
				return nil, nil, fmt.Errorf("open run manifest: %w", err)
			}
			continue
		}
		data, readErr := io.ReadAll(manifestFile)
		fileCloseErr := manifestFile.Close()
		runDirInfo, identityErr := runDirHandle.identityInfo()
		if readErr != nil || fileCloseErr != nil || identityErr != nil {
			_ = runDirHandle.close()
			if isFDExhaustion(readErr) || isFDExhaustion(fileCloseErr) || isFDExhaustion(identityErr) {
				closeBest()
				return nil, nil, fmt.Errorf("read run manifest: %w", errors.Join(readErr, fileCloseErr, identityErr))
			}
			continue
		}
		var manifest RunManifest
		if err := json.Unmarshal(data, &manifest); err != nil {
			_ = runDirHandle.close()
			continue
		}
		if manifest.RunID != entry.Name() {
			_ = runDirHandle.close()
			continue
		}
		if strings.TrimSpace(input.RunID) != "" && manifest.RunID != strings.TrimSpace(input.RunID) {
			_ = runDirHandle.close()
			continue
		}
		if input.Ticket > 0 && manifest.Ticket != input.Ticket {
			_ = runDirHandle.close()
			continue
		}
		if repoRefIsSet(input.Repo) && !strings.EqualFold(manifest.Repo, input.Repo.FullName()) {
			_ = runDirHandle.close()
			continue
		}
		runDirPath := filepath.Join(physicalRunsRoot, entry.Name())
		manifest.ManifestPath = filepath.Join(runDirPath, "manifest.json")
		manifest.ResultPath = filepath.Join(runDirPath, "result.md")
		manifest.runDirInfo = runDirInfo
		manifests = append(manifests, manifest)
		if !haveBest || runManifestNewer(manifest, bestManifest) {
			closeBest()
			bestManifest = manifest
			bestDir = runDirHandle
			haveBest = true
		} else {
			_ = runDirHandle.close()
		}
	}
	sortRunManifests(manifests)
	if len(manifests) == 0 {
		closeBest()
		return nil, nil, nil
	}
	selectedIndex := 0
	if strings.TrimSpace(input.RunID) == "" && !input.Latest && !(input.Ticket > 0) && !repoRefIsSet(input.Repo) {
		closeBest()
		return nil, manifests, fmt.Errorf("select a run with --latest, --id, or --ticket")
	}
	if bestDir == nil || manifests[selectedIndex].RunID != bestManifest.RunID {
		closeBest()
		return nil, nil, fmt.Errorf("selected run directory changed during selection")
	}
	manifests[selectedIndex].runDir = bestDir
	selected := manifests[selectedIndex]
	return &selected, manifests, nil
}

// CloseSelectedRun releases the verified directory handle retained by a
// selected manifest. It is safe to call more than once.
func (m *RunManifest) CloseSelectedRun() error {
	if m == nil || m.runDir == nil {
		return nil
	}
	err := m.runDir.close()
	m.runDir = nil
	return err
}

func expandRunStateRootPath(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return home + string(os.PathSeparator) + strings.TrimPrefix(path, "~/")
		}
	}
	return path
}

func runStateRootExpression(override string) (string, error) {
	if override != "" {
		return expandRunStateRootPath(override), nil
	}
	configRoot, err := DefaultGlobalConfigRoot()
	if err != nil {
		return "", err
	}
	configRoot, err = globalConfigRoot(configRoot)
	if err != nil {
		return "", err
	}
	cfg, err := LoadGlobalConfig(configRoot)
	if err == nil && strings.TrimSpace(cfg.Paths.StateRoot) != "" {
		return expandRunStateRootPath(cfg.Paths.StateRoot), nil
	}
	return filepath.Join(configRoot, "state"), nil
}

func runStateRoot(override string) (string, error) {
	// Resolve the storage path physically before any lexical cleaning, so a
	// symlink followed by ".." follows the physical target and a missing
	// component before ".." fails closed. Preview and apply must bind the same
	// physical state root and runs directory. Tilde expansion is byte-spliced
	// without filepath.Join cleaning so "~/link/.." keeps its physical meaning.
	expr, err := runStateRootExpression(override)
	if err != nil {
		return "", err
	}
	return runbinding.ResolveTargetPath(expr)
}

func generateRunID(now time.Time, repo RepoRef, ticket int) string {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		copy(suffix, []byte{0, 0, 0})
	}
	return fmt.Sprintf("%s-%s-%d-%s", now.UTC().Format("20060102-150405"), runIDSlug(repo.Owner+"-"+repo.Name), ticket, hex.EncodeToString(suffix))
}

func runIDSlug(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "run"
	}
	return slug
}

func isSafeRunID(value string) bool {
	if strings.TrimSpace(value) == "" || value == "." || value == ".." {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func fileHasContent(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir() && info.Size() > 0
}

func runManifestNewer(left, right RunManifest) bool {
	leftTime, leftOK := parseRunTimestamp(left.StartedAt)
	rightTime, rightOK := parseRunTimestamp(right.StartedAt)
	if leftOK && rightOK && !leftTime.Equal(rightTime) {
		return leftTime.After(rightTime)
	}
	if leftOK != rightOK {
		return leftOK
	}
	if left.StartedAt != right.StartedAt {
		return left.StartedAt > right.StartedAt
	}
	return left.RunID > right.RunID
}

func sortRunManifests(matches []RunManifest) {
	sort.Slice(matches, func(i, j int) bool {
		return runManifestNewer(matches[i], matches[j])
	})
}

func parseRunTimestamp(value string) (time.Time, bool) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, false
	}
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return time.Time{}, false
	}
	return parsed, true
}

func shellQuote(args []string) string {
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "" {
			quoted = append(quoted, "''")
			continue
		}
		if strings.ContainsAny(arg, " \t\n'\"\\$`") {
			quoted = append(quoted, "'"+strings.ReplaceAll(arg, "'", "'\\''")+"'")
			continue
		}
		quoted = append(quoted, arg)
	}
	return strings.Join(quoted, " ")
}

// ParseRunStartPreview decodes the JSON document emitted by
// `gira run start ... --dry-run --json` so a later --apply can pin the run to
// the binding that was actually previewed.
func ParseRunStartPreview(data []byte) (RunStartReport, error) {
	var report RunStartReport
	if err := json.Unmarshal(data, &report); err != nil {
		return RunStartReport{}, fmt.Errorf("preview file is not valid run start JSON: %w", err)
	}
	if report.SchemaVersion != RunStartReportVersion {
		return RunStartReport{}, fmt.Errorf("preview schema_version is %q, want %q", report.SchemaVersion, RunStartReportVersion)
	}
	if !report.DryRun {
		return RunStartReport{}, fmt.Errorf("preview file is not a run start --dry-run report")
	}
	manifest := report.Manifest
	if manifest.SchemaVersion != RunManifestSchemaVersion {
		return RunStartReport{}, fmt.Errorf("preview manifest schema_version is %q, want %q", manifest.SchemaVersion, RunManifestSchemaVersion)
	}
	if strings.TrimSpace(manifest.Status) != "dry-run" {
		return RunStartReport{}, fmt.Errorf("preview manifest status is %q, want %q", manifest.Status, "dry-run")
	}
	if strings.TrimSpace(manifest.RunID) == "" || strings.TrimSpace(manifest.Repo) == "" ||
		manifest.Ticket <= 0 || strings.TrimSpace(manifest.Role) == "" || manifest.WorkDir == "" {
		return RunStartReport{}, fmt.Errorf("preview file is missing required binding fields (run_id, repo, ticket, role, work_dir)")
	}
	if report.LocalBinding != nil {
		if err := runbinding.Validate(*report.LocalBinding); err != nil {
			return RunStartReport{}, fmt.Errorf("preview local_binding is invalid: %w", err)
		}
		if report.LocalBinding.WorkDir != manifest.WorkDir {
			return RunStartReport{}, fmt.Errorf("preview local_binding work_dir %q does not match manifest work_dir %q", report.LocalBinding.WorkDir, manifest.WorkDir)
		}
	}
	return report, nil
}

// ResolveRunWorkDir returns the absolute physical directory for a run working
// directory. It fails when the path cannot be resolved or is not a directory.
func ResolveRunWorkDir(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("workdir is empty")
	}
	// Resolve components in order without a lexical Clean first, so a symlinked
	// component followed by ".." follows the physical target instead of the
	// spelling, and a missing component before ".." fails.
	candidate := path
	if !filepath.IsAbs(candidate) {
		wd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("resolve workdir %q: %w", path, err)
		}
		physicalWD, err := filepath.EvalSymlinks(wd)
		if err != nil {
			return "", fmt.Errorf("resolve workdir %q: %w", path, err)
		}
		candidate = physicalWD + string(os.PathSeparator) + candidate
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve workdir %q: %w", path, err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("resolve workdir %q: %w", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("resolve workdir %q: not a directory", path)
	}
	return filepath.Clean(resolved), nil
}

// RevalidateRunLocalBinding recaptures a bound run's local state using the
// original state-root/workdir expressions and prompt. It is used after waiting
// for the launch transition lock and before execution so local changes made
// after record creation cannot be executed.
func RevalidateRunLocalBinding(binding runbinding.Binding, stateRoot, workDir string, prompt []byte) error {
	if err := runbinding.Validate(binding); err != nil {
		return fmt.Errorf("invalid run local_binding: %w", err)
	}
	stateRootExpr, err := runStateRootExpression(stateRoot)
	if err != nil {
		return err
	}
	current, err := runbinding.Capture(runbinding.Options{
		WorkDir:   workDir,
		StateRoot: stateRootExpr,
		Prompt:    prompt,
	})
	if err != nil {
		return fmt.Errorf("verify local binding before execution: %v; execution refused", err)
	}
	if mismatches := runbinding.Compare(binding, current, runbinding.CompareOptions{}); len(mismatches) > 0 {
		return fmt.Errorf("run start local binding mismatch: %s; execution refused, re-run the preview for the current local state", strings.Join(mismatches, "; "))
	}
	return nil
}

// ValidateRunStartPreview compares the live run start input against a parsed
// preview document. It fails closed when any pinned field differs and returns
// the input with the preview run id pinned for apply.
func ValidateRunStartPreview(input RunStartInput, preview RunStartReport) (RunStartInput, error) {
	pinned := preview.Manifest
	mismatches := make([]string, 0)
	addString := func(field string, previewValue string, currentValue string) {
		previewValue = strings.TrimSpace(previewValue)
		currentValue = strings.TrimSpace(currentValue)
		if previewValue != currentValue {
			mismatches = append(mismatches, fmt.Sprintf("%s preview=%q current=%q", field, previewValue, currentValue))
		}
	}
	addString("repo", pinned.Repo, input.Repo.FullName())
	if pinned.Ticket != input.Ticket {
		mismatches = append(mismatches, fmt.Sprintf("ticket preview=%d current=%d", pinned.Ticket, input.Ticket))
	}
	addString("role", pinned.Role, input.Role)
	if strings.TrimSpace(input.RunID) != "" && strings.TrimSpace(input.RunID) != strings.TrimSpace(pinned.RunID) {
		mismatches = append(mismatches, fmt.Sprintf("run_id preview=%q current=%q", strings.TrimSpace(pinned.RunID), strings.TrimSpace(input.RunID)))
	}
	if pinned.PullRequest != input.PullRequest {
		mismatches = append(mismatches, fmt.Sprintf("pull_request preview=%d current=%d", pinned.PullRequest, input.PullRequest))
	}
	addString("head_sha", pinned.HeadSHA, input.HeadSHA)
	addString("base_ref", pinned.BaseRef, input.BaseRef)
	addString("base_sha", pinned.BaseSHA, input.BaseSHA)
	if !filepath.IsAbs(pinned.WorkDir) {
		return input, fmt.Errorf("invalid preview: work_dir %q is not an absolute physical path", pinned.WorkDir)
	}
	resolvedPreviewWorkDir, err := ResolveRunWorkDir(pinned.WorkDir)
	if err != nil {
		return input, fmt.Errorf("invalid preview: work_dir %q: %w", pinned.WorkDir, err)
	}
	if resolvedPreviewWorkDir != pinned.WorkDir {
		return input, fmt.Errorf("invalid preview: work_dir %q is not a resolved physical path (resolves to %q)", pinned.WorkDir, resolvedPreviewWorkDir)
	}
	currentWorkDir, err := ResolveRunWorkDir(input.WorkDir)
	if err != nil {
		return input, fmt.Errorf("run start preview mismatch: work_dir %q cannot be resolved: %v; nothing was written or executed", input.WorkDir, err)
	}
	if pinned.WorkDir != currentWorkDir {
		mismatches = append(mismatches, fmt.Sprintf("work_dir preview=%q current=%q", pinned.WorkDir, currentWorkDir))
	}
	if len(mismatches) > 0 {
		return input, fmt.Errorf("run start preview mismatch: %s; nothing was written or executed, re-run the preview for the current state", strings.Join(mismatches, "; "))
	}
	if strings.TrimSpace(input.RunID) == "" {
		input.RunID = strings.TrimSpace(pinned.RunID)
	}
	input.WorkDir = currentWorkDir
	return input, nil
}
