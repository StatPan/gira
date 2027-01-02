//go:build unix

package gira

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func physicalTempDir(t *testing.T) string {
	t.Helper()
	raw := t.TempDir()
	resolved, err := filepath.EvalSymlinks(raw)
	if err != nil {
		t.Fatalf("resolve temporary directory: %v", err)
	}
	return resolved
}

func newAnchoredTestRun(t *testing.T) (base, stateRoot, runsDir, runsRoot, movedRuns, runID, anchorPath string, runDir *anchoredDir) {
	t.Helper()
	base = physicalTempDir(t)
	stateRoot = filepath.Join(base, "state")
	runsDir = filepath.Join(stateRoot, "runs")
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	handle, err := openVerifiedStorageDirs(stateRoot, runsDir)
	if err != nil {
		t.Fatalf("openVerifiedStorageDirs: %v", err)
	}
	now := time.Date(2026, 12, 25, 2, 3, 4, 0, time.UTC)
	runID, runDir, err = allocateRunIDAnchored(handle, "exec-anchor-run", RepoRef{Owner: "StatPan", Name: "gira"}, 46, now, true)
	_ = handle.close()
	if err != nil {
		t.Fatalf("allocateRunIDAnchored: %v", err)
	}
	anchorPath = filepath.Join(runsDir, runID)
	movedRuns = filepath.Join(base, "moved-runs")
	if err := os.Rename(runsDir, movedRuns); err != nil {
		t.Fatal(err)
	}
	foreignDir := physicalTempDir(t)
	if err := os.Symlink(foreignDir, runsDir); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	runsRoot = movedRuns
	return base, stateRoot, runsDir, runsRoot, movedRuns, runID, anchorPath, runDir
}

func startPrepared(t *testing.T, manifest RunManifest, command []string) (*exec.Cmd, *PreparedExecutor) {
	t.Helper()
	prepared, err := PrepareRunExecutor(manifest, command)
	if err != nil {
		t.Fatalf("PrepareRunExecutor: %v", err)
	}
	cmd := exec.Command(prepared.Executable, prepared.Args...)
	cmd.ExtraFiles = prepared.ExtraFiles
	if err := cmd.Start(); err != nil {
		prepared.Abort()
		t.Fatalf("start supervisor: %v", err)
	}
	prepared.CloseParent()
	if err := prepared.WaitStarted(); err != nil {
		prepared.Abort()
		_ = cmd.Wait()
		t.Fatalf("supervisor launch acknowledgement: %v", err)
	}
	return cmd, prepared
}

func TestPrepareRunExecutorSurvivesLauncherAndSymlinkSwap(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	// The inner shell closes fd 3 (simulating a launcher that does not forward
	// extra descriptors) before writing through the supervisor's fd path.
	command := []string{"sh", "-c", `exec 3>&-; printf 'result-data\n' > "$1"`, "sh", resultPath}
	cmd, _ := startPrepared(t, manifest, command)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("supervisor command failed: %v", err)
	}
	written, err := os.ReadFile(filepath.Join(movedRuns, runID, "result.md"))
	if err != nil {
		t.Fatalf("executor result not written through verified inode: %v", err)
	}
	if string(written) != "result-data\n" {
		t.Fatalf("executor result = %q", written)
	}
}

func TestPrepareRunExecutorPassesRegularResultAlias(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	// Executors such as codex open the output path with O_NOFOLLOW, so the
	// supervisor must pass a regular sibling path rather than a /proc fd link.
	command := []string{"sh", "-c", `if [ -L "$1" ]; then printf "symlink output path\n" >&2; exit 41; fi; printf 'regular-result\n' > "$1"`, "sh", resultPath}
	cmd, _ := startPrepared(t, manifest, command)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("supervisor command failed: %v", err)
	}
	written, err := os.ReadFile(filepath.Join(movedRuns, runID, "result.md"))
	if err != nil {
		t.Fatalf("executor result not written through regular alias: %v", err)
	}
	if string(written) != "regular-result\n" {
		t.Fatalf("executor result = %q", written)
	}
	entries, err := os.ReadDir(movedRuns)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".gira-executor-") {
			t.Fatalf("executor output directory was not removed after execution: %s", entry.Name())
		}
	}
}

func TestPrepareRunExecutorWorksWithSearchOnlyRunsDirectory(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("search-only directory handles require Linux O_PATH")
	}
	if os.Geteuid() == 0 {
		t.Skip("root can read a search-only directory")
	}
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	if err := os.Chmod(movedRuns, 0o300); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(movedRuns, 0o700) }()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	command := []string{"sh", "-c", `printf 'search-only\n' > "$1"`, "sh", resultPath}
	cmd, _ := startPrepared(t, manifest, command)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("supervisor command failed with search-only runs directory: %v", err)
	}
	written, err := os.ReadFile(filepath.Join(movedRuns, runID, "result.md"))
	if err != nil {
		t.Fatalf("executor result not written with search-only runs directory: %v", err)
	}
	if string(written) != "search-only\n" {
		t.Fatalf("executor result = %q", written)
	}
}

func TestPrepareRunExecutorAbortRemovesPrivateOutputDirectory(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	manifest := RunManifest{ResultPath: filepath.Join(anchorPath, "result.md"), storage: anchor}
	prepared, err := PrepareRunExecutor(manifest, []string{"sh", "-c", "exit 0", "sh", manifest.ResultPath})
	if err != nil {
		t.Fatalf("PrepareRunExecutor: %v", err)
	}
	if err := prepared.Abort(); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	entries, err := os.ReadDir(movedRuns)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".gira-executor-") {
			t.Fatalf("abort left private executor output directory: %s", entry.Name())
		}
	}
	if _, err := os.Stat(filepath.Join(movedRuns, runID, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("abort left result reservation: %v", err)
	}
}

