package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/StatPan/gira/internal/gira"
	"github.com/StatPan/gira/pkg/runbinding"
)

func TestStartRunProcessUpdatesManifestAfterExitWithoutStatusCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fake codex executable")
	}
	if gira.RunProcessIdentity(os.Getpid()) == "" {
		t.Skip("process identity capture is not available on this platform")
	}
	for _, tc := range []struct {
		name        string
		role        string
		wantStatus  string
		symlinkRuns bool
	}{
		{name: "implementer completed", role: "", wantStatus: "completed"},
		{name: "reviewer zero tool not reviewed", role: "reviewer", wantStatus: gira.RunStatusNotReviewed},
		{name: "symlinked runs directory completed", role: "", wantStatus: "completed", symlinkRuns: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeBin := t.TempDir()
			script := `#!/bin/sh
exec 3>&-
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-o" ]; then out="$arg"; fi
  prev="$arg"
done
sleep 0.2
printf 'done\n' > "$out"
exit 0
`
			if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
			stateRoot := t.TempDir()
			var physicalRuns string
			if tc.symlinkRuns {
				physicalRuns = filepath.Join(t.TempDir(), "reviews")
				if err := os.MkdirAll(physicalRuns, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(physicalRuns, filepath.Join(stateRoot, "runs")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			}
			start, err := gira.BuildRunStartReport(gira.RunStartInput{
				Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
				Ticket:    1082,
				Role:      tc.role,
				RunID:     "watch-process-exit-" + tc.wantStatus,
				StateRoot: stateRoot,
				WorkDir:   t.TempDir(),
				Apply:     true,
			})
			if err != nil {
				t.Fatal(err)
			}
			manifest := start.Manifest
			if err := os.WriteFile(manifest.PromptPath, []byte("{}\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			pid, err := startRunProcessImpl(manifest, func(pid int, started gira.RunManifest) error {
				started.Status = "running"
				started.PID = pid
				started.ResultSealRequired = gira.HasVerifiedRunStorage(started)
				started.FillStoredResultIdentity()
				return gira.WriteRunManifest(started)
			}, io.Discard)
			if err != nil {
				t.Fatalf("startRunProcessImpl returned error: %v", err)
			}
			if pid <= 0 {
				t.Fatalf("started pid = %d, want positive", pid)
			}
			deadline := time.Now().Add(4 * time.Second)
			var persisted gira.RunManifest
			for {
				data, readErr := os.ReadFile(manifest.ManifestPath)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if err := json.Unmarshal(data, &persisted); err != nil {
					t.Fatal(err)
				}
				if persisted.Status != "running" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("watcher did not update run status without a status command: %+v", persisted)
				}
				time.Sleep(25 * time.Millisecond)
			}
			if persisted.Status != tc.wantStatus {
				t.Fatalf("watched status = %q, want %q", persisted.Status, tc.wantStatus)
			}
			if persisted.FinishedAt == "" || persisted.ResultSHA256 == "" {
				t.Fatalf("watched manifest missing completion metadata: %+v", persisted)
			}
			if tc.symlinkRuns {
				expectedPhysicalRuns, err := runbinding.ResolveTargetPath(physicalRuns)
				if err != nil {
					t.Fatal(err)
				}
				prefix := expectedPhysicalRuns + string(os.PathSeparator)
				if !strings.HasPrefix(persisted.ManifestPath, prefix) || !strings.HasPrefix(persisted.ResultPath, prefix) {
					t.Fatalf("symlinked run paths were not rebound to the physical launch directory: manifest=%q result=%q", persisted.ManifestPath, persisted.ResultPath)
				}
				foundResultArg := false
				for _, arg := range persisted.Command {
					if arg == persisted.ResultPath {
						foundResultArg = true
					}
				}
				if !foundResultArg {
					t.Fatalf("executor command did not target the bound physical result path: %+v", persisted.Command)
				}
			}
		})
	}
}

