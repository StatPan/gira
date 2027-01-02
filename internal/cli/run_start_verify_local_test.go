package cli

import (
	"encoding/json"
	"fmt"
	"io"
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
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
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

func TestRunStartVerifyLocalCreatesMissingPhysicalStateRoot(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, _ := newVerifyLocalRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "missing-state")
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("preview missing local_binding")
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code != 0 {
		t.Fatalf("verified apply could not create missing state root: code=%d stderr=%s", code, stderr)
	}
	if len(*execCalls) != 1 {
		t.Fatalf("exec calls = %d, want 1", len(*execCalls))
	}
	var applied gira.RunStartReport
	if err := json.Unmarshal([]byte(stdout), &applied); err != nil {
		t.Fatalf("decode apply: %v\n%s", err, stdout)
	}
	if applied.LocalBinding == nil {
		t.Fatalf("applied report missing local_binding")
	}
	for _, dir := range []string{applied.LocalBinding.StateRoot, applied.LocalBinding.RunsDir} {
		info, err := os.Lstat(dir)
		if err != nil {
			t.Fatalf("lstat %s: %v", dir, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			t.Fatalf("%s is not a physical directory: %v", dir, info.Mode())
		}
	}
	if _, err := os.Stat(applied.Manifest.ManifestPath); err != nil {
		t.Fatalf("manifest not written under created state root: %v", err)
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

func TestRunStartVerifyLocalMissingExecutorRefusesBeforeWrite(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, _ := previewVerifyLocal(t, stateRoot, workDir)
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	binDir := t.TempDir()
	if err := os.Symlink(gitPath, filepath.Join(binDir, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("missing executor apply succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "verify local executor") || !strings.Contains(stderr, "nothing was written or executed") {
		t.Fatalf("stderr missing executor preflight refusal: %s", stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)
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

func TestRunStartVerifyLocalStateRootPhysicalSymlinkDotDot(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, _ := newVerifyLocalRepo(t)
	base := t.TempDir()
	reviewSub := filepath.Join(base, "review", "sub")
	otherSub := filepath.Join(base, "other", "sub")
	for _, dir := range []string{reviewSub, otherSub} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(reviewSub, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	stateArg := link + "/.."
	reviewParent, err := runbinding.ResolveExistingDir(filepath.Join(base, "review"))
	if err != nil {
		t.Fatal(err)
	}
	previewPath, preview := previewVerifyLocal(t, stateArg, workDir)
	if preview.LocalBinding == nil || preview.LocalBinding.StateRoot != reviewParent || preview.LocalBinding.RunsDir != filepath.Join(reviewParent, "runs") {
		t.Fatalf("preview local_binding = %+v, want physical state root %q", preview.LocalBinding, reviewParent)
	}
	if !strings.HasPrefix(preview.Manifest.ManifestPath, reviewParent+string(os.PathSeparator)) {
		t.Fatalf("preview manifest path %q is not under physical state root %q", preview.Manifest.ManifestPath, reviewParent)
	}
	if _, err := os.Stat(filepath.Join(reviewParent, "runs")); !os.IsNotExist(err) {
		t.Fatalf("verified preview created runs state: stat err=%v", err)
	}

	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(otherSub, link); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := applyVerifyLocal(t, stateArg, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("retargeted state-root physical parent succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "state_root preview=") || !strings.Contains(stderr, "runs_dir preview=") {
		t.Fatalf("stderr missing state-root mismatch: %s", stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	for _, parent := range []string{filepath.Join(base, "review"), filepath.Join(base, "other")} {
		if _, err := os.Stat(filepath.Join(parent, "runs")); !os.IsNotExist(err) {
			t.Fatalf("refusal created runs under %s: stat err=%v", parent, err)
		}
	}

	missingDotDotState := base + string(os.PathSeparator) + "missing" + string(os.PathSeparator) + ".."
	code, stdout, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", missingDotDotState, "--workdir", workDir, "--verify-local", "--dry-run", "--json")
	if code == 0 || strings.TrimSpace(stdout) != "" {
		t.Fatalf("missing/.. state root preview: code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "contains .. after a missing component") {
		t.Fatalf("stderr missing missing-dotdot failure: %s", stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
}

func TestRunStartVerifyLocalTildeStateRootPhysicalSymlinkDotDot(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, _ := newVerifyLocalRepo(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	reviewSub := filepath.Join(home, "review", "sub")
	otherSub := filepath.Join(home, "other", "sub")
	for _, dir := range []string{reviewSub, otherSub} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(home, "link")
	if err := os.Symlink(reviewSub, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	stateArg := "~/link/.."
	reviewParent, err := runbinding.ResolveExistingDir(filepath.Join(home, "review"))
	if err != nil {
		t.Fatal(err)
	}
	previewPath, preview := previewVerifyLocal(t, stateArg, workDir)
	if preview.LocalBinding == nil || preview.LocalBinding.StateRoot != reviewParent || preview.LocalBinding.RunsDir != filepath.Join(reviewParent, "runs") {
		t.Fatalf("tilde preview local_binding = %+v, want physical state root %q", preview.LocalBinding, reviewParent)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(otherSub, link); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := applyVerifyLocal(t, stateArg, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("retargeted tilde state-root path succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "state_root preview=") || !strings.Contains(stderr, "runs_dir preview=") {
		t.Fatalf("stderr missing tilde state-root mismatch: %s", stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	for _, parent := range []string{filepath.Join(home, "review"), filepath.Join(home, "other")} {
		if _, err := os.Stat(filepath.Join(parent, "runs")); !os.IsNotExist(err) {
			t.Fatalf("refusal created runs under %s: stat err=%v", parent, err)
		}
	}
	code, stdout, stderr = runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", "~/missing/..", "--workdir", workDir, "--verify-local", "--dry-run", "--json")
	if code == 0 || strings.TrimSpace(stdout) != "" || !strings.Contains(stderr, "contains .. after a missing component") {
		t.Fatalf("tilde missing/.. preview: code=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
}

func TestRunStartVerifyLocalAssumeUnchangedFailsClosed(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, _ := previewVerifyLocal(t, stateRoot, workDir)
	verifyLocalGit(t, workDir, "update-index", "--assume-unchanged", "tracked.txt")
	if err := os.WriteFile(filepath.Join(workDir, "tracked.txt"), []byte("hidden edit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("assume-unchanged tracked edit succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "verify local binding") || !strings.Contains(stderr, "assume-unchanged") {
		t.Fatalf("stderr missing assume-unchanged refusal: %s", stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)
}

func TestRunStartVerifyLocalExistingRunsSymlinkRoundTrip(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)
	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(stateRoot, "runs")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	if preview.LocalBinding == nil {
		t.Fatalf("preview missing local_binding")
	}
	physicalTarget, err := runbinding.ResolveExistingDir(target)
	if err != nil {
		t.Fatal(err)
	}
	if preview.LocalBinding.RunsDir != physicalTarget {
		t.Fatalf("preview runs_dir = %q, want physical symlink target %q", preview.LocalBinding.RunsDir, physicalTarget)
	}
	code, stdout, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--json", "--verify-local")
	if code != 0 {
		t.Fatalf("unchanged runs symlink round-trip failed: code=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(target, preview.Manifest.RunID, "manifest.json")); err != nil {
		t.Fatalf("manifest was not written under the previewed physical runs target: %v", err)
	}
	var applied gira.RunStartReport
	if err := json.Unmarshal([]byte(stdout), &applied); err != nil {
		t.Fatalf("decode apply: %v\n%s", err, stdout)
	}
	if applied.Manifest.RunID != preview.Manifest.RunID || applied.LocalBinding == nil || applied.LocalBinding.RunsDir != physicalTarget {
		t.Fatalf("apply result = %+v", applied)
	}
	completed, err := gira.BuildRunCompleteReport(gira.RunCompleteInput{
		Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:    1069,
		RunID:     preview.Manifest.RunID,
		StateRoot: stateRoot,
		Result:    []byte("review result through unchanged runs symlink\n"),
		Apply:     true,
	})
	if err != nil {
		t.Fatalf("complete verified run through unchanged runs symlink: %v", err)
	}
	wantResultPath := filepath.Join(physicalTarget, preview.Manifest.RunID, "result.md")
	if !completed.Applied || completed.ResultPath != wantResultPath {
		t.Fatalf("complete report = %+v, want result path %q", completed, wantResultPath)
	}
	if _, err := os.Stat(wantResultPath); err != nil {
		t.Fatalf("result was not written under the previewed physical runs target: %v", err)
	}
	if strings.TrimSpace(stdout) == "" {
		t.Fatalf("apply stdout unexpectedly empty")
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
}

func TestRunStartVerifyLocalNestedWorkdirDiffRelative(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	repoDir, stateRoot := newVerifyLocalRepo(t)
	nested := filepath.Join(repoDir, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	verifyLocalGit(t, repoDir, "config", "diff.relative", "true")
	previewPath, _ := previewVerifyLocal(t, stateRoot, nested)
	if err := os.WriteFile(filepath.Join(repoDir, "tracked.txt"), []byte("changed outside nested\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, nested, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("root edit outside nested workdir succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "run start local binding mismatch") || !strings.Contains(stderr, "workdir_diff_sha256 preview=") {
		t.Fatalf("stderr missing tracked diff mismatch: %s", stderr)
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

func TestRunStartVerifyLocalRefusesCompletedRunBeforeLaunchTransition(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	oldHook := beforeRunStartTransitionLock
	t.Cleanup(func() { beforeRunStartTransitionLock = oldHook })
	completed := false
	beforeRunStartTransitionLock = func() {
		if completed {
			return
		}
		completed = true
		if _, err := gira.BuildRunCompleteReport(gira.RunCompleteInput{
			Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
			Ticket:    1069,
			RunID:     preview.Manifest.RunID,
			StateRoot: stateRoot,
			Result:    []byte("completed before launch transition\n"),
			Apply:     true,
		}); err != nil {
			t.Fatalf("complete run before launcher lock: %v", err)
		}
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("launcher executed completed run: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "already completed") {
		t.Fatalf("stderr missing completed-run refusal: %s", stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
	data, err := os.ReadFile(preview.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted gira.RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "completed" || persisted.ResultSHA256 == "" {
		t.Fatalf("persisted manifest was overwritten after completion: %+v", persisted)
	}
	result, err := os.ReadFile(preview.Manifest.ResultPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(result) != "completed before launch transition\n" {
		t.Fatalf("recorded result was overwritten: %q", result)
	}
}

func TestRunStartVerifyLocalExecReportsStoredResultIdentity(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	installRunStartPreviewStubs(t, previewBinding())
	baseStart := startRunProcess
	startRunProcess = func(manifest gira.RunManifest, publish runProcessPublisher, stderr io.Writer) (int, error) {
		prepared, err := gira.PrepareRunExecutor(manifest, manifest.Command)
		if err != nil {
			t.Fatalf("PrepareRunExecutor: %v", err)
		}
		prepared.CloseParent()
		prepared.ReleaseResult()
		_ = prepared.WaitStarted()
		if err := publish(4242, manifest); err != nil {
			return 0, err
		}
		return 4242, nil
	}
	t.Cleanup(func() { startRunProcess = baseStart })
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, _ := previewVerifyLocal(t, stateRoot, workDir)
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code != 0 {
		t.Fatalf("verified apply exit=%d stderr=%s", code, stderr)
	}
	var applied gira.RunStartReport
	if err := json.Unmarshal([]byte(stdout), &applied); err != nil {
		t.Fatalf("decode apply: %v\n%s", err, stdout)
	}
	if applied.Manifest.ResultIdentity == "" {
		t.Fatalf("apply report omitted stored result identity: %+v", applied.Manifest)
	}
	data, err := os.ReadFile(applied.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted gira.RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.ResultIdentity != applied.Manifest.ResultIdentity {
		t.Fatalf("persisted result identity = %q, report = %q", persisted.ResultIdentity, applied.Manifest.ResultIdentity)
	}
}

func TestRunStartVerifyLocalRevalidatesBeforeExecAfterLockWait(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	cases := []struct {
		name         string
		wantMismatch string
		mutate       func(t *testing.T, workDir string)
	}{
		{
			name:         "tracked file edited before launch lock acquired",
			wantMismatch: "workdir_diff_sha256 preview=",
			mutate: func(t *testing.T, workDir string) {
				if err := os.WriteFile(filepath.Join(workDir, "tracked.txt"), []byte("changed during lock wait\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:         "workdir instruction changed before launch lock acquired",
			wantMismatch: "instruction_files[workdir:AGENTS.md].sha256 preview=",
			mutate: func(t *testing.T, workDir string) {
				if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# changed during lock wait\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			execCalls := installRunStartPreviewStubs(t, previewBinding())
			workDir, stateRoot := newVerifyLocalRepo(t)
			previewPath, _ := previewVerifyLocal(t, stateRoot, workDir)
			oldHook := beforeRunStartTransitionLock
			t.Cleanup(func() { beforeRunStartTransitionLock = oldHook })
			beforeRunStartTransitionLock = func() {
				beforeRunStartTransitionLock = func() {}
				tc.mutate(t, workDir)
			}
			code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
			if code == 0 {
				t.Fatalf("request with stale local binding executed: stdout=%s", stdout)
			}
			if !strings.Contains(stderr, "run start local binding mismatch") || !strings.Contains(stderr, tc.wantMismatch) {
				t.Fatalf("stderr missing local binding mismatch: %s", stderr)
			}
			if len(*execCalls) != 0 {
				t.Fatalf("exec calls = %d, want 0", len(*execCalls))
			}
		})
	}
}

func TestRunStartVerifyLocalRejectsReplacedRunDirectoryBeforeLaunch(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	physicalRoot, err := runbinding.ResolveTargetPath(stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(physicalRoot, "runs", preview.Manifest.RunID)
	oldHook := beforeRunStartTransitionLock
	t.Cleanup(func() { beforeRunStartTransitionLock = oldHook })
	beforeRunStartTransitionLock = func() {
		beforeRunStartTransitionLock = func() {}
		if err := os.Rename(runDir, runDir+"-moved"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(runDir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("launcher executed after run directory replacement: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "changed after verification") && !strings.Contains(stderr, "no longer available") {
		t.Fatalf("stderr missing run directory path refusal: %s", stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("exec calls = %d, want 0", len(*execCalls))
	}
}

func TestRunStartVerifyLocalPublishFailureStopsExecutor(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	installRunStartPreviewStubs(t, previewBinding())
	stub := startRunProcess
	startRunProcess = startRunProcessImpl
	t.Cleanup(func() { startRunProcess = stub })

	fakeBin := t.TempDir()
	marker := filepath.Join(t.TempDir(), "executor-ran")
	script := fmt.Sprintf("#!/bin/sh\nsleep 0.5\nprintf ran > %s\n", marker)
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	physicalRoot, err := runbinding.ResolveTargetPath(stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(physicalRoot, "runs", preview.Manifest.RunID)

	oldWrite := writeRunningRunManifest
	t.Cleanup(func() { writeRunningRunManifest = oldWrite })
	var published gira.RunManifest
	writeRunningRunManifest = func(manifest gira.RunManifest) error {
		published = manifest
		return fmt.Errorf("simulated manifest publication failure")
	}

	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("publication failure succeeded: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "publish running run manifest") {
		t.Fatalf("stderr missing publication failure: %s", stderr)
	}
	time.Sleep(700 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("executor kept running after publication failure: marker stat err=%v", err)
	}
	data, err := os.ReadFile(filepath.Join(runDir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted gira.RunManifest
	if err := json.Unmarshal(data, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "prepared" || persisted.PID != 0 {
		t.Fatalf("failed publication changed persisted manifest: %+v", persisted)
	}
	if gira.RunProcessIdentity(os.Getpid()) != "" && published.PIDIdentity == "" {
		t.Fatalf("published running manifest omitted process identity: %+v", published)
	}
	if _, err := os.Stat(filepath.Join(runDir, "result.md")); !os.IsNotExist(err) {
		t.Fatalf("failed publication left result reservation: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(runDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".gira-executor-") {
			t.Fatalf("failed publication left private executor output directory: %s", entry.Name())
		}
	}
}

func TestRunStartVerifyLocalPublishFailureRemovesFastTransferredOutput(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	installRunStartPreviewStubs(t, previewBinding())
	stub := startRunProcess
	startRunProcess = startRunProcessImpl
	t.Cleanup(func() { startRunProcess = stub })

	fakeBin := t.TempDir()
	script := `#!/bin/sh
out=""
prev=""
for arg in "$@"; do
  if [ "$prev" = "-o" ]; then out="$arg"; fi
  prev="$arg"
done
printf 'fast transferred result\n' > "$out"
exit 0
`
	if err := os.WriteFile(filepath.Join(fakeBin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	workDir, stateRoot := newVerifyLocalRepo(t)
	previewPath, preview := previewVerifyLocal(t, stateRoot, workDir)
	physicalRoot, err := runbinding.ResolveTargetPath(stateRoot)
	if err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(physicalRoot, "runs", preview.Manifest.RunID)

	oldWrite := writeRunningRunManifest
	t.Cleanup(func() { writeRunningRunManifest = oldWrite })
	observedTransfer := false
	writeRunningRunManifest = func(manifest gira.RunManifest) error {
		deadline := time.Now().Add(4 * time.Second)
		for {
			data, readErr := os.ReadFile(filepath.Join(runDir, "result.md"))
			if readErr == nil && string(data) == "fast transferred result\n" {
				observedTransfer = true
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("fast executor output was not transferred: data=%q err=%v", data, readErr)
			}
			time.Sleep(20 * time.Millisecond)
		}
		return fmt.Errorf("simulated manifest publication failure")
	}

	code, stdout, stderr := applyVerifyLocal(t, stateRoot, workDir, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("publication failure succeeded: stdout=%s", stdout)
	}
	if !observedTransfer {
		t.Fatal("publication failure test did not observe transferred output before publishing")
	}
	if !strings.Contains(stderr, "publish running run manifest") || !strings.Contains(stderr, "simulated manifest publication failure") {
		t.Fatalf("stderr missing publication failure: %s", stderr)
	}
	for _, name := range []string{"result.md", runResultSealNameForTest, ".gira-result-transfer", ".gira-result-transferred"} {
		if _, err := os.Stat(filepath.Join(runDir, name)); !os.IsNotExist(err) {
			t.Fatalf("failed publication left %s: %v", name, err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(runDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".gira-executor-") {
			t.Fatalf("failed publication left private executor output directory: %s", entry.Name())
		}
	}
}

const runResultSealNameForTest = ".gira-result-seal.json"

func TestRunStartVerifyLocalWorkdirSymlinkRetargetBeforeCaptureRefuses(t *testing.T) {
	if !gira.VerifiedExecutorSupported() {
		t.Skip("verified executor requires /proc fd path support")
	}
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDirA, stateRoot := newVerifyLocalRepo(t)
	workDirB, _ := newVerifyLocalRepo(t)
	link := filepath.Join(t.TempDir(), "workdir-link")
	if err := os.Symlink(workDirA, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	previewPath, preview := previewVerifyLocal(t, stateRoot, link)
	if preview.LocalBinding == nil || preview.LocalBinding.WorkDir != workDirA {
		t.Fatalf("preview did not bind physical workdir A: %+v", preview.LocalBinding)
	}
	oldHook := beforeRunStartBuild
	t.Cleanup(func() { beforeRunStartBuild = oldHook })
	beforeRunStartBuild = func() {
		beforeRunStartBuild = func() {}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(workDirB, link); err != nil {
			t.Fatal(err)
		}
	}
	code, stdout, stderr := applyVerifyLocal(t, stateRoot, link, previewPath, "--verify-local")
	if code == 0 {
		t.Fatalf("apply accepted workdir symlink retarget before capture: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "run start local binding mismatch") || !strings.Contains(stderr, "work_dir preview=") {
		t.Fatalf("stderr missing workdir binding mismatch: %s", stderr)
	}
	assertNoRunState(t, stateRoot, *execCalls)
}

func TestRunStartOrdinaryLauncherRefusesRunCompletedBeforeLock(t *testing.T) {
	execCalls := installRunStartPreviewStubs(t, previewBinding())
	workDir := t.TempDir()
	stateRoot := t.TempDir()
	previewPath, preview := makeRunStartPreview(t, stateRoot, workDir)
	oldHook := beforeRunStartTransitionLock
	t.Cleanup(func() { beforeRunStartTransitionLock = oldHook })
	completed := false
	beforeRunStartTransitionLock = func() {
		if completed {
			return
		}
		completed = true
		if _, err := gira.BuildRunCompleteReport(gira.RunCompleteInput{
			Repo:      gira.RepoRef{Owner: "StatPan", Name: "gira"},
			Ticket:    1069,
			RunID:     preview.Manifest.RunID,
			StateRoot: stateRoot,
			Result:    []byte("completed before ordinary launch\n"),
			Apply:     true,
		}); err != nil {
			t.Fatalf("complete ordinary run before launch: %v", err)
		}
	}
	code, stdout, stderr := runStartPreviewTest(t, "run", "start", "1069", "--repo", "StatPan/gira", "--role", "reviewer",
		"--state-root", stateRoot, "--workdir", workDir, "--from-preview", previewPath, "--apply", "--exec", "--json")
	if code == 0 {
		t.Fatalf("ordinary launcher executed completed run: stdout=%s", stdout)
	}
	if !strings.Contains(stderr, "already completed") {
		t.Fatalf("stderr missing completed refusal: %s", stderr)
	}
	if len(*execCalls) != 0 {
		t.Fatalf("ordinary launch exec calls = %d, want 0", len(*execCalls))
	}
	manifestBytes, err := os.ReadFile(preview.Manifest.ManifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted gira.RunManifest
	if err := json.Unmarshal(manifestBytes, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Status != "completed" || persisted.ResultSHA256 == "" {
		t.Fatalf("ordinary launcher overwrote completed manifest: %+v", persisted)
	}
}