func TestAbandonSupervisorResultKeepsPendingMarkerWhenCompletionMarkerCleanupFails(t *testing.T) {
	runPath := physicalTempDir(t)
	runDir, err := openVerifiedExistingDirPath(runPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	resultFile, err := runDir.createExclusive("result.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resultFile.WriteString("partial verdict"); err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	pendingPath := filepath.Join(runPath, runResultTransferMarkerName)
	if err := os.WriteFile(pendingPath, nil, 0o600); err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	completePath := filepath.Join(runPath, runResultTransferredMarkerName)
	if err := os.Mkdir(completePath, 0o700); err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	dirClone, err := runDir.cloneHandle()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	err = abandonSupervisorResult(resultFile, dirClone, true)
	if err == nil || !strings.Contains(err.Error(), "result transfer completion marker") {
		t.Fatalf("abandon completion marker failure error = %v, want cleanup refusal", err)
	}
	if _, statErr := os.Stat(pendingPath); statErr != nil {
		t.Fatalf("abandon removed pending marker after completion marker cleanup failed: %v", statErr)
	}
	if info, statErr := os.Stat(completePath); statErr != nil || !info.IsDir() {
		t.Fatalf("abandon changed non-removable completion marker: info=%v err=%v", info, statErr)
	}
}

func TestClearRunResultTransferMarkersStopsBeforePendingOnCompletionFailure(t *testing.T) {
	runPath := physicalTempDir(t)
	runDir, err := openVerifiedExistingDirPath(runPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	pendingPath := filepath.Join(runPath, runResultTransferMarkerName)
	completePath := filepath.Join(runPath, runResultTransferredMarkerName)
	if err := os.WriteFile(pendingPath, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(completePath, []byte("completion-marker\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pendingInfo, err := readResultTransferPendingMarker(runDir)
	if err != nil || pendingInfo == nil {
		t.Fatalf("read pending marker: info=%v err=%v", pendingInfo, err)
	}
	otherPath := filepath.Join(physicalTempDir(t), "unrelated")
	if err := os.WriteFile(otherPath, []byte("other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	otherFile, err := os.Open(otherPath)
	if err != nil {
		t.Fatal(err)
	}
	otherInfo, err := otherFile.Stat()
	_ = otherFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]os.FileInfo{
		runResultTransferMarkerName:    pendingInfo,
		runResultTransferredMarkerName: otherInfo,
	}
	err = clearRunResultTransferMarkersChecked(runDir, expected, nil)
	if err == nil || !strings.Contains(err.Error(), "changed before cleanup") {
		t.Fatalf("marker cleanup error = %v, want completion marker identity refusal", err)
	}
	if _, statErr := os.Stat(completePath); statErr != nil {
		t.Fatalf("failed completion marker cleanup removed completion marker: %v", statErr)
	}
	if _, statErr := os.Stat(pendingPath); statErr != nil {
		t.Fatalf("failed completion marker cleanup removed pending marker: %v", statErr)
	}
}

func TestSupervisorCopyFailureWithoutPendingOwnershipPreservesExistingMarkers(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	runDirPath := filepath.Join(movedRuns, runID)
	pendingPath := filepath.Join(runDirPath, runResultTransferMarkerName)
	completePath := filepath.Join(runDirPath, runResultTransferredMarkerName)
	pendingContent := []byte("foreign-pending-marker\n")
	completeContent := []byte("foreign-identity\n" + strings.Repeat("a", 64) + "\n")
	if err := os.WriteFile(pendingPath, pendingContent, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(completePath, completeContent, 0o600); err != nil {
		t.Fatal(err)
	}
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	command := []string{"sh", "-c", `printf 'executor output\n' > "$1"`, "sh", resultPath}
	cmd, _ := startPrepared(t, manifest, command)
	if err := cmd.Wait(); err == nil {
		t.Fatal("supervisor copy succeeded without acquiring its pending marker")
	}
	currentPending, err := os.ReadFile(pendingPath)
	if err != nil {
		t.Fatalf("failed pending-marker acquisition removed existing pending marker: %v", err)
	}
	if !bytes.Equal(currentPending, pendingContent) {
		t.Fatalf("existing pending marker changed to %q", currentPending)
	}
	currentComplete, err := os.ReadFile(completePath)
	if err != nil {
		t.Fatalf("failed pending-marker acquisition removed existing completion marker: %v", err)
	}
	if !bytes.Equal(currentComplete, completeContent) {
		t.Fatalf("existing completion marker changed to %q", currentComplete)
	}
	if _, statErr := os.Stat(filepath.Join(runDirPath, "result.md")); !os.IsNotExist(statErr) {
		t.Fatalf("failed supervisor left result reservation: %v", statErr)
	}
}

func TestAbandonSupervisorResultRemovesPartialReservation(t *testing.T) {
	runPath := physicalTempDir(t)
	runDir, err := openVerifiedExistingDirPath(runPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	resultFile, err := runDir.createExclusive("result.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resultFile.WriteString("partial verdict"); err != nil {
		t.Fatal(err)
	}
	dirClone, err := runDir.cloneHandle()
	if err != nil {
		t.Fatal(err)
	}
	if err := abandonSupervisorResult(resultFile, dirClone, true); err != nil {
		t.Fatalf("abandonSupervisorResult: %v", err)
	}
	if _, err := os.Stat(filepath.Join(runPath, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("incomplete result reservation was not removed: %v", err)
	}
}

func TestOpenSupervisorResultAliasRejectsReplacedPrivateOutput(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	for _, tc := range []struct {
		name    string
		replace func(t *testing.T, aliasDirPath string)
	}{
		{
			name: "file replaced",
			replace: func(t *testing.T, aliasDirPath string) {
				if err := os.Remove(filepath.Join(aliasDirPath, "result.md")); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(aliasDirPath, "result.md"), []byte("replacement\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "directory replaced",
			replace: func(t *testing.T, aliasDirPath string) {
				if err := os.Rename(aliasDirPath, aliasDirPath+"-moved"); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(aliasDirPath, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(aliasDirPath, "result.md"), []byte("replacement\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, _, _, movedRuns, _, _, runDir := newAnchoredTestRun(t)
			defer runDir.close()
			alias, err := prepareExecutorOutputAlias(runDir)
			if err != nil {
				t.Fatalf("prepareExecutorOutputAlias: %v", err)
			}
			defer alias.closeParent()
			aliasDirPath := filepath.Join(movedRuns, alias.dirName)
			tc.replace(t, aliasDirPath)
			parentCopy, err := os.Open(movedRuns)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := openSupervisorResultAlias(parentCopy, alias.dirName, alias.dirIdentity, alias.fileIdentity); err == nil {
				t.Fatal("supervisor trusted a replaced private output path")
			}
			if cleanupErr := alias.cleanup(); cleanupErr == nil {
				t.Fatal("parent cleanup trusted a replaced private output path")
			}
			data, err := os.ReadFile(filepath.Join(aliasDirPath, "result.md"))
			if err != nil {
				t.Fatalf("replacement file was removed: %v", err)
			}
			if string(data) != "replacement\n" {
				t.Fatalf("replacement content = %q", data)
			}
		})
	}
}

func TestAbandonSupervisorResultTruncatesWhenQuarantineInspectionFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read mode-zero quarantine entries")
	}
	runPath := physicalTempDir(t)
	runDir, err := openVerifiedExistingDirPath(runPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	resultPath := filepath.Join(runPath, "result.md")
	resultFile, err := runDir.createExclusive("result.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resultFile.WriteString("partial verdict"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(resultPath, 0o000); err != nil {
		t.Fatal(err)
	}
	dirClone, err := runDir.cloneHandle()
	if err != nil {
		t.Fatal(err)
	}
	if err := abandonSupervisorResult(resultFile, dirClone, true); err != nil {
		t.Fatalf("abandonSupervisorResult: %v", err)
	}
	info, err := os.Stat(resultPath)
	if err != nil {
		t.Fatalf("restored reservation was not preserved for truncation: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("restored reservation size = %d, want 0 after truncation fallback", info.Size())
	}
	_ = os.Chmod(resultPath, 0o600)
}

func TestSupervisorResultAliasRejectsFifoOutputWithoutBlocking(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	parentPath := physicalTempDir(t)
	parentFile, err := os.Open(parentPath)
	if err != nil {
		t.Fatal(err)
	}
	dirName := ".gira-executor-fifo-test"
	if err := os.Mkdir(filepath.Join(parentPath, dirName), 0o700); err != nil {
		_ = parentFile.Close()
		t.Fatal(err)
	}
	outPath := filepath.Join(parentPath, dirName, "result.md")
	if err := os.WriteFile(outPath, nil, 0o600); err != nil {
		_ = parentFile.Close()
		t.Fatal(err)
	}
	dirHandle, err := os.Open(filepath.Join(parentPath, dirName))
	if err != nil {
		_ = parentFile.Close()
		t.Fatal(err)
	}
	dirInfo, err := dirHandle.Stat()
	if err != nil {
		_ = dirHandle.Close()
		_ = parentFile.Close()
		t.Fatal(err)
	}
	dirIdentity := fileSystemIdentity(dirHandle, dirInfo)
	_ = dirHandle.Close()
	outFile, err := os.Open(outPath)
	if err != nil {
		_ = parentFile.Close()
		t.Fatal(err)
	}
	outInfo, err := outFile.Stat()
	if err != nil {
		_ = outFile.Close()
		_ = parentFile.Close()
		t.Fatal(err)
	}
	fileIdentity := fileSystemIdentity(outFile, outInfo)
	_ = outFile.Close()
	alias, err := openSupervisorResultAlias(parentFile, dirName, dirIdentity, fileIdentity)
	if err != nil {
		t.Fatalf("openSupervisorResultAlias: %v", err)
	}
	defer func() { _ = alias.cleanup() }()
	if err := os.Remove(outPath); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(outPath, 0o600); err != nil {
		t.Fatalf("mkfifo: %v", err)
	}
	resultFile, err := os.OpenFile(filepath.Join(physicalTempDir(t), "result.md"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer resultFile.Close()
	done := make(chan error, 1)
	go func() {
		_, err := alias.copyToResult(resultFile)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("FIFO output was accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("FIFO output blocked the transfer")
	}
}

func openSupervisorAliasForTest(t *testing.T) (*supervisorResultAlias, string) {
	t.Helper()
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	_, _, _, _, movedRuns, _, _, runDir := newAnchoredTestRun(t)
	preparedAlias, err := prepareExecutorOutputAlias(runDir)
	if err != nil {
		_ = runDir.close()
		t.Fatalf("prepareExecutorOutputAlias: %v", err)
	}
	parentCopy, err := os.Open(movedRuns)
	if err != nil {
		preparedAlias.closeParent()
		_ = runDir.close()
		t.Fatalf("open private output parent: %v", err)
	}
	supervisorAlias, err := openSupervisorResultAlias(parentCopy, preparedAlias.dirName, preparedAlias.dirIdentity, preparedAlias.fileIdentity)
	if err != nil {
		_ = parentCopy.Close()
		preparedAlias.closeParent()
		_ = runDir.close()
		t.Fatalf("openSupervisorResultAlias: %v", err)
	}
	preparedAlias.closeParent()
	t.Cleanup(func() {
		_ = supervisorAlias.cleanup()
		_ = runDir.close()
	})
	return supervisorAlias, filepath.Join(movedRuns, preparedAlias.dirName, "result.md")
}

func TestSupervisorResultAliasPinsSourceAfterLauncherRelease(t *testing.T) {
	supervisorAlias, outPath := openSupervisorAliasForTest(t)
	if err := os.WriteFile(outPath, []byte("original-output\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(outPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outPath, []byte("replacement-output\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	resultFile, err := os.OpenFile(filepath.Join(physicalTempDir(t), "result.md"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer resultFile.Close()
	if _, err := supervisorAlias.copyToResult(resultFile); err == nil {
		t.Fatal("recreated private output file was accepted after launcher handles were released")
	}
	info, err := resultFile.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 0 {
		t.Fatalf("rejected replacement result size = %d, want 0", info.Size())
	}
}

func TestSupervisorResultAliasRejectsSourceChangeBeforeRecheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(string) error
	}{
		{
			name: "truncated",
			mutate: func(path string) error {
				return os.Truncate(path, 4)
			},
		},
		{
			name: "same length mutation",
			mutate: func(path string) error {
				return os.WriteFile(path, []byte("replaced-output\n"), 0o600)
			},
		},
		{
			name: "fifo replacement",
			mutate: func(path string) error {
				if err := os.Remove(path); err != nil {
					return err
				}
				return syscall.Mkfifo(path, 0o600)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			supervisorAlias, outPath := openSupervisorAliasForTest(t)
			if err := os.WriteFile(outPath, []byte("original-output\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			resultFile, err := os.OpenFile(filepath.Join(physicalTempDir(t), "result.md"), os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			defer resultFile.Close()
			previous := beforeResultSourceRecheck
			var mutateErr error
			beforeResultSourceRecheck = func() {
				mutateErr = tc.mutate(outPath)
			}
			defer func() { beforeResultSourceRecheck = previous }()
			done := make(chan error, 1)
			go func() {
				_, err := supervisorAlias.copyToResult(resultFile)
				done <- err
			}()
			select {
			case err := <-done:
				if mutateErr != nil {
					t.Fatalf("mutate source before recheck: %v", mutateErr)
				}
				if err == nil {
					t.Fatalf("source change (%s) during transfer was accepted", tc.name)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("source change (%s) blocked transfer verification", tc.name)
			}
		})
	}
}

func TestFinalizeTransferredSupervisorResultPropagatesFailures(t *testing.T) {
	originalCommit := commitOrdinaryResultTransferFn
	originalHeld := cleanupHeldResultDescriptorFn
	originalVerified := cleanupVerifiedResultDescriptorsFn
	t.Cleanup(func() {
		commitOrdinaryResultTransferFn = originalCommit
		cleanupHeldResultDescriptorFn = originalHeld
		cleanupVerifiedResultDescriptorsFn = originalVerified
	})
	injected := fmt.Errorf("injected finalization failure")

	commitOrdinaryResultTransferFn = func(*os.File, *os.File, string) error { return injected }
	if code := finalizeTransferredSupervisorResult(nil, nil, 0, true, "digest"); code != 1 {
		t.Fatalf("ordinary commit failure exit code = %d, want 1", code)
	}
	if code := finalizeTransferredSupervisorResult(nil, nil, 9, true, "digest"); code != 9 {
		t.Fatalf("ordinary commit failure replaced executor exit code with %d", code)
	}

	commitOrdinaryResultTransferFn = func(*os.File, *os.File, string) error { return nil }
	cleanupHeldResultDescriptorFn = func(*os.File, *os.File, string) error { return injected }
	if code := finalizeTransferredSupervisorResult(nil, nil, 0, true, "digest"); code != 1 {
		t.Fatalf("held cleanup failure exit code = %d, want 1", code)
	}

	cleanupVerifiedResultDescriptorsFn = func(*os.File, *os.File, int, string) error { return injected }
	if code := finalizeTransferredSupervisorResult(nil, nil, 0, false, "digest"); code != 1 {
		t.Fatalf("verified cleanup failure exit code = %d, want 1", code)
	}
	if code := finalizeTransferredSupervisorResult(nil, nil, 9, false, "digest"); code != 9 {
		t.Fatalf("verified cleanup failure replaced executor exit code with %d", code)
	}
}

func TestSupervisorFinalizationReportsMarkerWriteFailure(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write in a read-only directory")
	}
	expectedDigest := sha256HexBytes([]byte("result-data\n"))
	for _, tc := range []struct {
		name string
		run  func(resultFile, dirFile *os.File) error
	}{
		{name: "ordinary completion marker", run: func(resultFile, dirFile *os.File) error {
			return commitOrdinaryResultTransfer(resultFile, dirFile, expectedDigest)
		}},
		{name: "verified seal", run: func(resultFile, dirFile *os.File) error {
			return cleanupVerifiedResultDescriptors(resultFile, dirFile, 0, expectedDigest)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runPath := physicalTempDir(t)
			runDir, err := openVerifiedExistingDirPath(runPath)
			if err != nil {
				t.Fatal(err)
			}
			resultFile, err := runDir.createExclusive("result.md")
			if err != nil {
				_ = runDir.close()
				t.Fatal(err)
			}
			if _, err := resultFile.WriteString("result-data\n"); err != nil {
				_ = resultFile.Close()
				_ = runDir.close()
				t.Fatal(err)
			}
			dirClone, err := runDir.cloneHandle()
			if err != nil {
				_ = resultFile.Close()
				_ = runDir.close()
				t.Fatal(err)
			}
			if err := os.Chmod(runPath, 0o500); err != nil {
				_ = resultFile.Close()
				_ = dirClone.Close()
				_ = runDir.close()
				t.Fatal(err)
			}
			err = tc.run(resultFile, dirClone)
			_ = os.Chmod(runPath, 0o700)
			_ = resultFile.Close()
			_ = dirClone.Close()
			_ = runDir.close()
			if err == nil {
				t.Fatalf("%s write failure was not reported", tc.name)
			}
		})
	}
}

func TestSupervisorFinalizationRejectsChangedDestinationDigest(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(resultFile, dirFile *os.File, expectedDigest string) error
	}{
		{name: "ordinary commit", run: func(resultFile, dirFile *os.File, expectedDigest string) error {
			return commitOrdinaryResultTransfer(resultFile, dirFile, expectedDigest)
		}},
		{name: "verified seal", run: func(resultFile, dirFile *os.File, expectedDigest string) error {
			return cleanupVerifiedResultDescriptors(resultFile, dirFile, 0, expectedDigest)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			supervisorAlias, outPath := openSupervisorAliasForTest(t)
			if err := os.WriteFile(outPath, []byte("original-verdict\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			runPath := physicalTempDir(t)
			runDir, err := openVerifiedExistingDirPath(runPath)
			if err != nil {
				t.Fatal(err)
			}
			defer runDir.close()
			resultFile, err := runDir.createExclusive("result.md")
			if err != nil {
				t.Fatal(err)
			}
			digest, err := supervisorAlias.copyToResult(resultFile)
			if err != nil {
				_ = resultFile.Close()
				t.Fatalf("copyToResult: %v", err)
			}
			if err := os.WriteFile(filepath.Join(runPath, "result.md"), []byte("modified-verdict\n"), 0o600); err != nil {
				_ = resultFile.Close()
				t.Fatal(err)
			}
			dirClone, err := runDir.cloneHandle()
			if err != nil {
				_ = resultFile.Close()
				t.Fatal(err)
			}
			err = tc.run(resultFile, dirClone, digest)
			_ = resultFile.Close()
			_ = dirClone.Close()
			if err == nil {
				t.Fatal("changed destination bytes were accepted for finalization")
			}
			seal, sealErr := readRunResultSeal(runDir)
			if sealErr != nil {
				t.Fatalf("read result seal: %v", sealErr)
			}
			if seal != nil {
				t.Fatalf("changed destination bytes were sealed: %+v", seal)
			}
			complete, markerErr := readResultTransferCompleteMarker(runDir)
			if markerErr != nil {
				t.Fatalf("read transfer completion marker: %v", markerErr)
			}
			if complete != "" {
				t.Fatal("changed destination bytes were committed with a completion marker")
			}
		})
	}
}

func TestVerifiedFinalizationRejectsTruncatedTransfer(t *testing.T) {
	t.Run("nonempty truncated to zero", func(t *testing.T) {
		supervisorAlias, outPath := openSupervisorAliasForTest(t)
		if err := os.WriteFile(outPath, []byte("original-verdict\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runPath := physicalTempDir(t)
		runDir, err := openVerifiedExistingDirPath(runPath)
		if err != nil {
			t.Fatal(err)
		}
		defer runDir.close()
		resultFile, err := runDir.createExclusive("result.md")
		if err != nil {
			t.Fatal(err)
		}
		digest, err := supervisorAlias.copyToResult(resultFile)
		if err != nil {
			_ = resultFile.Close()
			t.Fatalf("copyToResult: %v", err)
		}
		dirClone, err := runDir.cloneHandle()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		if err := markResultTransferPending(dirClone); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		if err := resultFile.Truncate(0); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		cleanupErr := cleanupVerifiedResultDescriptors(resultFile, dirClone, 0, digest)
		if cleanupErr == nil || !strings.Contains(cleanupErr.Error(), "truncated") {
			t.Fatalf("verified finalization of truncated transfer = %v, want truncation refusal", cleanupErr)
		}
		if seal, sealErr := readRunResultSeal(runDir); sealErr != nil {
			t.Fatalf("read result seal: %v", sealErr)
		} else if seal != nil {
			t.Fatalf("truncated transfer was sealed: %+v", seal)
		}
		if complete, markerErr := readResultTransferCompleteMarker(runDir); markerErr != nil {
			t.Fatalf("read transfer completion marker: %v", markerErr)
		} else if complete != "" {
			t.Fatal("truncated transfer was committed with a completion marker")
		}
		if pending, pendingErr := runResultTransferPending(runDir); pendingErr != nil {
			t.Fatalf("read pending transfer marker: %v", pendingErr)
		} else if !pending {
			t.Fatal("truncated transfer cleared its pending recovery marker")
		}
	})

	t.Run("genuine empty output", func(t *testing.T) {
		supervisorAlias, outPath := openSupervisorAliasForTest(t)
		if err := os.WriteFile(outPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		runPath := physicalTempDir(t)
		runDir, err := openVerifiedExistingDirPath(runPath)
		if err != nil {
			t.Fatal(err)
		}
		defer runDir.close()
		resultFile, err := runDir.createExclusive("result.md")
		if err != nil {
			t.Fatal(err)
		}
		digest, err := supervisorAlias.copyToResult(resultFile)
		if err != nil {
			_ = resultFile.Close()
			t.Fatalf("copyToResult: %v", err)
		}
		if digest != sha256HexBytes(nil) {
			_ = resultFile.Close()
			t.Fatalf("empty output digest = %s, want %s", digest, sha256HexBytes(nil))
		}
		dirClone, err := runDir.cloneHandle()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		if err := markResultTransferPending(dirClone); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		if cleanupErr := cleanupVerifiedResultDescriptors(resultFile, dirClone, 0, digest); cleanupErr != nil {
			t.Fatalf("verified finalization of genuine empty output: %v", cleanupErr)
		}
		if _, statErr := os.Stat(filepath.Join(runPath, "result.md")); !os.IsNotExist(statErr) {
			t.Fatalf("genuine empty output reservation still exists: %v", statErr)
		}
		if pending, pendingErr := runResultTransferPending(runDir); pendingErr != nil {
			t.Fatalf("read pending transfer marker: %v", pendingErr)
		} else if pending {
			t.Fatal("genuine empty output left pending transfer marker")
		}
	})
}

func TestOrdinaryCompletionMarkerBindsValidatedDigest(t *testing.T) {
	supervisorAlias, outPath := openSupervisorAliasForTest(t)
	if err := os.WriteFile(outPath, []byte("original-verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runPath := physicalTempDir(t)
	runDir, err := openVerifiedExistingDirPath(runPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	resultFile, err := runDir.createExclusive("result.md")
	if err != nil {
		t.Fatal(err)
	}
	digest, err := supervisorAlias.copyToResult(resultFile)
	if err != nil {
		_ = resultFile.Close()
		t.Fatalf("copyToResult: %v", err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	identity := fileSystemIdentity(resultFile, resultInfo)
	dirClone, err := runDir.cloneHandle()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	commitErr := commitOrdinaryResultTransfer(resultFile, dirClone, digest)
	_ = resultFile.Close()
	_ = dirClone.Close()
	if commitErr != nil {
		t.Fatalf("commitOrdinaryResultTransfer: %v", commitErr)
	}
	markerIdentity, markerDigest, _, markerErr := readResultTransferCompleteMarkerInfo(runDir)
	if markerErr != nil {
		t.Fatalf("read completion marker: %v", markerErr)
	}
	if markerIdentity != identity || markerDigest != digest {
		t.Fatalf("completion marker = identity %q digest %q, want identity %q digest %q", markerIdentity, markerDigest, identity, digest)
	}
	manifest := RunManifest{ResultIdentity: identity}
	if exists, hasContent, gotDigest, _, _, inspectErr := inspectRunResultInDir(manifest, runDir, false, true); inspectErr != nil || !exists || !hasContent || gotDigest != digest {
		t.Fatalf("initial inspection exists=%v content=%v digest=%q err=%v", exists, hasContent, gotDigest, inspectErr)
	}
	if err := os.WriteFile(filepath.Join(runPath, "result.md"), []byte("modified-verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, _, inspectErr := inspectRunResultInDir(manifest, runDir, false, true); inspectErr == nil || !strings.Contains(inspectErr.Error(), "transfer completion marker") {
		t.Fatalf("same-inode rewrite inspection error = %v, want completion marker digest refusal", inspectErr)
	}
}

func TestOrdinaryFinalizationRejectsTruncatedCommittedResult(t *testing.T) {
	t.Run("nonempty truncated to zero", func(t *testing.T) {
		supervisorAlias, outPath := openSupervisorAliasForTest(t)
		if err := os.WriteFile(outPath, []byte("original-verdict\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		runPath := physicalTempDir(t)
		runDir, err := openVerifiedExistingDirPath(runPath)
		if err != nil {
			t.Fatal(err)
		}
		defer runDir.close()
		resultFile, err := runDir.createExclusive("result.md")
		if err != nil {
			t.Fatal(err)
		}
		digest, err := supervisorAlias.copyToResult(resultFile)
		if err != nil {
			_ = resultFile.Close()
			t.Fatalf("copyToResult: %v", err)
		}
		resultInfo, err := resultFile.Stat()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		identity := fileSystemIdentity(resultFile, resultInfo)
		dirClone, err := runDir.cloneHandle()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		if err := commitOrdinaryResultTransfer(resultFile, dirClone, digest); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatalf("commitOrdinaryResultTransfer: %v", err)
		}
		if err := resultFile.Truncate(0); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		cleanupErr := cleanupHeldResultDescriptor(resultFile, dirClone, digest)
		if cleanupErr == nil || !strings.Contains(cleanupErr.Error(), "truncated") {
			t.Fatalf("ordinary finalization of truncated committed result = %v, want truncation refusal", cleanupErr)
		}
		info, statErr := os.Stat(filepath.Join(runPath, "result.md"))
		if statErr != nil {
			t.Fatalf("truncated committed result was removed: %v", statErr)
		}
		if info.Size() != 0 {
			t.Fatalf("truncated committed result size = %d, want 0", info.Size())
		}
		markerIdentity, markerDigest, _, markerErr := readResultTransferCompleteMarkerInfo(runDir)
		if markerErr != nil {
			t.Fatalf("read completion marker: %v", markerErr)
		}
		if markerIdentity != identity || markerDigest != digest {
			t.Fatalf("completion marker = identity %q digest %q, want identity %q digest %q", markerIdentity, markerDigest, identity, digest)
		}
		manifest := RunManifest{ResultIdentity: identity}
		if _, _, _, _, _, inspectErr := inspectRunResultInDir(manifest, runDir, false, true); inspectErr == nil || !strings.Contains(inspectErr.Error(), "transfer completion marker") {
			t.Fatalf("truncated committed result inspection error = %v, want completion marker digest refusal", inspectErr)
		}
	})

	t.Run("genuine empty output", func(t *testing.T) {
		supervisorAlias, outPath := openSupervisorAliasForTest(t)
		if err := os.WriteFile(outPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		runPath := physicalTempDir(t)
		runDir, err := openVerifiedExistingDirPath(runPath)
		if err != nil {
			t.Fatal(err)
		}
		defer runDir.close()
		resultFile, err := runDir.createExclusive("result.md")
		if err != nil {
			t.Fatal(err)
		}
		digest, err := supervisorAlias.copyToResult(resultFile)
		if err != nil {
			_ = resultFile.Close()
			t.Fatalf("copyToResult: %v", err)
		}
		if digest != sha256HexBytes(nil) {
			_ = resultFile.Close()
			t.Fatalf("empty output digest = %s, want %s", digest, sha256HexBytes(nil))
		}
		dirClone, err := runDir.cloneHandle()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		if err := commitOrdinaryResultTransfer(resultFile, dirClone, digest); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatalf("commitOrdinaryResultTransfer: %v", err)
		}
		if cleanupErr := cleanupHeldResultDescriptor(resultFile, dirClone, digest); cleanupErr != nil {
			t.Fatalf("ordinary finalization of genuine empty output: %v", cleanupErr)
		}
		if _, statErr := os.Stat(filepath.Join(runPath, "result.md")); !os.IsNotExist(statErr) {
			t.Fatalf("genuine empty ordinary output reservation still exists: %v", statErr)
		}
		markerIdentity, markerDigest, markerInfo, markerErr := readResultTransferCompleteMarkerInfo(runDir)
		if markerErr != nil {
			t.Fatalf("read completion marker: %v", markerErr)
		}
		if markerInfo != nil || markerIdentity != "" || markerDigest != "" {
			t.Fatalf("genuine empty ordinary output left completion marker identity=%q digest=%q", markerIdentity, markerDigest)
		}
	})
}

func TestEmptyFinalizationKeepsTransferMarkerWhenResultEntryCannotBeRemoved(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) {
		supervisorAlias, outPath := openSupervisorAliasForTest(t)
		if err := os.WriteFile(outPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		runPath := physicalTempDir(t)
		runDir, err := openVerifiedExistingDirPath(runPath)
		if err != nil {
			t.Fatal(err)
		}
		defer runDir.close()
		resultFile, err := runDir.createExclusive("result.md")
		if err != nil {
			t.Fatal(err)
		}
		digest, err := supervisorAlias.copyToResult(resultFile)
		if err != nil {
			_ = resultFile.Close()
			t.Fatalf("copyToResult: %v", err)
		}
		dirClone, err := runDir.cloneHandle()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		if err := commitOrdinaryResultTransfer(resultFile, dirClone, digest); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatalf("commitOrdinaryResultTransfer: %v", err)
		}
		replacement := []byte("replacement result after commit\n")
		resultPath := filepath.Join(runPath, "result.md")
		if err := os.Remove(resultPath); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		if err := os.WriteFile(resultPath, replacement, 0o600); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		cleanupErr := cleanupHeldResultDescriptor(resultFile, dirClone, digest)
		if cleanupErr == nil || !strings.Contains(cleanupErr.Error(), "remained") {
			t.Fatalf("ordinary empty cleanup error = %v, want preserved replacement refusal", cleanupErr)
		}
		stored, err := os.ReadFile(resultPath)
		if err != nil || !bytes.Equal(stored, replacement) {
			t.Fatalf("ordinary cleanup changed replacement result to %q err=%v", stored, err)
		}
		markerIdentity, markerDigest, markerInfo, markerErr := readResultTransferCompleteMarkerInfo(runDir)
		if markerErr != nil {
			t.Fatalf("read completion marker: %v", markerErr)
		}
		if markerInfo == nil || markerIdentity == "" || markerDigest != digest {
			t.Fatalf("ordinary cleanup removed or changed completion marker identity=%q digest=%q", markerIdentity, markerDigest)
		}
	})

	t.Run("verified", func(t *testing.T) {
		supervisorAlias, outPath := openSupervisorAliasForTest(t)
		if err := os.WriteFile(outPath, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		runPath := physicalTempDir(t)
		runDir, err := openVerifiedExistingDirPath(runPath)
		if err != nil {
			t.Fatal(err)
		}
		defer runDir.close()
		resultFile, err := runDir.createExclusive("result.md")
		if err != nil {
			t.Fatal(err)
		}
		digest, err := supervisorAlias.copyToResult(resultFile)
		if err != nil {
			_ = resultFile.Close()
			t.Fatalf("copyToResult: %v", err)
		}
		dirClone, err := runDir.cloneHandle()
		if err != nil {
			_ = resultFile.Close()
			t.Fatal(err)
		}
		if err := markResultTransferPending(dirClone); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		replacement := []byte("replacement verified result\n")
		resultPath := filepath.Join(runPath, "result.md")
		if err := os.Remove(resultPath); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		if err := os.WriteFile(resultPath, replacement, 0o600); err != nil {
			_ = resultFile.Close()
			_ = dirClone.Close()
			t.Fatal(err)
		}
		cleanupErr := cleanupVerifiedResultDescriptors(resultFile, dirClone, 0, digest)
		if cleanupErr == nil || !strings.Contains(cleanupErr.Error(), "remained") {
			t.Fatalf("verified empty cleanup error = %v, want preserved replacement refusal", cleanupErr)
		}
		stored, err := os.ReadFile(resultPath)
		if err != nil || !bytes.Equal(stored, replacement) {
			t.Fatalf("verified cleanup changed replacement result to %q err=%v", stored, err)
		}
		if pending, pendingErr := runResultTransferPending(runDir); pendingErr != nil {
			t.Fatalf("read pending marker: %v", pendingErr)
		} else if !pending {
			t.Fatal("verified cleanup removed pending marker after failing to remove result")
		}
	})
}

func TestCompletionMarkerTruncationRejectsDigestBypass(t *testing.T) {
	for _, tc := range []struct {
		name   string
		marker func(identity string) []byte
	}{
		{name: "identity-only", marker: func(identity string) []byte { return []byte(identity + "\n") }},
		{name: "empty", marker: func(string) []byte { return nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			supervisorAlias, outPath := openSupervisorAliasForTest(t)
			if err := os.WriteFile(outPath, []byte("original-verdict\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			runPath := physicalTempDir(t)
			runDir, err := openVerifiedExistingDirPath(runPath)
			if err != nil {
				t.Fatal(err)
			}
			defer runDir.close()
			resultFile, err := runDir.createExclusive("result.md")
			if err != nil {
				t.Fatal(err)
			}
			digest, err := supervisorAlias.copyToResult(resultFile)
			if err != nil {
				_ = resultFile.Close()
				t.Fatalf("copyToResult: %v", err)
			}
			resultInfo, err := resultFile.Stat()
			if err != nil {
				_ = resultFile.Close()
				t.Fatal(err)
			}
			identity := fileSystemIdentity(resultFile, resultInfo)
			dirClone, err := runDir.cloneHandle()
			if err != nil {
				_ = resultFile.Close()
				t.Fatal(err)
			}
			commitErr := commitOrdinaryResultTransfer(resultFile, dirClone, digest)
			_ = resultFile.Close()
			_ = dirClone.Close()
			if commitErr != nil {
				t.Fatalf("commitOrdinaryResultTransfer: %v", commitErr)
			}
			markerPath := filepath.Join(runPath, runResultTransferredMarkerName)
			if err := os.WriteFile(markerPath, tc.marker(identity), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(runPath, "result.md"), []byte("modified-verdict\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			manifest := RunManifest{ResultIdentity: identity}
			if _, _, _, _, _, inspectErr := inspectRunResultInDir(manifest, runDir, false, true); inspectErr == nil || !strings.Contains(inspectErr.Error(), "transfer completion marker") {
				t.Fatalf("truncated marker inspection error = %v, want completion marker refusal", inspectErr)
			}
		})
	}
}

func TestPreparedExecutorAbortPreservesReplacementSeal(t *testing.T) {
	runPath := physicalTempDir(t)
	runDir, err := openVerifiedExistingDirPath(runPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	resultFile, err := runDir.createExclusive("result.md")
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	resultIdentity := fileSystemIdentity(resultFile, resultInfo)
	if resultIdentity == "" {
		_ = resultFile.Close()
		t.Fatal("result identity is unavailable")
	}
	if err := os.WriteFile(filepath.Join(runPath, runResultTransferMarkerName), nil, 0o600); err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	sealData, err := json.MarshalIndent(runResultSeal{
		SchemaVersion: runResultSealSchemaVersion,
		Identity:      resultIdentity,
		Size:          resultInfo.Size(),
		SHA256:        strings.Repeat("0", 64),
		ExitCode:      0,
	}, "", "  ")
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	sealData = append(sealData, '\n')
	sealPath := filepath.Join(runPath, runResultSealName)
	if err := os.WriteFile(sealPath, sealData, 0o600); err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	previous := afterRunResultSealRead
	t.Cleanup(func() { afterRunResultSealRead = previous })
	replaced := false
	var replaceErr error
	afterRunResultSealRead = func() {
		if replaced {
			return
		}
		replaced = true
		if err := os.Remove(sealPath); err != nil {
			replaceErr = err
			return
		}
		replaceErr = os.WriteFile(sealPath, sealData, 0o600)
	}
	prepared := &PreparedExecutor{
		dir:            runDir,
		resultInfo:     resultInfo,
		keepResult:     resultFile,
		resultIdentity: resultIdentity,
	}
	err = prepared.Abort()
	if replaceErr != nil {
		t.Fatalf("replace seal after validation: %v", replaceErr)
	}
	if !replaced {
		t.Fatal("seal replacement hook did not run during abort")
	}
	if err == nil || !strings.Contains(err.Error(), "seal remained after abort cleanup") {
		t.Fatalf("Abort seal replacement error = %v, want preserved seal refusal", err)
	}
	current, readErr := os.ReadFile(sealPath)
	if readErr != nil {
		t.Fatalf("replacement seal was removed during abort: %v", readErr)
	}
	if !bytes.Equal(current, sealData) {
		t.Fatalf("replacement seal content = %s, want %s", current, sealData)
	}
	if _, statErr := os.Stat(filepath.Join(runPath, "result.md")); !os.IsNotExist(statErr) {
		t.Fatalf("abort left result reservation: %v", statErr)
	}
}

func TestPreparedExecutorAbortPreservesReplacementTransferMarker(t *testing.T) {
	runPath := physicalTempDir(t)
	runDir, err := openVerifiedExistingDirPath(runPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDir.close()
	resultFile, err := runDir.createExclusive("result.md")
	if err != nil {
		t.Fatal(err)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	resultIdentity := fileSystemIdentity(resultFile, resultInfo)
	if resultIdentity == "" {
		_ = resultFile.Close()
		t.Fatal("result identity is unavailable")
	}
	pendingPath := filepath.Join(runPath, runResultTransferMarkerName)
	if err := os.WriteFile(pendingPath, nil, 0o600); err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	sealData, err := json.MarshalIndent(runResultSeal{
		SchemaVersion: runResultSealSchemaVersion,
		Identity:      resultIdentity,
		Size:          resultInfo.Size(),
		SHA256:        strings.Repeat("0", 64),
		ExitCode:      0,
	}, "", "  ")
	if err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	sealData = append(sealData, '\n')
	if err := os.WriteFile(filepath.Join(runPath, runResultSealName), sealData, 0o600); err != nil {
		_ = resultFile.Close()
		t.Fatal(err)
	}
	previous := afterRunResultSealRead
	t.Cleanup(func() { afterRunResultSealRead = previous })
	replacementMarker := []byte("replacement-pending-marker\n")
	replaced := false
	var replaceErr error
	afterRunResultSealRead = func() {
		if replaced {
			return
		}
		replaced = true
		if err := os.Remove(pendingPath); err != nil {
			replaceErr = err
			return
		}
		replaceErr = os.WriteFile(pendingPath, replacementMarker, 0o600)
	}
	prepared := &PreparedExecutor{
		dir:            runDir,
		resultInfo:     resultInfo,
		keepResult:     resultFile,
		resultIdentity: resultIdentity,
	}
	err = prepared.Abort()
	if replaceErr != nil {
		t.Fatalf("replace pending transfer marker during abort: %v", replaceErr)
	}
	if !replaced {
		t.Fatal("pending marker replacement hook did not run during abort")
	}
	if err == nil || !strings.Contains(err.Error(), "changed before cleanup") {
		t.Fatalf("Abort marker replacement error = %v, want marker identity refusal", err)
	}
	current, readErr := os.ReadFile(pendingPath)
	if readErr != nil {
		t.Fatalf("replacement pending marker was removed during abort: %v", readErr)
	}
	if !bytes.Equal(current, replacementMarker) {
		t.Fatalf("replacement pending marker content = %s, want %s", current, replacementMarker)
	}
	if _, statErr := os.Stat(filepath.Join(runPath, "result.md")); !os.IsNotExist(statErr) {
		t.Fatalf("abort left result reservation: %v", statErr)
	}
}

func TestPrepareRunExecutorRejectsAtomicRenameOutputAndCleansPrivateDir(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	command := []string{"sh", "-c", `printf 'renamed-result\n' > "$1.tmp"; mv "$1.tmp" "$1"`, "sh", resultPath}
	cmd, _ := startPrepared(t, manifest, command)
	if err := cmd.Wait(); err == nil {
		t.Fatal("atomic rename over the supplied output path was accepted")
	}
	if _, err := os.Stat(filepath.Join(movedRuns, runID, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("rejected renamed output was left at result path: %v", err)
	}
	entries, err := os.ReadDir(movedRuns)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".gira-executor-") {
			t.Fatalf("rejected renamed output left private executor directory: %s", entry.Name())
		}
	}
}

func TestPrepareRunExecutorBindsResultInodeAgainstSymlink(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	command := []string{"sh", "-c", `printf 'inode-data\n' > "$1"`, "sh", resultPath}
	prepared, err := PrepareRunExecutor(manifest, command)
	if err != nil {
		t.Fatalf("PrepareRunExecutor: %v", err)
	}
	foreignFile := filepath.Join(physicalTempDir(t), "foreign.md")
	if err := os.WriteFile(foreignFile, []byte("foreign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	movedResult := filepath.Join(movedRuns, runID, "result.md")
	if err := os.Remove(movedResult); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(foreignFile, movedResult); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(prepared.Executable, prepared.Args...)
	cmd.ExtraFiles = prepared.ExtraFiles
	if err := cmd.Start(); err != nil {
		prepared.Abort()
		t.Fatalf("start supervisor: %v", err)
	}
	// Close the parent ack/duplicate dir descriptors but keep the result
	// descriptor open to inspect what was written to the reserved inode.
	_ = prepared.parentFiles[1].Close()
	_ = prepared.parentFiles[2].Close()
	prepared.parentFiles = prepared.parentFiles[:1]
	if err := prepared.WaitStarted(); err != nil {
		prepared.Abort()
		_ = cmd.Wait()
		t.Fatalf("supervisor launch acknowledgement: %v", err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("supervisor accepted a result path replaced by a symlink during verified finalization")
	}
	foreignAfter, err := os.ReadFile(foreignFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(foreignAfter) != "foreign\n" {
		t.Fatalf("foreign result modified through symlink: %q", foreignAfter)
	}
	info, err := prepared.ExtraFiles[0].Stat()
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != int64(len("inode-data\n")) {
		t.Fatalf("anchored result inode size = %d, want %d", info.Size(), len("inode-data\n"))
	}
	prepared.CloseParent()
}

func TestPrepareRunExecutorAbortPreservesReplacementResult(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	prepared, err := PrepareRunExecutor(manifest, []string{"sh", "-c", "exit 0", "sh", resultPath})
	if err != nil {
		t.Fatal(err)
	}
	prepared.CloseParent()
	movedResult := filepath.Join(movedRuns, runID, "result.md")
	if err := os.Remove(movedResult); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(movedResult, []byte("replacement\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared.Abort()
	after, err := os.ReadFile(movedResult)
	if err != nil {
		t.Fatalf("replacement result was removed by abort: %v", err)
	}
	if string(after) != "replacement\n" {
		t.Fatalf("replacement result changed: %q", after)
	}
}

func TestPrepareRunExecutorAbortPreservesWrittenReservation(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	prepared, err := PrepareRunExecutor(manifest, []string{"sh", "-c", "exit 0", "sh", resultPath})
	if err != nil {
		t.Fatal(err)
	}
	movedResult := filepath.Join(movedRuns, runID, "result.md")
	if err := os.WriteFile(movedResult, []byte("written result\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prepared.Abort()
	after, err := os.ReadFile(movedResult)
	if err != nil {
		t.Fatalf("written result removed by abort: %v", err)
	}
	if string(after) != "written result\n" {
		t.Fatalf("written result changed: %q", after)
	}
}

func TestPrepareRunExecutorCleansEmptyReservationOnFailure(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	cmd, _ := startPrepared(t, manifest, []string{"sh", "-c", "exit 7", "sh", resultPath})
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected failing executor command")
	}
	if _, err := os.Stat(filepath.Join(movedRuns, runID, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("empty result reservation was not cleaned up: %v", err)
	}
}

func TestPrepareRunExecutorCleanupPreservesReplacementResult(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	marker := filepath.Join(physicalTempDir(t), "release")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	command := []string{"sh", "-c", `while [ ! -f "$2" ]; do sleep 0.01; done; exit 7`, "sh", resultPath, marker}
	cmd, _ := startPrepared(t, manifest, command)
	movedResult := filepath.Join(movedRuns, runID, "result.md")
	if err := os.Remove(movedResult); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(movedResult, []byte("replacement\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("go"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected failing executor command")
	}
	after, err := os.ReadFile(movedResult)
	if err != nil {
		t.Fatalf("replacement result was removed by supervisor cleanup: %v", err)
	}
	if string(after) != "replacement\n" {
		t.Fatalf("replacement result changed: %q", after)
	}
}

func TestPrepareRunExecutorRejectsMissingExecutableBeforeResultCreation(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	if _, err := PrepareRunExecutor(manifest, []string{"gira-missing-codex-executable", "-o", resultPath}); err == nil || !strings.Contains(err.Error(), "resolve executor executable") {
		t.Fatalf("missing executable error = %v, want resolve refusal", err)
	}
	if _, err := os.Stat(filepath.Join(movedRuns, runID, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("missing executable created result file: %v", err)
	}
}

func TestPrepareRunExecutorReportsActualLaunchFailure(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{ResultPath: resultPath, storage: anchor}
	script := filepath.Join(physicalTempDir(t), "missing-interpreter")
	if err := os.WriteFile(script, []byte("#!/nonexistent/gira-interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareRunExecutor(manifest, []string{script, resultPath})
	if err != nil {
		t.Fatalf("PrepareRunExecutor: %v", err)
	}
	cmd := exec.Command(prepared.Executable, prepared.Args...)
	cmd.ExtraFiles = prepared.ExtraFiles
	if err := cmd.Start(); err != nil {
		prepared.Abort()
		t.Fatalf("start supervisor: %v", err)
	}
	prepared.CloseParent()
	launchErr := prepared.WaitStarted()
	if launchErr == nil || !strings.Contains(launchErr.Error(), "start executor") {
		prepared.Abort()
		_ = cmd.Wait()
		t.Fatalf("launch acknowledgement error = %v, want actual executor start failure", launchErr)
	}
	prepared.Abort()
	_ = cmd.Wait()
	if _, err := os.Stat(filepath.Join(movedRuns, runID, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("failed launch left result reservation: %v", err)
	}
}

func TestPrepareRunExecutorUsesVerifiedWorkDir(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	workDir := filepath.Join(physicalTempDir(t), "work")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	physicalWorkDir, err := ResolveRunWorkDir(workDir)
	if err != nil {
		t.Fatal(err)
	}
	workDirHandle, err := openVerifiedExistingDirPath(physicalWorkDir)
	if err != nil {
		t.Fatal(err)
	}
	defer workDirHandle.close()
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, workDir: workDirHandle, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{WorkDir: physicalWorkDir, ResultPath: resultPath, storage: anchor}
	command := []string{"sh", "-c", `pwd -P > "$1"`, "sh", resultPath}
	cmd, _ := startPrepared(t, manifest, command)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("supervisor command failed: %v", err)
	}
	written, err := os.ReadFile(filepath.Join(movedRuns, runID, "result.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(written)) != physicalWorkDir {
		t.Fatalf("verified executor cwd = %q, want %q", strings.TrimSpace(string(written)), physicalWorkDir)
	}
}

func TestPrepareRunExecutorRejectsWorkDirSwapBeforeLaunch(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	base := physicalTempDir(t)
	workDir := filepath.Join(base, "work")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	physicalWorkDir, err := ResolveRunWorkDir(workDir)
	if err != nil {
		t.Fatal(err)
	}
	workDirHandle, err := openVerifiedExistingDirPath(physicalWorkDir)
	if err != nil {
		t.Fatal(err)
	}
	defer workDirHandle.close()
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, workDir: workDirHandle, path: anchorPath}
	resultPath := filepath.Join(anchorPath, "result.md")
	manifest := RunManifest{WorkDir: physicalWorkDir, ResultPath: resultPath, storage: anchor}
	prepared, err := PrepareRunExecutor(manifest, []string{"sh", "-c", "exit 0", "sh", resultPath})
	if err != nil {
		t.Fatalf("PrepareRunExecutor: %v", err)
	}
	replacement := physicalTempDir(t)
	movedWorkDir := filepath.Join(base, "moved-work")
	if err := os.Rename(workDir, movedWorkDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(replacement, workDir); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(prepared.Executable, prepared.Args...)
	cmd.ExtraFiles = prepared.ExtraFiles
	if err := cmd.Start(); err != nil {
		prepared.Abort()
		t.Fatalf("start supervisor: %v", err)
	}
	prepared.CloseParent()
	launchErr := prepared.WaitStarted()
	if launchErr == nil || !strings.Contains(launchErr.Error(), "no longer matches the verified directory") {
		prepared.Abort()
		_ = cmd.Wait()
		t.Fatalf("workdir swap launch error = %v, want verified workdir refusal", launchErr)
	}
	prepared.Abort()
	_ = cmd.Wait()
	if _, err := os.Stat(filepath.Join(movedRuns, runID, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("workdir swap left result reservation: %v", err)
	}
}

func TestOpenRunPromptFileSnapshotIsImmutable(t *testing.T) {
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	prompt := []byte("approved prompt\n")
	if err := anchor.writeFileExclusive("prompt.json", prompt); err != nil {
		t.Fatal(err)
	}
	anchor.promptSHA256 = sha256HexBytes(prompt)
	manifest := RunManifest{PromptPath: filepath.Join(anchorPath, "prompt.json"), storage: anchor}
	file, err := OpenRunPromptFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	promptPath := filepath.Join(movedRuns, runID, "prompt.json")
	if err := os.WriteFile(promptPath, []byte("mutated same inode\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(prompt) {
		t.Fatalf("verified prompt snapshot = %q, want original %q", data, prompt)
	}
}

func TestOpenRunPromptFileRejectsReplacementAfterCapture(t *testing.T) {
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	prompt := []byte("approved prompt\n")
	if err := anchor.writeFileExclusive("prompt.json", prompt); err != nil {
		t.Fatal(err)
	}
	anchor.promptSHA256 = sha256HexBytes(prompt)
	manifest := RunManifest{PromptPath: filepath.Join(anchorPath, "prompt.json"), storage: anchor}
	file, err := OpenRunPromptFile(manifest)
	if err != nil {
		t.Fatalf("OpenRunPromptFile approved prompt: %v", err)
	}
	data, err := io.ReadAll(file)
	_ = file.Close()
	if err != nil || string(data) != string(prompt) {
		t.Fatalf("approved prompt read = %q, err=%v", data, err)
	}
	if err := os.WriteFile(filepath.Join(movedRuns, runID, "prompt.json"), []byte("replacement prompt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRunPromptFile(manifest); err == nil || !strings.Contains(err.Error(), "changed after capture") {
		t.Fatalf("replacement prompt error = %v, want digest refusal", err)
	}
}

func TestOpenRunEventLogFileExclusiveRejectsPlantedHardlink(t *testing.T) {
	_, _, _, _, movedRuns, runID, anchorPath, runDir := newAnchoredTestRun(t)
	defer runDir.close()
	anchor := &runStorageAnchor{dir: runDir, path: anchorPath}
	foreign := filepath.Join(physicalTempDir(t), "foreign.log")
	if err := os.WriteFile(foreign, []byte("foreign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(movedRuns, runID, "events.jsonl")
	if err := os.Link(foreign, logPath); err != nil {
		t.Skipf("hard link unavailable: %v", err)
	}
	manifest := RunManifest{EventLogPath: filepath.Join(anchorPath, "events.jsonl"), storage: anchor}
	if _, err := OpenRunEventLogFile(manifest); err == nil || !os.IsExist(err) {
		t.Fatalf("planted event log error = %v, want exclusive-create refusal", err)
	}
	after, err := os.ReadFile(foreign)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != "foreign\n" {
		t.Fatalf("foreign log modified: %q", after)
	}
}

func TestOpenReadRejectsFIFOWithoutBlocking(t *testing.T) {
	base := physicalTempDir(t)
	stateRoot := filepath.Join(base, "state")
	runsDir := filepath.Join(stateRoot, "runs")
	if err := os.MkdirAll(runsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	handle, err := openVerifiedStorageDirs(stateRoot, runsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer handle.close()
	if err := syscall.Mkfifo(filepath.Join(runsDir, "fifo"), 0o600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := handle.openRead("fifo")
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("openRead FIFO error = %v, want regular-file refusal", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("openRead blocked on FIFO")
	}
}

func TestOpenVerifiedStorageDirsUsesSearchOnlyParentPermission(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("search-only directory handles require Linux O_PATH")
	}
	base := physicalTempDir(t)
	shared := filepath.Join(base, "shared")
	stateRoot := filepath.Join(shared, "state")
	if err := os.MkdirAll(stateRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shared, 0o700) })
	handle, err := openVerifiedStorageDirs(stateRoot, filepath.Join(stateRoot, "runs"))
	if err != nil {
		t.Fatalf("search-only parent rejected: %v", err)
	}
	if err := handle.close(); err != nil {
		t.Fatal(err)
	}
}

func TestVerifiedExecutorEnvironmentStripsGitOverrides(t *testing.T) {
	t.Setenv("GIT_DIR", "/tmp/other")
	t.Setenv("GIT_WORK_TREE", "/tmp/other")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'diff.ignoreSubmodules=all'")
	env := VerifiedExecutorEnvironment()
	for _, entry := range env {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_DIR") || strings.HasPrefix(strings.ToUpper(key), "GIT_WORK_TREE") || strings.HasPrefix(strings.ToUpper(key), "GIT_CONFIG_PARAMETERS") {
			t.Fatalf("verified executor environment retained %q", entry)
		}
	}
	foundOptional := false
	for _, entry := range env {
		if entry == "GIT_OPTIONAL_LOCKS=0" {
			foundOptional = true
		}
	}
	if !foundOptional {
		t.Fatalf("verified executor environment missing GIT_OPTIONAL_LOCKS=0")
	}
}

func TestRunCompleteRejectsFIFOWithoutBlocking(t *testing.T) {
	stateRoot := physicalTempDir(t)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	cases := []struct {
		name  string
		setup func(t *testing.T, runDir string)
	}{
		{
			name: "manifest FIFO",
			setup: func(t *testing.T, runDir string) {
				if err := syscall.Mkfifo(filepath.Join(runDir, "manifest.json"), 0o600); err != nil {
					t.Skipf("mkfifo unavailable: %v", err)
				}
			},
		},
		{
			name: "result FIFO",
			setup: func(t *testing.T, runDir string) {
				manifest := RunManifest{
					SchemaVersion:  RunManifestSchemaVersion,
					RunID:          "fifo-result-run",
					Repo:           repo.FullName(),
					Ticket:         46,
					Role:           "reviewer",
					Executor:       "codex",
					Status:         "prepared",
					StartedAt:      "2026-12-01T00:00:00Z",
					ManifestPath:   filepath.Join(runDir, "manifest.json"),
					ResultPath:     filepath.Join(runDir, "result.md"),
					PrivateStorage: true,
				}
				data, err := json.MarshalIndent(manifest, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(runDir, "manifest.json"), append(data, '\n'), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := syscall.Mkfifo(filepath.Join(runDir, "result.md"), 0o600); err != nil {
					t.Skipf("mkfifo unavailable: %v", err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runID := "fifo-result-run"
			if tc.name == "manifest FIFO" {
				runID = "fifo-manifest-run"
			}
			runDir := filepath.Join(stateRoot, "runs", runID)
			if err := os.MkdirAll(runDir, 0o700); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, runDir)
			done := make(chan error, 1)
			go func() {
				_, err := BuildRunCompleteReport(RunCompleteInput{
					Repo:      repo,
					Ticket:    46,
					RunID:     runID,
					StateRoot: stateRoot,
					Result:    []byte("recommended_action: approve\n"),
					Apply:     true,
				})
				done <- err
			}()
			select {
			case err := <-done:
				if err == nil || (!strings.Contains(err.Error(), "not a regular file") && !strings.Contains(err.Error(), "read run manifest")) {
					t.Fatalf("FIFO completion error = %v, want nonblocking regular-file refusal", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("run complete blocked on FIFO")
			}
		})
	}
}

func TestVerifiedRunResultIdentityRejectsReplacementRegularFile(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	stateRoot := physicalTempDir(t)
	runsDir := filepath.Join(stateRoot, "runs")
	runID := "identity-run"
	runDirPath := filepath.Join(runsDir, runID)
	if err := os.MkdirAll(runDirPath, 0o700); err != nil {
		t.Fatal(err)
	}
	runDirHandle, err := openVerifiedExistingDirPath(runDirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDirHandle.close()
	resultPath := filepath.Join(runDirPath, "result.md")
	manifestPath := filepath.Join(runDirPath, "manifest.json")
	anchor := &runStorageAnchor{dir: runDirHandle, path: runDirPath}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
		Repo:           "StatPan/gira",
		Ticket:         1071,
		Role:           "reviewer",
		Status:         "running",
		PID:            os.Getpid(),
		ManifestPath:   manifestPath,
		ResultPath:     resultPath,
		PrivateStorage: true,
		storage:        anchor,
	}
	prepared, err := PrepareRunExecutor(manifest, []string{"sh", "-c", "exit 0", "sh", resultPath})
	if err != nil {
		t.Fatalf("PrepareRunExecutor: %v", err)
	}
	defer prepared.Abort()
	defer prepared.ReleaseResult()
	if err := WriteRunManifest(manifest); err != nil {
		t.Fatal(err)
	}
	manifest.ResultIdentity = anchor.resultIdentity
	if manifest.ResultIdentity == "" {
		t.Fatal("verified result identity was not recorded")
	}
	if err := os.Remove(resultPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(resultPath, []byte("replacement verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if refreshed, _, refreshErr := RefreshRunManifest(manifest, time.Now().UTC()); refreshErr == nil || refreshed.Status == "completed" {
		t.Fatalf("replaced result refresh = status %q err %v, want identity refusal", refreshed.Status, refreshErr)
	}
	if result, err := ReadRunResult(manifest); err == nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("replaced result read = %q err=%v, want identity refusal", result, err)
	}
}

func TestSelectRunManifestKeepsOnlyBestHandleUnderFDLimit(t *testing.T) {
	var limit syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &limit); err != nil {
		t.Skipf("getrlimit unavailable: %v", err)
	}
	if limit.Cur < 64 {
		t.Skipf("soft fd limit too low for selection stress: %d", limit.Cur)
	}
	stateRoot := physicalTempDir(t)
	workDir := physicalTempDir(t)
	repo := RepoRef{Owner: "StatPan", Name: "gira"}
	const runCount = 80
	base := time.Date(2026, 12, 25, 3, 4, 5, 0, time.UTC)
	for i := 0; i < runCount; i++ {
		runID := fmt.Sprintf("fd-run-%03d", i)
		if _, err := BuildRunStartReport(RunStartInput{
			Repo:      repo,
			Ticket:    1071,
			Role:      "reviewer",
			RunID:     runID,
			StateRoot: stateRoot,
			WorkDir:   workDir,
			Prompt:    []byte("{}\n"),
			Apply:     true,
			Now:       base.Add(time.Duration(i) * time.Minute),
		}); err != nil {
			t.Fatalf("create run %d: %v", i, err)
		}
	}
	restricted := limit
	restricted.Cur = 48
	if restricted.Cur > restricted.Max {
		restricted.Cur = restricted.Max
	}
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &restricted); err != nil {
		t.Skipf("setrlimit unavailable: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &limit) })
	selected, matches, err := selectRunManifest(RunSelectInput{StateRoot: stateRoot, Latest: true})
	if err != nil {
		t.Fatalf("selectRunManifest under fd limit: %v", err)
	}
	if selected == nil || selected.RunID != fmt.Sprintf("fd-run-%03d", runCount-1) {
		t.Fatalf("selected = %+v, want newest run", selected)
	}
	defer selected.CloseSelectedRun()
	if len(matches) != runCount {
		t.Fatalf("matches = %d, want %d", len(matches), runCount)
	}
}

func TestVerifiedSupervisorSealsResultAgainstPostExitRewrite(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	stateRoot := physicalTempDir(t)
	runsDir := filepath.Join(stateRoot, "runs")
	runID := "sealed-result-run"
	runDirPath := filepath.Join(runsDir, runID)
	if err := os.MkdirAll(runDirPath, 0o700); err != nil {
		t.Fatal(err)
	}
	runDirHandle, err := openVerifiedExistingDirPath(runDirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDirHandle.close()
	resultPath := filepath.Join(runDirPath, "result.md")
	manifestPath := filepath.Join(runDirPath, "manifest.json")
	anchor := &runStorageAnchor{dir: runDirHandle, path: runDirPath}
	manifest := RunManifest{
		SchemaVersion:  RunManifestSchemaVersion,
		RunID:          runID,
		Repo:           "StatPan/gira",
		Ticket:         1071,
		Role:           "reviewer",
		Status:         "running",
		PID:            999999,
		ManifestPath:   manifestPath,
		ResultPath:     resultPath,
		PrivateStorage: true,
		storage:        anchor,
	}
	cmd, _ := startPrepared(t, manifest, []string{"sh", "-c", `printf 'approved\n' > "$1"`, "sh", resultPath})
	if err := cmd.Wait(); err != nil {
		t.Fatalf("supervisor command failed: %v", err)
	}
	manifest.ResultIdentity = anchor.resultIdentity
	if manifest.ResultIdentity == "" {
		t.Fatal("supervisor did not record result identity")
	}
	if _, err := os.Stat(filepath.Join(runDirPath, runResultSealName)); err != nil {
		t.Fatalf("supervisor did not write result seal: %v", err)
	}
	if err := os.WriteFile(resultPath, []byte("tampered\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if refreshed, _, err := RefreshRunManifest(manifest, time.Now().UTC()); err == nil || refreshed.Status == "completed" || !strings.Contains(err.Error(), "supervisor seal") {
		t.Fatalf("post-exit same-inode rewrite refresh = status %q err %v, want seal refusal", refreshed.Status, err)
	}
}

func TestVerifiedSupervisorFailedExecutorDoesNotComplete(t *testing.T) {
	if !VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skipf("sh unavailable: %v", err)
	}
	stateRoot := physicalTempDir(t)
	runsDir := filepath.Join(stateRoot, "runs")
	runID := "failed-supervisor-result-run"
	runDirPath := filepath.Join(runsDir, runID)
	if err := os.MkdirAll(runDirPath, 0o700); err != nil {
		t.Fatal(err)
	}
	runDirHandle, err := openVerifiedExistingDirPath(runDirPath)
	if err != nil {
		t.Fatal(err)
	}
	defer runDirHandle.close()
	resultPath := filepath.Join(runDirPath, "result.md")
	manifestPath := filepath.Join(runDirPath, "manifest.json")
	anchor := &runStorageAnchor{dir: runDirHandle, path: runDirPath}
	manifest := RunManifest{
		SchemaVersion:      RunManifestSchemaVersion,
		RunID:              runID,
		Repo:               "StatPan/gira",
		Ticket:             1071,
		Role:               "reviewer",
		Status:             "running",
		PID:                999999,
		ManifestPath:       manifestPath,
		ResultPath:         resultPath,
		ResultSealRequired: true,
		PrivateStorage:     true,
		storage:            anchor,
	}
	cmd, _ := startPrepared(t, manifest, []string{"sh", "-c", `printf 'partial verdict\n' > "$1"; exit 7`, "sh", resultPath})
	waitErr := cmd.Wait()
	exitErr, ok := waitErr.(*exec.ExitError)
	if !ok || exitErr.ExitCode() != 7 {
		t.Fatalf("supervisor wait error = %v, want exit code 7", waitErr)
	}
	manifest.ResultIdentity = anchor.resultIdentity
	if manifest.ResultIdentity == "" {
		t.Fatal("supervisor did not record result identity")
	}
	seal, err := readRunResultSeal(runDirHandle)
	if err != nil {
		t.Fatalf("read supervisor seal: %v", err)
	}
	if seal == nil || seal.ExitCode != 7 {
		t.Fatalf("supervisor seal = %+v, want persisted exit code 7", seal)
	}
	refreshed, changed, err := RefreshRunManifest(manifest, time.Now().UTC())
	if err != nil {
		t.Fatalf("refresh failed executor result: %v", err)
	}
	if !changed || refreshed.Status != "exited" || refreshed.ExitCode != 7 || refreshed.ResultSHA256 != "" {
		t.Fatalf("failed executor refresh = %+v changed=%v, want exited with exit code 7 and no digest", refreshed, changed)
	}
	if result, err := ReadRunResult(refreshed); err == nil || !strings.Contains(err.Error(), "unsuccessful executor") {
		t.Fatalf("failed executor result read = %q err %v, want refusal", result, err)
	}
}

func TestRefreshRunManifestRecordsIdentityAndRejectsSameBytesReplacement(t *testing.T) {
	stateRoot := physicalTempDir(t)
	start, err := BuildRunStartReport(RunStartInput{
		Repo:      RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1071,
		RunID:     "identity-refresh-run",
		StateRoot: stateRoot,
		WorkDir:   physicalTempDir(t),
		Apply:     true,
		Exec:      true,
		PID:       999999,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(start.Manifest.ResultPath, []byte("same verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	refreshed, _, err := RefreshRunManifest(start.Manifest, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if refreshed.Status != "completed" || refreshed.ResultIdentity == "" || refreshed.ResultSHA256 == "" {
		t.Fatalf("completed refresh missing identity/digest: %+v", refreshed)
	}
	oldFile, err := os.Open(start.Manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	defer oldFile.Close()
	replacement := filepath.Join(physicalTempDir(t), "replacement.md")
	if err := os.WriteFile(replacement, []byte("same verdict\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, start.Manifest.ResultPath); err != nil {
		t.Fatal(err)
	}
	if result, err := ReadRunResult(refreshed); err == nil || !strings.Contains(err.Error(), "identity changed") {
		t.Fatalf("same-bytes replacement result = %q err %v, want identity refusal", result, err)
	}
}