func TestStartRunProcessPinsOrdinaryResultAgainstRunDirectoryReplacement(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fake codex executable")
	}
	if !gira.VerifiedExecutorSupported() {
		t.Skip("ordinary result descriptor binding requires /proc fd path support")
	}
	if gira.RunProcessIdentity(os.Getpid()) == "" {
		t.Skip("process identity capture is not available on this platform")
	}
	fakeBin := t.TempDir()
	trigger := filepath.Join(t.TempDir(), "trigger")
	done := filepath.Join(t.TempDir(), "done")
	script := `#!/bin/sh
exec 3>&-
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-o" ]; then out="$arg"; fi
  prev="$arg"
done
while [ ! -f "$GIRA_TEST_TRIGGER" ]; do sleep 0.02; done
printf 'bound result\n' > "$out"
printf 'done\n' > "$GIRA_TEST_DONE"
exit 0
`
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIRA_TEST_TRIGGER", trigger)
	t.Setenv("GIRA_TEST_DONE", done)
	t.Cleanup(func() {
		_ = os.WriteFile(trigger, []byte("release\n"), 0o600)
	})
	stateRoot := t.TempDir()
	start, err := gira.BuildRunStartReport(gira.RunStartInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "",
		RunID:     "watch-pinned-result",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if err := os.WriteFile(manifest.PromptPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var published gira.RunManifest
	_, err = startRunProcessImpl(manifest, func(pid int, started gira.RunManifest) error {
		started.Status = "running"
		started.PID = pid
		started.ResultSealRequired = gira.HasVerifiedRunStorage(started)
		started.FillStoredResultIdentity()
		published = started
		return gira.WriteRunManifest(started)
	}, io.Discard)
	if err != nil {
		t.Fatalf("startRunProcessImpl returned error: %v", err)
	}
	physicalRunDir := filepath.Dir(published.ManifestPath)
	movedRunDir := physicalRunDir + "-moved"
	if err := os.Rename(physicalRunDir, movedRunDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(physicalRunDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trigger, []byte("release\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		if data, readErr := os.ReadFile(done); readErr == nil && string(data) == "done\n" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("ordinary executor did not finish after release")
		}
		time.Sleep(20 * time.Millisecond)
	}
	var result []byte
	for {
		data, readErr := os.ReadFile(filepath.Join(movedRunDir, "result.md"))
		if readErr == nil && string(data) == "bound result\n" {
			result = data
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("original run directory did not receive supervisor-transferred result: data=%q err=%v", data, readErr)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := os.Stat(filepath.Join(physicalRunDir, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("replacement run directory received executor result: stat err=%v", err)
	}
	if string(result) != "bound result\n" {
		t.Fatalf("original run directory result = %q, want pinned executor result", result)
	}
}

func TestStartRunProcessAllowsExternalCompletionAfterNoOutputExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fake codex executable")
	}
	if gira.RunProcessIdentity(os.Getpid()) == "" {
		t.Skip("process identity capture is not available on this platform")
	}
	fakeBin := t.TempDir()
	script := "#!/bin/sh\nexec 3>&-\nexit 0\n"
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	stateRoot := t.TempDir()
	start, err := gira.BuildRunStartReport(gira.RunStartInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "",
		RunID:     "watch-external-complete",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if err := os.WriteFile(manifest.PromptPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startRunProcessImpl(manifest, func(pid int, started gira.RunManifest) error {
		started.Status = "running"
		started.PID = pid
		started.ResultSealRequired = gira.HasVerifiedRunStorage(started)
		started.FillStoredResultIdentity()
		return gira.WriteRunManifest(started)
	}, io.Discard); err != nil {
		t.Fatalf("startRunProcessImpl returned error: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	var persisted gira.RunManifest
	for {
		data, readErr := os.ReadFile(manifest.ManifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := json.Unmarshal(data, &persisted); err != nil {
			t.Fatal(err)
		}
		if persisted.Status != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watcher did not update no-output run after exit: %+v", persisted)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if persisted.Status != "exited" {
		t.Fatalf("no-output status = %q, want exited", persisted.Status)
	}
	if _, err := os.Stat(persisted.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("empty ordinary result reservation was left behind: stat err=%v", err)
	}
	completed, err := gira.BuildRunCompleteReport(gira.RunCompleteInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("external run completion after no-output exit failed: %v", err)
	}
	if completed.StatusAfter != "completed" {
		t.Fatalf("external completion status = %q, want completed", completed.StatusAfter)
	}
}

func TestStartRunProcessPublishesExecutorPIDAndRecoversAfterTermination(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fake codex executable")
	}
	if gira.RunProcessIdentity(os.Getpid()) == "" {
		t.Skip("process identity capture is not available on this platform")
	}
	fakeBin := t.TempDir()
	ready := filepath.Join(t.TempDir(), "ready")
	script := `#!/bin/sh
exec 3>&-
echo $$ > "$GIRA_TEST_READY"
while :; do sleep 0.05; done
`
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIRA_TEST_READY", ready)
	stateRoot := t.TempDir()
	start, err := gira.BuildRunStartReport(gira.RunStartInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "",
		RunID:     "watch-executor-pid",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if err := os.WriteFile(manifest.PromptPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	pid, err := startRunProcessImpl(manifest, func(pid int, started gira.RunManifest) error {
		started.Status = "running"
		started.PID = pid
		started.ResultSealRequired = gira.HasVerifiedRunStorage(started)
		started.FillStoredResultIdentity()
		return gira.WriteRunManifest(started)
	}, io.Discard)
	if err != nil {
		t.Fatalf("startRunProcessImpl returned error: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	var shellPID int
	for {
		data, readErr := os.ReadFile(ready)
		if readErr == nil && strings.TrimSpace(string(data)) != "" {
			parsed, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if parseErr != nil {
				t.Fatalf("parse executor shell pid: %v", parseErr)
			}
			shellPID = parsed
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("executor shell did not report its pid")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if shellPID != pid {
		if other, findErr := os.FindProcess(shellPID); findErr == nil {
			_ = other.Kill()
		}
		t.Fatalf("published pid %d does not match executing executor pid %d", pid, shellPID)
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatalf("terminate published executor pid: %v", err)
	}
	deadline = time.Now().Add(5 * time.Second)
	var persisted gira.RunManifest
	for {
		data, readErr := os.ReadFile(manifest.ManifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := json.Unmarshal(data, &persisted); err != nil {
			t.Fatal(err)
		}
		if persisted.Status != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watcher did not record terminated executor exit: %+v", persisted)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if persisted.Status != "exited" {
		t.Fatalf("terminated executor status = %q, want exited", persisted.Status)
	}
	if _, err := os.Stat(persisted.ResultPath); !os.IsNotExist(err) {
		t.Fatalf("terminated executor left empty result reservation behind: stat err=%v", err)
	}
	completed, err := gira.BuildRunCompleteReport(gira.RunCompleteInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		RunID:     manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("external result after termination\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("external completion after termination failed: %v", err)
	}
	if completed.StatusAfter != "completed" {
		t.Fatalf("external completion status after termination = %q, want completed", completed.StatusAfter)
	}
}

func TestStartRunProcessPreservesOrdinaryNonzeroExitCompletion(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fake codex executable")
	}
	if gira.RunProcessIdentity(os.Getpid()) == "" {
		t.Skip("process identity capture is not available on this platform")
	}
	fakeBin := t.TempDir()
	script := `#!/bin/sh
exec 3>&-
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-o" ]; then out="$arg"; fi
  prev="$arg"
done
printf 'ordinary result\n' > "$out"
exit 7
`
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	stateRoot := t.TempDir()
	start, err := gira.BuildRunStartReport(gira.RunStartInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "",
		RunID:     "watch-nonzero-result",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if err := os.WriteFile(manifest.PromptPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startRunProcessImpl(manifest, func(pid int, started gira.RunManifest) error {
		started.Status = "running"
		started.PID = pid
		started.ResultSealRequired = gira.HasVerifiedRunStorage(started)
		started.FillStoredResultIdentity()
		return gira.WriteRunManifest(started)
	}, io.Discard); err != nil {
		t.Fatalf("startRunProcessImpl returned error: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var persisted gira.RunManifest
	for {
		data, readErr := os.ReadFile(manifest.ManifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := json.Unmarshal(data, &persisted); err != nil {
			t.Fatal(err)
		}
		if persisted.Status != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watcher did not refresh nonzero ordinary exit: %+v", persisted)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if persisted.Status != "completed" || persisted.ResultSHA256 == "" {
		t.Fatalf("ordinary nonzero exit with output status = %q digest=%q, want completed", persisted.Status, persisted.ResultSHA256)
	}
}

func TestStartRunProcessPreservesWhitespaceOnlyOrdinaryResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fake codex executable")
	}
	if gira.RunProcessIdentity(os.Getpid()) == "" {
		t.Skip("process identity capture is not available on this platform")
	}
	fakeBin := t.TempDir()
	script := `#!/bin/sh
exec 3>&-
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-o" ]; then out="$arg"; fi
  prev="$arg"
done
printf '\n' > "$out"
exit 0
`
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	stateRoot := t.TempDir()
	start, err := gira.BuildRunStartReport(gira.RunStartInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "",
		RunID:     "watch-whitespace-result",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if err := os.WriteFile(manifest.PromptPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startRunProcessImpl(manifest, func(pid int, started gira.RunManifest) error {
		started.Status = "running"
		started.PID = pid
		started.ResultSealRequired = gira.HasVerifiedRunStorage(started)
		started.FillStoredResultIdentity()
		return gira.WriteRunManifest(started)
	}, io.Discard); err != nil {
		t.Fatalf("startRunProcessImpl returned error: %v", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var persisted gira.RunManifest
	for {
		data, readErr := os.ReadFile(manifest.ManifestPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := json.Unmarshal(data, &persisted); err != nil {
			t.Fatal(err)
		}
		if persisted.Status != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watcher did not refresh whitespace-only ordinary exit: %+v", persisted)
		}
		time.Sleep(25 * time.Millisecond)
	}
	if persisted.Status != "exited" {
		t.Fatalf("whitespace-only ordinary result status = %q, want exited", persisted.Status)
	}
	result, err := os.ReadFile(persisted.ResultPath)
	if err != nil || string(result) != "\n" {
		t.Fatalf("whitespace-only ordinary result was not preserved: %q err=%v", result, err)
	}
}

func TestStartRunProcessRecordsWatcherRefreshFailureInStderrLog(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test uses a shell fake codex executable")
	}
	if gira.RunProcessIdentity(os.Getpid()) == "" {
		t.Skip("process identity capture is not available on this platform")
	}
	if !gira.VerifiedExecutorSupported() {
		t.Skip("test relies on descriptor-backed result reservation")
	}
	fakeBin := t.TempDir()
	trigger := filepath.Join(t.TempDir(), "trigger")
	script := `#!/bin/sh
exec 3>&-
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-o" ]; then out="$arg"; fi
  prev="$arg"
done
while [ ! -f "$GIRA_TEST_TRIGGER" ]; do sleep 0.02; done
printf 'bound result\n' > "$out"
exit 0
`
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GIRA_TEST_TRIGGER", trigger)
	t.Cleanup(func() { _ = os.WriteFile(trigger, []byte("release\n"), 0o600) })
	stateRoot := t.TempDir()
	start, err := gira.BuildRunStartReport(gira.RunStartInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1082,
		Role:      "",
		RunID:     "watch-refresh-error-log",
		StateRoot: stateRoot,
		WorkDir:   t.TempDir(),
		Apply:     true,
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest := start.Manifest
	if err := os.WriteFile(manifest.PromptPath, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var published gira.RunManifest
	if _, err := startRunProcessImpl(manifest, func(pid int, started gira.RunManifest) error {
		started.Status = "running"
		started.PID = pid
		started.ResultSealRequired = gira.HasVerifiedRunStorage(started)
		started.FillStoredResultIdentity()
		published = started
		return gira.WriteRunManifest(started)
	}, io.Discard); err != nil {
		t.Fatalf("startRunProcessImpl returned error: %v", err)
	}
	guard, err := os.Open(published.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	defer guard.Close()
	if err := os.Remove(published.ResultPath); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(published.ResultPath, []byte("replacement\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trigger, []byte("release\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, readErr := os.ReadFile(published.StderrLogPath)
		if readErr == nil && strings.Contains(string(data), "gira run exit watcher:") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watcher refresh failure was not recorded in stderr log: %q err=%v", string(data), readErr)
		}
		time.Sleep(25 * time.Millisecond)
	}
	data, err := os.ReadFile(published.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted gira.RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "running" || persisted.ResultSHA256 != "" {
		t.Fatalf("watcher finalized a replaced result before logging failure: %+v", persisted)
	}
	result, err := os.ReadFile(published.ResultPath)
	if err != nil || string(result) != "replacement\n" {
		t.Fatalf("replacement result changed after watcher refusal: %q err=%v", result, err)
	}
}
