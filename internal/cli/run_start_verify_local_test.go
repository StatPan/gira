package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/StatPan/gira/internal/gira"
	"github.com/StatPan/gira/pkg/runbinding"
)

func verifyLocalGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
	)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func newVerifyLocalRepo(t *testing.T) (workDir string, stateRoot string) {
	t.Helper()
	workDir = t.TempDir()
	stateRoot = t.TempDir()
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# reviewed policy\n"), 0o600); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatalf("write tracked file: %v", err)
	}
	verifyLocalGit(t, workDir, "init", "-b", "main")
	verifyLocalGit(t, workDir, "add", "AGENTS.md", "tracked.txt")
	verifyLocalGit(t, workDir, "commit", "-m", "initial")
	return workDir, stateRoot
}

func previewVerifyLocal(t *testing.T, stateRoot, workDir string, extra ...string) (string, gira.RunStartReport) {
	t.Helper()
	args := []string{"--verify-local"}
	args = append(args, extra...)
	return makeRunStartPreview(t, stateRoot, workDir, args...)
}

func applyVerifyLocal(t *testing.T, stateRoot, workDir, previewPath string, extra ...string) (int, string, string) {
	t.Helper()
	args := []string{"run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec", "--json"}
	args = append(args, extra...)
	return runStartPreviewTest(t, args...)
}

func assertNoRunState(t *testing.T, stateRoot string, execCalls []gira.RunManifest) {
	t.Helper()
	if len(execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(execCalls))
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("refusal created run state under %s: stat err=%v", stateRoot, err)
	}
}

func TestRunStartVerifyLocalMatchExecutes(t *testing.T) {
	binding := previewBinding()
	execCalls := installRunStartPreviewStubs(t, binding)
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("verified preview missing local_binding: %+v", preview)
	}
	if preview.LocalBinding.SchemaVersion != runbinding.SchemaVersion || preview.LocalBinding.WorkDirHeadSHA == "" {
		t.Fatalf("preview local_binding = %+v", preview.LocalBinding)
	}
	if _, err := os.Stat(filepath.Join(stateRoot, "runs")); !os.IsNotExist(err) {
		t.Fatalf("verified dry-run created run state, stat err=%v", err)
	}

	code, out, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code != 0 {
		t.Fatalf("verified apply exit=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(*execCalls))
	}
	var applied gira.RunStartReport
	if err := json.Unmarshal([]byte(out), &applied); err != nil {
		t.Fatalf("decode apply: %v\n%s", err, out)
	}
	if applied.LocalBinding == nil || applied.LocalBinding.WorkDirHeadSHA != preview.LocalBinding.WorkDirHeadSHA {
		t.Fatalf("applied local_binding = %+v", applied.LocalBinding)
	}
	if _, err := os.Stat(applied.Manifest.ManifestPath); err != nil {
		t.Fatalf("manifest not written: %v", err)
	}
	if _, err := os.Stat(applied.Manifest.PromptPath); err != nil {
		t.Fatalf("prompt not written: %v", err)
	}
}

