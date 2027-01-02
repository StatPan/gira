package gira

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/StatPan/gira/pkg/runbinding"
)

const RunCompleteReportSchemaVersion = "gira-run-complete-report/v1"

const maxRunResultBytes = 1 << 20

// afterRunCompleteGuardCheck and afterRunCompleteResultSync are no-op
// production hooks used by tests to mutate the result at publication points.
var (
	afterRunCompleteGuardCheck = func() {}
	afterRunCompleteResultSync = func() {}
	afterRunCompleteOpenRunDir = func() {}
)

type RunCompleteInput struct {
	Repo      RepoRef
	Ticket    int
	RunID     string
	StateRoot string
	Result    []byte
	DryRun    bool
	Apply     bool
	Now       time.Time
}

type RunCompleteReport struct {
	SchemaVersion string      `json:"schema_version"`
	DryRun        bool        `json:"dry_run"`
	Applied       bool        `json:"applied"`
	RunID         string      `json:"run_id"`
	StatusBefore  string      `json:"status_before"`
	StatusAfter   string      `json:"status_after"`
	ResultPath    string      `json:"result_path"`
	ResultBytes   int         `json:"result_bytes"`
	ResultSHA256  string      `json:"result_sha256"`
	Manifest      RunManifest `json:"manifest"`
	NextStep      string      `json:"next_step"`
}

