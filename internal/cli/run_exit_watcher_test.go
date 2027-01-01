package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/StatPan/gira/internal/gira"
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
				prefix := physicalRuns + string(os.PathSeparator)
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