func TestRunStartVerifyLocalMismatchesRefuseWithoutWriteOrExec(t *testing.T) {
	cases := []struct {
		name         string
		mutate       func(t *testing.T, workDir, stateRoot, previewPath string) (applyStateRoot, applyWorkDir string)
		wantMismatch string
		extraApply   func(t *testing.T) []string
	}{
		{
			name: "local head",
			mutate: func(t *testing.T, workDir, stateRoot, previewPath string) (string, string) {
				verifyLocalGit(t, workDir, "commit", "--allow-empty", "-m", "advance")
				return stateRoot, workDir
			},
			wantMismatch: "workdir_head_sha preview=",
		},
		{
			name: "agents content",
			mutate: func(t *testing.T, workDir, stateRoot, previewPath string) (string, string) {
				if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# changed policy\n"), 0o600); err != nil {
					t.Fatalf("change AGENTS.md: %v", err)
				}
				return stateRoot, workDir
			},
			wantMismatch: "instruction_files[workdir:AGENTS.md].sha256 preview=",
		},
		{
			name: "agents removed",
			mutate: func(t *testing.T, workDir, stateRoot, previewPath string) (string, string) {
				if err := os.Remove(filepath.Join(workDir, "AGENTS.md")); err != nil {
					t.Fatalf("remove AGENTS.md: %v", err)
				}
				return stateRoot, workDir
			},
			wantMismatch: "instruction_files[workdir:AGENTS.md].exists preview=true current=false",
		},
		{
			name: "tracked change",
			mutate: func(t *testing.T, workDir, stateRoot, previewPath string) (string, string) {
				if err := os.WriteFile(filepath.Join(workDir, "tracked.txt"), []byte("two\n"), 0o600); err != nil {
					t.Fatalf("change tracked file: %v", err)
				}
				return stateRoot, workDir
			},
			wantMismatch: "workdir_diff_sha256 preview=",
		},
		{
			name: "state root argument",
			mutate: func(t *testing.T, workDir, stateRoot, previewPath string) (string, string) {
				return t.TempDir(), workDir
			},
			wantMismatch: "state_root preview=",
		},
		{
			name: "runs symlink",
			mutate: func(t *testing.T, workDir, stateRoot, previewPath string) (string, string) {
				callerDir := t.TempDir()
				if err := os.Symlink(callerDir, filepath.Join(stateRoot, "runs")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
				return stateRoot, workDir
			},
			wantMismatch: "runs_dir preview=",
		},
		{
			name: "prompt context",
			mutate: func(t *testing.T, workDir, stateRoot, previewPath string) (string, string) {
				return stateRoot, workDir
			},
			wantMismatch: "prompt_sha256 preview=",
			extraApply:   func(t *testing.T) []string { return []string{"--context", "second"} },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binding := previewBinding()
			execCalls := installRunStartPreviewStubs(t, binding)
			workDir, stateRoot := newVerifyLocalRepo(t)
			extraPreview := []string{}
			if tc.name == "prompt context" {
				base := newTicketHandoffReport
				newTicketHandoffReport = func(input gira.TicketHandoffInput) (gira.TicketHandoffReport, error) {
					report, err := base(input)
					if err != nil {
						return report, err
					}
					report.Title = "context:" + strings.Join(input.ContextNotes, ",")
					return report, nil
				}
				extraPreview = []string{"--context", "first"}
			}
			previewPath, _ := previewVerifyLocal(t, stateRoot, workDir, extraPreview...)
			applyStateRoot, applyWorkDir := tc.mutate(t, workDir, stateRoot, previewPath)
			extra := []string{"--verify-local"}
			if tc.extraApply != nil {
				extra = append(extra, tc.extraApply(t)...)
			}
			code, stdout, stderr := applyVerifyLocal(t, applyStateRoot, applyWorkDir, previewPath, extra...)
			if code == 0 {
				t.Fatalf("mismatched apply succeeded: stdout=%s", stdout)
			}
			if !strings.Contains(stderr, "run start local binding mismatch") || !strings.Contains(stderr, tc.wantMismatch) {
				t.Fatalf("stderr missing %q: %s", tc.wantMismatch, stderr)
			}
			if tc.name == "runs symlink" {
				if len(*execCalls) != 0 {
					t.Fatalf("exec calls = %d, want 0", len(*execCalls))
				}
				target, err := os.Readlink(filepath.Join(stateRoot, "runs"))
				if err != nil {
					t.Fatalf("runs symlink missing: %v", err)
				}
				entries, err := os.ReadDir(target)
				if err != nil {
					t.Fatalf("read caller runs target: %v", err)
				}
				if len(entries) != 0 {
					t.Fatalf("refusal wrote into caller runs target: %+v", entries)
				}
			} else {
				assertNoRunState(t, stateRoot, *execCalls)
			}
			if applyStateRoot != stateRoot {
				if _, err := os.Stat(filepath.Join(applyStateRoot, "runs")); !os.IsNotExist(err) {
					t.Fatalf("refusal created run state under alternate root: stat err=%v", err)
				}
			}
		})
	}
}