// BuildRunCompleteReport records the output of a run that was executed outside
// Gira's codex launcher. It stores the result file and marks the manifest
// completed, which is the state the independent-review receipt builder
// requires. It never invents a verdict; the stored result is what the reviewer
// produced.
func BuildRunCompleteReport(input RunCompleteInput) (RunCompleteReport, error) {
	if !input.DryRun && !input.Apply {
		return RunCompleteReport{}, fmt.Errorf("run complete requires --dry-run or --apply")
	}
	if input.DryRun && input.Apply {
		return RunCompleteReport{}, fmt.Errorf("use only one of --dry-run or --apply")
	}
	if !repoRefIsSet(input.Repo) {
		return RunCompleteReport{}, fmt.Errorf("repo is required")
	}
	runID := strings.TrimSpace(input.RunID)
	if runID == "" {
		return RunCompleteReport{}, fmt.Errorf("run id is required")
	}
	if !isSafeRunID(runID) {
		return RunCompleteReport{}, fmt.Errorf("run id must contain only letters, digits, dot, underscore, or dash")
	}
	root, err := runStateRoot(input.StateRoot)
	if err != nil {
		return RunCompleteReport{}, err
	}
	runsRoot, err := runbinding.ResolveTargetPath(filepath.Join(root, "runs"))
	if err != nil {
		return RunCompleteReport{}, fmt.Errorf("resolve runs root: %w", err)
	}
	runsHandle, err := openVerifiedExistingDirPath(runsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return RunCompleteReport{}, fmt.Errorf("run %q was not found", runID)
		}
		return RunCompleteReport{}, fmt.Errorf("open runs root: %w", err)
	}
	defer runsHandle.close()
	runDirHandle, err := runsHandle.openSubdir(runID)
	if err != nil {
		if os.IsNotExist(err) {
			return RunCompleteReport{}, fmt.Errorf("run %q was not found", runID)
		}
		return RunCompleteReport{}, fmt.Errorf("open run directory %q: %w", runID, err)
	}
	defer runDirHandle.close()
	afterRunCompleteOpenRunDir()
	unlockRunDir, err := runDirHandle.lock()
	if err != nil {
		return RunCompleteReport{}, fmt.Errorf("lock run directory: %w", err)
	}
	defer unlockRunDir()
	expectedRunDirPath := filepath.Join(runsRoot, runID)
	if err := verifyAnchoredDirPath(runDirHandle, expectedRunDirPath); err != nil {
		return RunCompleteReport{}, fmt.Errorf("run directory changed while waiting for completion lock: %w", err)
	}
	manifestFile, err := runDirHandle.openRead("manifest.json")
	if err != nil {
		if os.IsNotExist(err) {
			return RunCompleteReport{}, fmt.Errorf("run %q was not found", runID)
		}
		return RunCompleteReport{}, fmt.Errorf("open run manifest: %w", err)
	}
	manifestData, readErr := io.ReadAll(manifestFile)
	closeErr := manifestFile.Close()
	if readErr != nil {
		return RunCompleteReport{}, fmt.Errorf("read run manifest: %w", readErr)
	}
	if closeErr != nil {
		return RunCompleteReport{}, fmt.Errorf("close run manifest: %w", closeErr)
	}
	var manifest RunManifest
	if decodeErr := json.Unmarshal(manifestData, &manifest); decodeErr != nil {
		return RunCompleteReport{}, fmt.Errorf("read run manifest: %w", decodeErr)
	}
	if manifest.RunID != runID {
		return RunCompleteReport{}, fmt.Errorf("run %q manifest run_id %q does not match its directory", runID, manifest.RunID)
	}
	if !strings.EqualFold(strings.TrimSpace(manifest.Repo), input.Repo.FullName()) {
		return RunCompleteReport{}, fmt.Errorf("run %q was not found", runID)
	}
	if input.Ticket > 0 && manifest.Ticket != input.Ticket {
		return RunCompleteReport{}, fmt.Errorf("run %q belongs to ticket #%d, not #%d", runID, manifest.Ticket, input.Ticket)
	}
	type runPaths struct {
		manifestPath string
		resultPath   string
	}
	candidateRunsRoots := []string{filepath.Join(root, "runs"), runsRoot}
	if legacyRoot, legacyErr := legacyRunStateRoot(input.StateRoot); legacyErr == nil {
		if resolvedLegacyRoot, resolveErr := runbinding.ResolveTargetPath(legacyRoot); resolveErr == nil && resolvedLegacyRoot == root {
			legacyRunsRoot := filepath.Join(legacyRoot, "runs")
			if resolvedLegacyRuns, resolveErr := runbinding.ResolveTargetPath(legacyRunsRoot); resolveErr == nil && resolvedLegacyRuns == runsRoot {
				candidateRunsRoots = append(candidateRunsRoots, legacyRunsRoot)
			}
		}
	}
	candidates := make([]runPaths, 0, len(candidateRunsRoots))
	for _, candidateRunsRoot := range candidateRunsRoots {
		candidateRunDir := filepath.Join(candidateRunsRoot, runID)
		candidate := runPaths{
			manifestPath: filepath.Join(candidateRunDir, "manifest.json"),
			resultPath:   filepath.Join(candidateRunDir, "result.md"),
		}
		seen := false
		for _, existing := range candidates {
			if existing == candidate {
				seen = true
				break
			}
		}
		if !seen {
			candidates = append(candidates, candidate)
		}
	}
	// Manifests can be copied between state roots and carry absolute paths.
	// Only write inside the run directory selected from this state root, and
	// require the recorded paths to be exactly one of the independently
	// constructed physical, current lexical, or verified legacy lexical paths.
	// Exact matching rejects symlink-plus-".." spellings whose cleaned form
	// looks canonical while the filesystem resolves them elsewhere.
	var selectedPaths runPaths
	matched := false
	for _, candidate := range candidates {
		if manifest.ManifestPath == candidate.manifestPath && manifest.ResultPath == candidate.resultPath {
			selectedPaths = candidate
			matched = true
			break
		}
	}
	if !matched {
		return RunCompleteReport{}, fmt.Errorf("run %q paths do not belong to the selected state root; start the run in this state root", runID)
	}
	resolvedManifestDir, err := runbinding.ResolveTargetPath(filepath.Dir(selectedPaths.manifestPath))
	if err != nil {
		return RunCompleteReport{}, fmt.Errorf("resolve manifest run directory: %w", err)
	}
	if resolvedManifestDir != expectedRunDirPath {
		return RunCompleteReport{}, fmt.Errorf("run directory path changed while waiting for completion lock")
	}
	manifestPath := selectedPaths.manifestPath
	resultPath := selectedPaths.resultPath
	manifest.ManifestPath = manifestPath
	manifest.ResultPath = resultPath
	if len(input.Result) == 0 || strings.TrimSpace(string(input.Result)) == "" {
		return RunCompleteReport{}, fmt.Errorf("run result is empty; record the reviewer output before completing the run")
	}
	if len(input.Result) > maxRunResultBytes {
		return RunCompleteReport{}, fmt.Errorf("run result is larger than %d bytes", maxRunResultBytes)
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	// Reconcile launcher state before accepting a new result. A run whose
	// launcher already wrote result.md is complete even if its manifest still
	// says running; run status uses the same rule.
	inspect := func(m RunManifest, requireSeal, finalized bool) (bool, bool, string, string, int, error) {
		return inspectRunResultInDir(m, runDirHandle, requireSeal, finalized)
	}
	refreshed, _, err := refreshRunManifest(manifest, now, inspect)
	if err != nil {
		return RunCompleteReport{}, err
	}
	manifest = refreshed
	var statusBefore string
completionState:
	for attempt := 0; ; attempt++ {
		statusBefore = strings.ToLower(strings.TrimSpace(manifest.Status))
		switch statusBefore {
		case "completed":
			return RunCompleteReport{}, fmt.Errorf("run %q is already completed; start a new run instead of overwriting its result", runID)
		case RunStatusNotReviewed:
			return RunCompleteReport{}, fmt.Errorf("run %q is not reviewed because no tool execution was recorded; start a new run instead of overwriting its result", runID)
		case "running":
			if runManifestProcessAlive(manifest) {
				return RunCompleteReport{}, fmt.Errorf("run %q is still running (pid %d); wait for it to exit before completing it", runID, manifest.PID)
			}
			if manifest.PID <= 0 && manifest.SupervisorPID <= 0 {
				// An ordinary manifest without a recorded process binding has no
				// executor to wait for; both process bindings were checked above.
				break completionState
			}
			if attempt > 0 {
				return RunCompleteReport{}, fmt.Errorf("run %q is still running (pid %d); wait for it to exit before completing it", runID, manifest.PID)
			}
			// The process exited between the initial refresh and this check.
			// Refresh again under the lock so terminal transfer reconciliation
			// sees an exited manifest instead of the stale running observation.
			refreshed, _, err = refreshRunManifest(manifest, now, inspect)
			if err != nil {
				return RunCompleteReport{}, err
			}
			manifest = refreshed
			continue
		case "dry-run":
			return RunCompleteReport{}, fmt.Errorf("run %q was never applied; start it with --apply", runID)
		}
		break
	}
	if manifest.ResultSealRequired {
		return RunCompleteReport{}, fmt.Errorf("run %q was launched with verified result storage; run complete cannot record an external result for it", runID)
	}
	verifyNoSupervisorSeal := func() error {
		seal, err := readRunResultSeal(runDirHandle)
		if err != nil {
			return fmt.Errorf("verify run result seal before completion: %w", err)
		}
		if seal != nil {
			return fmt.Errorf("run %q has an existing supervisor result seal; start a new run instead of completing over it", runID)
		}
		return nil
	}
	if err := verifyNoSupervisorSeal(); err != nil {
		return RunCompleteReport{}, err
	}
	verifyManifestBeforeWrite := func() error {
		if err := verifyAnchoredDirPath(runDirHandle, expectedRunDirPath); err != nil {
			return fmt.Errorf("verify run directory before completion cleanup: %w", err)
		}
		latest, _, err := readManifestDataFromAnchoredDir(runDirHandle)
		if err != nil {
			return fmt.Errorf("reread run manifest before completion cleanup: %w", err)
		}
		if !bytes.Equal(latest, manifestData) {
			return fmt.Errorf("run manifest changed during completion cleanup")
		}
		return nil
	}
	interruptedTransfer := false
	if statusBefore == "exited" {
		pending, inspectErr := inspectIncompleteResultTransferLocked(runDirHandle, manifest)
		if inspectErr != nil {
			return RunCompleteReport{}, fmt.Errorf("inspect interrupted result transfer: %w", inspectErr)
		}
		if pending {
			if input.DryRun {
				// A dry run previews the eligible cleanup without removing the
				// identity-matching partial result, seal, or transfer markers.
				interruptedTransfer = true
			} else if err := reconcileIncompleteResultTransferLockedChecked(runDirHandle, manifest, verifyManifestBeforeWrite); err != nil {
				return RunCompleteReport{}, fmt.Errorf("reconcile interrupted result transfer: %w", err)
			}
		}
	}
	resultExists, _, err := runDirHandle.resultEntryState("result.md")
	if err != nil {
		return RunCompleteReport{}, fmt.Errorf("inspect run result: %w", err)
	}
	if interruptedTransfer {
		// The pending marker identifies a partial or uncommitted transfer that
		// apply would remove before recording an external result.
		resultExists = false
	}
	emptyOrdinaryReservation := false
	if resultExists {
		eligible, eligErr := ordinaryEmptyReservationEligible(runDirHandle, manifest)
		if eligErr != nil {
			return RunCompleteReport{}, fmt.Errorf("reconcile empty run result reservation: %w", eligErr)
		}
		if !eligible {
			return RunCompleteReport{}, fmt.Errorf("run %q already has a recorded result at %s; start a new run instead of overwriting it", runID, resultPath)
		}
		emptyOrdinaryReservation = true
	}
	reconcileEmpty := resultExists || strings.EqualFold(statusBefore, "exited")
	if !input.DryRun && reconcileEmpty {
		if err := reconcileEmptyOrdinaryReservationChecked(runDirHandle, manifest, verifyManifestBeforeWrite); err != nil {
			return RunCompleteReport{}, fmt.Errorf("reconcile empty run result reservation: %w", err)
		}
		resultExists, _, err = runDirHandle.resultEntryState("result.md")
		if err != nil {
			return RunCompleteReport{}, fmt.Errorf("inspect run result after reservation cleanup: %w", err)
		}
		if resultExists {
			return RunCompleteReport{}, fmt.Errorf("run %q result reservation changed during cleanup; start a new run instead of overwriting it", runID)
		}
	}
	if input.DryRun {
		if err := verifyDryRunTransferMarkerProjection(runDirHandle, manifest, interruptedTransfer, reconcileEmpty); err != nil {
			return RunCompleteReport{}, fmt.Errorf("reconcile result transfer markers: %w", err)
		}
	} else if err := verifyNoResultTransferMarkers(runDirHandle); err != nil {
		return RunCompleteReport{}, fmt.Errorf("reconcile result transfer markers: %w", err)
	}
	digest := sha256.Sum256(input.Result)
	resultDigest := hex.EncodeToString(digest[:])
	if input.DryRun || interruptedTransfer || emptyOrdinaryReservation {
		// Do not project the identity of a reservation that apply removes or
		// replaces; report the digest proposed for the replacement result.
		manifest.ResultIdentity = ""
		manifest.ResultSHA256 = resultDigest
	}
	manifest.ResultPath = resultPath
	notReviewed, err := reviewerRunRecordedWithoutToolsInDir(manifest, runDirHandle)
	if err != nil {
		return RunCompleteReport{}, err
	}
	if notReviewed {
		manifest.Status = RunStatusNotReviewed
	} else {
		manifest.Status = "completed"
	}
	manifest.LastObservedAt = now.Format(time.RFC3339)
	manifest.FinishedAt = manifest.LastObservedAt
	report := RunCompleteReport{
		SchemaVersion: RunCompleteReportSchemaVersion,
		DryRun:        input.DryRun,
		RunID:         runID,
		StatusBefore:  statusBefore,
		StatusAfter:   manifest.Status,
		ResultPath:    resultPath,
		ResultBytes:   len(input.Result),
		ResultSHA256:  resultDigest,
		Manifest:      manifest,
		NextStep:      fmt.Sprintf("gira run status --id %s", runID),
	}
	if notReviewed {
		report.NextStep = fmt.Sprintf("run %s is not reviewed because no tool execution was recorded; start a new reviewer run and do not create a receipt", runID)
	} else if strings.EqualFold(strings.TrimSpace(manifest.Role), "reviewer") && manifest.Ticket > 0 {
		report.NextStep = fmt.Sprintf("gira run receipt --id %s --ticket %d --implementer-id IMPLEMENTER --implementer-run-ref gira-run:IMPLEMENTER_RUN --dry-run", runID, manifest.Ticket)
	}
	if input.DryRun {
		return report, nil
	}
	file, err := runDirHandle.createExclusive("result.md")
	if err != nil {
		if os.IsExist(err) {
			return RunCompleteReport{}, fmt.Errorf("run %q already has a recorded result at %s; start a new run instead of overwriting it", runID, resultPath)
		}
		return RunCompleteReport{}, fmt.Errorf("create run result: %w", err)
	}
	resultInfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return RunCompleteReport{}, fmt.Errorf("inspect run result: %w", err)
	}
	cleanupDigest := digest
	cleanupSize := len(input.Result)
	manifest.ResultIdentity = fileSystemIdentity(file, resultInfo)
	manifest.ResultSHA256 = report.ResultSHA256
	report.Manifest = manifest
	updatedManifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		_ = file.Close()
		_ = runDirHandle.removeIfOwnedDigest("result.md", resultInfo, sha256.Sum256(nil), 0)
		return RunCompleteReport{}, fmt.Errorf("encode run manifest: %w", err)
	}
	updatedManifestData = append(updatedManifestData, '\n')
	fileClosed := false
	rollback := func(cause error, guard *os.File) error {
		removeErr := runDirHandle.removeIfOwnedDigest("result.md", resultInfo, cleanupDigest, cleanupSize)
		var extra []error
		if !fileClosed {
			fileClosed = true
			if closeErr := file.Close(); closeErr != nil {
				extra = append(extra, fmt.Errorf("close rolled back result: %w", closeErr))
			}
		}
		if guard != nil {
			if closeErr := guard.Close(); closeErr != nil {
				extra = append(extra, fmt.Errorf("close result guard: %w", closeErr))
			}
		}
		if removeErr != nil {
			extra = append(extra, fmt.Errorf("rollback result: %w", removeErr))
		}
		return errors.Join(append([]error{cause}, extra...)...)
	}
	verifyGuardDigest := func(guard *os.File) error {
		if guard == nil {
			return nil
		}
		if _, err := guard.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("rewind run result guard: %w", err)
		}
		guarded, readErr := io.ReadAll(guard)
		if readErr != nil {
			return fmt.Errorf("read run result guard: %w", readErr)
		}
		if len(guarded) != len(input.Result) || sha256.Sum256(guarded) != digest {
			return fmt.Errorf("run result contents changed before completion was published")
		}
		if _, err := guard.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("rewind run result guard: %w", err)
		}
		return nil
	}
	verifyResultEntry := func(guard *os.File) error {
		if err := verifyGuardDigest(guard); err != nil {
			return err
		}
		if guard != nil {
			afterRunCompleteGuardCheck()
		}
		current, err := runDirHandle.openRead("result.md")
		if err != nil {
			return fmt.Errorf("verify run result path: %w", err)
		}
		info, statErr := current.Stat()
		closeErr := current.Close()
		if statErr != nil {
			return fmt.Errorf("inspect run result path: %w", statErr)
		}
		if closeErr != nil {
			return fmt.Errorf("close run result verification: %w", closeErr)
		}
		if !os.SameFile(resultInfo, info) || info.Size() != int64(len(input.Result)) {
			return fmt.Errorf("run result was replaced before completion was published")
		}
		return verifyGuardDigest(guard)
	}
	written, writeErr := file.Write(input.Result)
	if writeErr != nil {
		if written < 0 {
			written = 0
		}
		if written > len(input.Result) {
			written = len(input.Result)
		}
		cleanupSize = written
		cleanupDigest = sha256.Sum256(input.Result[:written])
		return RunCompleteReport{}, rollback(fmt.Errorf("write run result: %w", writeErr), nil)
	}
	if err := file.Sync(); err != nil {
		return RunCompleteReport{}, rollback(fmt.Errorf("sync run result: %w", err), nil)
	}
	afterRunCompleteResultSync()
	guard, err := runDirHandle.openRead("result.md")
	if err != nil {
		return RunCompleteReport{}, rollback(fmt.Errorf("verify run result path: %w", err), nil)
	}
	guardInfo, guardErr := guard.Stat()
	if guardErr != nil || !os.SameFile(resultInfo, guardInfo) || guardInfo.Size() != int64(len(input.Result)) {
		_ = guard.Close()
		if guardErr != nil {
			return RunCompleteReport{}, rollback(fmt.Errorf("inspect run result guard: %w", guardErr), nil)
		}
		return RunCompleteReport{}, rollback(fmt.Errorf("run result path changed before completion"), nil)
	}
	fileClosed = true
	if err := file.Close(); err != nil {
		return RunCompleteReport{}, rollback(fmt.Errorf("close run result: %w", err), guard)
	}
	if err := verifyResultEntry(guard); err != nil {
		return RunCompleteReport{}, rollback(err, guard)
	}
	if err := runDirHandle.writeFileAtomicChecked("manifest.json", updatedManifestData, func() error {
		if err := verifyManifestBeforeWrite(); err != nil {
			return err
		}
		if err := verifyNoResultTransferMarkers(runDirHandle); err != nil {
			return fmt.Errorf("reconcile result transfer markers: %w", err)
		}
		if err := verifyResultEntry(guard); err != nil {
			return err
		}
		if err := verifyNoSupervisorSeal(); err != nil {
			return err
		}
		if err := verifyNoResultTransferMarkers(runDirHandle); err != nil {
			return fmt.Errorf("reconcile result transfer markers: %w", err)
		}
		return verifyManifestBeforeWrite()
	}); err != nil {
		return RunCompleteReport{}, rollback(fmt.Errorf("write run manifest: %w", err), guard)
	}
	_ = guard.Close()
	report.Applied = true
	return report, nil
}

// legacyRunStateRoot returns the lexical state-root spelling used by earlier
// releases (filepath.Abs of the expanded override or the configured default)
// so prepared manifests written through an unchanged state-root symlink remain
// completable. Callers must verify that it resolves to the selected physical
// state root before accepting paths under it.
func legacyRunStateRoot(override string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return filepath.Abs(expandUserPath(override))
	}
	configRoot, err := DefaultGlobalConfigRoot()
	if err != nil {
		return "", err
	}
	stateRoot, _, err := DefaultGiraStateRoot(configRoot)
	return stateRoot, err
}

func FormatRunCompleteReport(report RunCompleteReport) string {
	mode := "dry-run"
	if report.Applied {
		mode = "applied"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "run complete: %s mode=%s status=%s->%s\n", report.RunID, mode, valueOrUnknown(report.StatusBefore), valueOrUnknown(report.StatusAfter))
	fmt.Fprintf(&b, "result: %s (%d bytes, sha256=%s)\n", report.ResultPath, report.ResultBytes, report.ResultSHA256)
	fmt.Fprintf(&b, "next step: %s\n", report.NextStep)
	return b.String()
}
