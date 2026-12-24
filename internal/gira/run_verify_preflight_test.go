package gira

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/StatPan/gira/pkg/runbinding"
)

func newVerifyPreflightGitRepo(t *testing.T) (string, string, runbinding.Binding) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	base := t.TempDir()
	workDir := filepath.Join(base, "work")
	stateRoot := filepath.Join(base, "state")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "AGENTS.md"), []byte("# policy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", workDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.invalid",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.invalid",
		)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, output)
		}
	}
	git("init", "-b", "main")
	git("add", "AGENTS.md")
	git("commit", "-m", "initial")
	captured, err := runbinding.Capture(runbinding.Options{WorkDir: workDir, StateRoot: stateRoot, Prompt: []byte("prompt\n")})
	if err != nil {
		t.Fatalf("capture local binding: %v", err)
	}
	return workDir, stateRoot, captured
}

func TestBuildRunStartVerifyLocalExecutorPreflightRefusesBeforeWrite(t *testing.T) {
	workDir, stateRoot, captured := newVerifyPreflightGitRepo(t)
	original := verifiedExecutorBindingSupported
	defer func() { verifiedExecutorBindingSupported = original }()

	input := RunStartInput{
		Repo:                 RepoRef{Owner: "StatPan", Name: "gira"},
		Ticket:               1069,
		Role:                 "reviewer",
		StateRoot:            stateRoot,
		WorkDir:              workDir,
		Prompt:               []byte("prompt\n"),
		Apply:                true,
		VerifyLocal:          true,
		ExecRequested:        true,
		ExpectedLocalBinding: &captured,
	}
	verifiedExecutorBindingSupported = func() bool { return false }
	if _, err := BuildRunStartReport(input); err == nil || !strings.Contains(err.Error(), "verify local execution is not supported") || !strings.Contains(err.Error(), "nothing was written or executed") {
		t.Fatalf("unsupported platform error = %v", err)
	}
	if _, err := os.Stat(stateRoot); !os.IsNotExist(err) {
		t.Fatalf("unsupported platform refusal wrote state root: %v", err)
	}

	verifiedExecutorBindingSupported = func() bool { return true }
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	if err := os.Symlink(gitPath, filepath.Join(binDir, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)
	if _, err := BuildRunStartReport(input); err == nil || !strings.Contains(err.Error(), "verify local executor") || !strings.Contains(err.Error(), "nothing was written or executed") {
		t.Fatalf("missing executor error = %v", err)
	}
	if _, err := os.Stat(stateRoot); !os.IsNotExist(err) {
		t.Fatalf("missing executor refusal wrote state root: %v", err)
	}
}