func TestRunStartVerifyLocalStateRootSymlinkRetargetRefuses(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, _ := newVerifyLocalRepo(t)
	dirA := t.TempDir()
	dirB := t.TempDir()
	linkParent := t.TempDir()
	stateLink := filepath.Join(linkParent, "state")
	if err := os.Symlink(dirA, stateLink); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	previewPath, preview := previewVerifyLocal(t, stateLink, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("preview missing local_binding")
	}
	if err := os.Remove(stateLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dirB, stateLink); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := applyVerifyLocal(t, stateLink, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("retargeted state-root symlink succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "state_root preview=") || !strings.Contains(stderr, "runs_dir preview=") {
		t.Fatalf("stderr missing state-root mismatch: %s", stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	for _, dir := range []string{dirA, dirB} {
		if _, err := os.Stat(filepath.Join(dir, "runs")); !os.IsNotExist(err) {
			t.Fatalf("refusal created runs under %s: stat err=%v", dir, err)
		}
	}
}

func TestRunStartVerifyLocalAppliesBindingWithoutFlag(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, _ := previewVerifyLocal(t, stateRoot, workDir)
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# changed policy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath)
	if code == 0 {
		t.Fatalf("preview local_binding must be enforced without the flag: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "run start local binding mismatch") || !strings.Contains(stderr, "instruction_files[workdir:AGENTS.md].sha256 preview=") {
		t.Fatalf("stderr missing local binding mismatch: %s", stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)
}

func TestRunStartVerifyLocalUsageAndPreviewErrors(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)

	code, _, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--verify-local", "--apply", "--exec")
	if code != 2 || !strings.Contains(stderr, "--verify-local on --apply requires --from-preview") {
		t.Fatalf("apply verify-local without preview: code=%d stderr=%s", code, stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)

	unverifiedPath, unverified := makeRunStartPreview(t, stateRoot, workDir)
	if unverified.LocalBinding != nil {
		t.Fatalf("preview without --verify-local gained local_binding: %+v", unverified.LocalBinding)
	}
	code, _, stderr = applyVerifyLocal(t, stateRoot, workDir, unverifiedPath, "--verify-local")
	if code == 0 || !strings.Contains(stderr, "preview has no local_binding") {
		t.Fatalf("verify-local with unbound preview: code=%d stderr=%s", code, stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)

	verifiedPath, verified := previewVerifyLocal(t, stateRoot, workDir)
	if verified.LocalBinding == nil {
		t.Fatalf("verified preview missing local_binding")
	}
	bytes, err := os.ReadFile(verifiedPath)
	if err != nil {
		t.Fatal(err)
	}
	var tampered gira.RunStartReport
	if err := json.Unmarshal(bytes, &tampered); err != nil {
		t.Fatal(err)
	}
	tampered.LocalBinding.SchemaVersion = "other/v1"
	encoded, err := json.Marshal(tampered)
	if err != nil {
		t.Fatal(err)
	}
	code, _, stderr = applyVerifyLocal(t, stateRoot, workDir, writeRunStartPreviewFile(t, string(encoded)), "--verify-local")
	if code == 0 || !strings.Contains(stderr, "preview local_binding is invalid") {
		t.Fatalf("tampered local binding: code=%d stderr=%s", code, stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)
}

func TestRunStartVerifyLocalRequiresGitWorkdir(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	stateRoot := t.TempDir()
	workDir := t.TempDir()
	code, stdout, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--verify-local", "--dry-run", "--json")
	if code == 0 || strings.TrimSpace(stdout) != "" {
		t.Fatalf("non-git workdir verify-local dry-run: code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "capture local binding") || !strings.Contains(stderr, "resolve workdir git HEAD") {
		t.Fatalf("stderr missing git HEAD failure: %s", stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)
}

func TestRunStartVerifyLocalRunsAfterFinalLookup(t *testing.T) {
	cases := []struct {
		name         string
		wantMismatch string
		mutate       func(t *testing.T, workDir, stateRoot string)
		linkState    bool
	}{
		{
			name:         "agents changed while handoff is pending",
			wantMismatch: "instruction_files[workdir:AGENTS.md].sha256 preview=",
			mutate: func(t *testing.T, workDir, stateRoot string) {
				if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# changed during lookup\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:         "runs symlink changed while handoff is pending",
			wantMismatch: "runs_dir preview=",
			mutate: func(t *testing.T, workDir, stateRoot string) {
				if err := os.Symlink(t.TempDir(), filepath.Join(stateRoot, "runs")); err != nil {
					t.Skipf("symlink unavailable: %v", err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			binding := previewBinding()
			execCalls := installRunStartPreviewStubs(t, binding)
			workDir, stateRoot := newVerifyLocalRepo(t)
			previewPath, _ := previewVerifyLocal(t, stateRoot, workDir)

			base := newTicketHandoffReport
			started := make(chan struct{})
			release := make(chan struct{})
			newTicketHandoffReport = func(input gira.TicketHandoffInput) (gira.TicketHandoffReport, error) {
				close(started)
				<-release
				return base(input)
			}
			type result struct {
				code   int
				stdout string
				stderr string
			}
			done := make(chan result, 1)
			go func() {
				code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
				done <- result{code: code, stdout: stdout, stderr: stderr}
			}()
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("handoff lookup did not start")
			}
			tc.mutate(t, workDir, stateRoot)
			close(release)
			got := <-done
			if got.code == 0 {
				t.Fatalf("mutation before final lookup finished succeeded: stdout=%s", got.stdout)
			}
			if !strings.Contains(got.stderr, "run start local binding mismatch") || !strings.Contains(got.stderr, tc.wantMismatch) {
				t.Fatalf("stderr missing %q: %s", tc.wantMismatch, got.stderr)
			}
			if tc.name == "runs symlink changed while handoff is pending" {
				if len(*execCalls) != 0 {
					t.Fatalf("exec calls = %d, want 0", len(*execCalls))
				}
				target, err := os.Readlink(filepath.Join(stateRoot, "runs"))
				if err != nil {
					t.Fatalf("runs symlink missing: %v", err)
				}
				entries, err := os.ReadDir(target)
				if err != nil {
					t.Fatalf("read caller runs target: %v", err)
				}
				if len(entries) != 0 {
					t.Fatalf("refusal wrote into caller runs target: %+v", entries)
				}
			} else {
				assertNoRunState(t, stateRoot, *execCalls)
			}
		})
	}
}
