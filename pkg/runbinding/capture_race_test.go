package runbinding

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func withCaptureHooks(t *testing.T, instructionHook, headHook func()) {
	t.Helper()
	afterInstructionSnapshot = func() {}
	afterHeadResolved = func() {}
	duringInstructionRecheck = func() {}
	afterRuntimeRecheck = func() {}
	beforeFinalRuntimeRecheck = func() {}
	afterFinalRuntimeRecheck = func() {}
	beforeLastInstructionCheck = func() {}
	beforeFinalDirectState = func() {}
	if instructionHook != nil {
		afterInstructionSnapshot = instructionHook
	}
	if headHook != nil {
		afterHeadResolved = headHook
	}
	t.Cleanup(func() {
		afterInstructionSnapshot = func() {}
		afterHeadResolved = func() {}
		duringInstructionRecheck = func() {}
		afterRuntimeRecheck = func() {}
		beforeFinalRuntimeRecheck = func() {}
		afterFinalRuntimeRecheck = func() {}
		beforeLastInstructionCheck = func() {}
		beforeFinalDirectState = func() {}
	})
}

func TestCaptureDetectsMutationsAfterInstructionSnapshot(t *testing.T) {
	t.Run("runs symlink retarget", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := t.TempDir()
		targetA := t.TempDir()
		targetB := t.TempDir()
		if err := os.Symlink(targetA, filepath.Join(stateRoot, "runs")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		withCaptureHooks(t, func() {
			if err := os.Remove(filepath.Join(stateRoot, "runs")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(targetB, filepath.Join(stateRoot, "runs")); err != nil {
				t.Fatal(err)
			}
		}, nil)
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "runs_dir preview=") {
			t.Fatalf("runs retarget mismatches = %v", mismatches)
		}
	})

	t.Run("missing runs symlink creation", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := t.TempDir()
		callerDir := t.TempDir()
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		withCaptureHooks(t, func() {
			if err := os.Symlink(callerDir, filepath.Join(stateRoot, "runs")); err != nil {
				t.Fatal(err)
			}
		}, nil)
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "runs_dir preview=") {
			t.Fatalf("missing runs symlink mismatches = %v", mismatches)
		}
	})

	t.Run("state root expression symlink creation", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		base := t.TempDir()
		stateRoot := filepath.Join(base, "state")
		callerDir := t.TempDir()
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		withCaptureHooks(t, func() {
			if err := os.Symlink(callerDir, stateRoot); err != nil {
				t.Fatal(err)
			}
		}, nil)
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "state_root preview=") {
			t.Fatalf("state root symlink mismatches = %v", mismatches)
		}
	})

	t.Run("existing state root symlink retarget", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		base := t.TempDir()
		stateLink := filepath.Join(base, "state-link")
		targetA := t.TempDir()
		targetB := t.TempDir()
		if err := os.Symlink(targetA, stateLink); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateLink, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		withCaptureHooks(t, func() {
			if err := os.Remove(stateLink); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(targetB, stateLink); err != nil {
				t.Fatal(err)
			}
		}, nil)
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateLink, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "state_root preview=") {
			t.Fatalf("state root retarget mismatches = %v", mismatches)
		}
	})

	t.Run("instruction file changed after snapshot", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		withCaptureHooks(t, func() {
			if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# changed during capture\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, nil)
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "instruction files changed during capture") {
			t.Fatalf("instruction mutation error = %v, want changed-during-capture refusal", err)
		}
	})

	t.Run("tracked edit after snapshot", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		withCaptureHooks(t, func() {
			if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("edited during capture\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, nil)
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
			t.Fatalf("tracked edit mismatches = %v", mismatches)
		}
	})

	t.Run("head commit after snapshot", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		withCaptureHooks(t, func() {
			runTestGit(t, repo, "commit", "--allow-empty", "-m", "commit during capture")
		}, nil)
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "workdir_head_sha preview=") {
			t.Fatalf("head commit mismatches = %v", mismatches)
		}
	})

	t.Run("head commit immediately after head resolved", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		withCaptureHooks(t, nil, func() {
			runTestGit(t, repo, "commit", "--allow-empty", "-m", "commit after head resolved")
		})
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "workdir git HEAD changed") {
			t.Fatalf("head change error = %v, want HEAD changed refusal", err)
		}
	})
}

func TestCaptureRejectsNonRegularInstructionFile(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	agents := filepath.Join(repo, "AGENTS.md")
	if err := os.Remove(agents); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(agents, 0o700); err != nil {
		t.Fatal(err)
	}
	stateRoot := filepath.Join(t.TempDir(), "state")
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("directory instruction file error = %v, want regular-file refusal", err)
	}
}

func TestResolveTargetPathRejectsFileTraversal(t *testing.T) {
	base := t.TempDir()
	file := filepath.Join(base, "config.yaml")
	if err := os.WriteFile(file, []byte("value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveTargetPath(file + "/../state"); err == nil || !strings.Contains(err.Error(), "non-directory") {
		t.Fatalf("file traversal error = %v, want non-directory refusal", err)
	}
}

func TestCaptureRevalidatesRuntimeAfterInstructionRecheck(t *testing.T) {
	t.Run("tracked edit during recheck", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		old := duringInstructionRecheck
		duringInstructionRecheck = func() {
			if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("edited during recheck\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { duringInstructionRecheck = old })
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
			t.Fatalf("recheck tracked edit error = %v, want tracked-change refusal", err)
		}
	})

	t.Run("state root retarget during recheck", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		base := t.TempDir()
		stateLink := filepath.Join(base, "state-link")
		targetA := t.TempDir()
		targetB := t.TempDir()
		if err := os.Symlink(targetA, stateLink); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		old := duringInstructionRecheck
		duringInstructionRecheck = func() {
			if err := os.Remove(stateLink); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(targetB, stateLink); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { duringInstructionRecheck = old })
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateLink, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "state root changed") {
			t.Fatalf("recheck state root retarget error = %v, want state-root refusal", err)
		}
	})
}

func TestCaptureDetectsInstructionChangeDuringRuntimeRecheck(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	old := afterRuntimeRecheck
	afterRuntimeRecheck = func() {
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# changed during final runtime check\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterRuntimeRecheck = old })
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "instruction files changed during capture") {
		t.Fatalf("instruction mutation during runtime recheck error = %v, want refusal", err)
	}
}

func TestCaptureBindsStagedIndexChanges(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "add", "tracked.txt")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	mismatches := Compare(expected, current, CompareOptions{})
	if !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
		t.Fatalf("staged edit hidden by restored worktree mismatches = %v", mismatches)
	}
}

func TestCaptureBindsSubmoduleChangesAndRejectsDirtySubmodules(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	subRepo := t.TempDir()
	runTestGit(t, subRepo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(subRepo, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, subRepo, "add", "a.txt")
	runTestGit(t, subRepo, "commit", "-m", "sub one")
	firstCommit := runTestGit(t, subRepo, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(subRepo, "a.txt"), []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, subRepo, "commit", "-am", "sub two")
	secondCommit := runTestGit(t, subRepo, "rev-parse", "HEAD")

	repo := t.TempDir()
	cwd := t.TempDir()
	runTestGit(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "add", "tracked.txt")
	runTestGit(t, repo, "commit", "-m", "initial")
	if _, err := runTestGitAllowFail(repo, "-c", "protocol.file.allow=always", "submodule", "add", subRepo, "sub"); err != nil {
		t.Skipf("submodule add unavailable: %v", err)
	}
	runTestGit(t, repo, "commit", "-m", "add submodule")
	runTestGit(t, repo, "config", "diff.ignoreSubmodules", "all")
	runTestGit(t, repo, "config", "diff.submodule", "log")
	stateRoot := filepath.Join(t.TempDir(), "state")
	expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatalf("clean submodule capture: %v", err)
	}
	subPath := filepath.Join(repo, "sub")
	runTestGit(t, subPath, "checkout", "-q", firstCommit)
	runTestGit(t, repo, "add", "sub")
	current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatalf("staged gitlink capture: %v", err)
	}
	mismatches := Compare(expected, current, CompareOptions{})
	if !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
		t.Fatalf("staged gitlink change ignored: %v", mismatches)
	}
	runTestGit(t, subPath, "checkout", "-q", secondCommit)
	runTestGit(t, repo, "add", "sub")
	if err := os.WriteFile(filepath.Join(subPath, "a.txt"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "dirty submodule") {
		t.Fatalf("dirty submodule capture error = %v, want dirty-submodule refusal", err)
	}
}

func runTestGitAllowFail(dir string, args ...string) (string, error) {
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
	return string(output), err
}

func TestCaptureDetectsChangesAroundFinalRuntimeRecheck(t *testing.T) {
	t.Run("tracked edit before final runtime recheck", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		old := beforeFinalRuntimeRecheck
		beforeFinalRuntimeRecheck = func() {
			if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("late edit\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { beforeFinalRuntimeRecheck = old })
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
			t.Fatalf("late tracked edit error = %v, want tracked-change refusal", err)
		}
	})

	t.Run("state retarget before final runtime recheck", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		base := t.TempDir()
		stateLink := filepath.Join(base, "state-link")
		targetA := t.TempDir()
		targetB := t.TempDir()
		if err := os.Symlink(targetA, stateLink); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		old := beforeFinalRuntimeRecheck
		beforeFinalRuntimeRecheck = func() {
			if err := os.Remove(stateLink); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(targetB, stateLink); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { beforeFinalRuntimeRecheck = old })
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateLink, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "state root changed") {
			t.Fatalf("late state retarget error = %v, want state-root refusal", err)
		}
	})

	t.Run("instruction edit before final instruction recheck", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		old := afterFinalRuntimeRecheck
		afterFinalRuntimeRecheck = func() {
			if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# late instruction edit\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { afterFinalRuntimeRecheck = old })
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "instruction files changed during capture") {
			t.Fatalf("late instruction edit error = %v, want instruction-change refusal", err)
		}
	})
}

func TestCaptureRejectsUnmergedIndexEntries(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	repo, cwd := newBindingRepo(t)
	runTestGit(t, repo, "checkout", "-b", "topic")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("topic\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "commit", "-am", "topic edit")
	runTestGit(t, repo, "checkout", "main")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "commit", "-am", "main edit")
	if _, err := runTestGitAllowFail(repo, "merge", "topic"); err == nil {
		t.Fatal("expected conflicting merge to leave unmerged index entries")
	}
	stateRoot := filepath.Join(t.TempDir(), "state")
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "unmerged index entry") {
		t.Fatalf("unmerged index capture error = %v, want unmerged-entry refusal", err)
	}
}

func TestCaptureAllowsRegularDiffMentioningDirtySubprojectText(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	for _, staged := range []bool{false, true} {
		name := "worktree"
		if staged {
			name = "staged"
		}
		t.Run(name, func(t *testing.T) {
			repo, cwd := newBindingRepo(t)
			content := "documentation line\n+Subproject commit example-dirty\nend\n"
			if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if staged {
				runTestGit(t, repo, "add", "tracked.txt")
			}
			stateRoot := filepath.Join(t.TempDir(), "state")
			if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err != nil {
				t.Fatalf("regular file text resembling dirty submodule was rejected: %v", err)
			}
		})
	}
}

func TestCaptureDetectsTrackedEditDuringFinalHeadLookup(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable")
	}
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	binDir := t.TempDir()
	counter := filepath.Join(t.TempDir(), "head-count")
	wrapper := filepath.Join(binDir, "git")
	script := `#!/bin/sh
if [ "$1" = "-C" ] && [ "$3" = "rev-parse" ] && [ "$4" = "--verify" ] && [ "$5" = "HEAD" ]; then
  n=0
  if [ -f "$GIRA_TEST_HEAD_COUNTER" ]; then read n < "$GIRA_TEST_HEAD_COUNTER"; fi
  n=$((n + 1))
  printf '%s\n' "$n" > "$GIRA_TEST_HEAD_COUNTER"
  if [ "$n" = "3" ]; then printf 'late edit during final head query\n' >> "$GIRA_TEST_MUTATE_FILE"; fi
fi
exec "$GIRA_TEST_REAL_GIT" "$@"
`
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIRA_TEST_REAL_GIT", realGit)
	t.Setenv("GIRA_TEST_HEAD_COUNTER", counter)
	t.Setenv("GIRA_TEST_MUTATE_FILE", filepath.Join(repo, "tracked.txt"))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
		t.Fatalf("tracked edit during final head lookup error = %v, want tracked-change refusal", err)
	}
}

func TestCaptureDetectsCommitDuringFinalStatusQuery(t *testing.T) {
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git unavailable")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh unavailable")
	}
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	binDir := t.TempDir()
	counter := filepath.Join(t.TempDir(), "status-count")
	wrapper := filepath.Join(binDir, "git")
	script := `#!/bin/sh
if [ "$1" = "-C" ] && [ "$3" = "status" ]; then
  n=0
  if [ -f "$GIRA_TEST_STATUS_COUNTER" ]; then read n < "$GIRA_TEST_STATUS_COUNTER"; fi
  n=$((n + 1))
  printf '%s\n' "$n" > "$GIRA_TEST_STATUS_COUNTER"
  if [ "$n" = "3" ]; then "$GIRA_TEST_REAL_GIT" -C "$GIRA_TEST_REPO" -c user.name=Test -c user.email=test@example.invalid commit --allow-empty -q -m late-commit; fi
fi
exec "$GIRA_TEST_REAL_GIT" "$@"
`
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIRA_TEST_REAL_GIT", realGit)
	t.Setenv("GIRA_TEST_STATUS_COUNTER", counter)
	t.Setenv("GIRA_TEST_REPO", repo)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "HEAD changed") {
		t.Fatalf("commit during final status query error = %v, want HEAD-change refusal", err)
	}
}

func TestCaptureTrackedDigestIgnoresDiffContextConfig(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\nchanged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stateRoot := filepath.Join(t.TempDir(), "state")
	expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "config", "diff.context", "0")
	current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	if mismatches := Compare(expected, current, CompareOptions{}); len(mismatches) != 0 {
		t.Fatalf("diff.context change altered binding: %v", mismatches)
	}
}

func TestCaptureIncludesAllAncestorInstructionFiles(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	nested := filepath.Join(repo, "nested")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, "AGENTS.md"), []byte("# nested policy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stateRoot := filepath.Join(t.TempDir(), "state")
	expected, err := Capture(Options{WorkDir: nested, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	foundNested, foundRoot := false, false
	for _, file := range expected.InstructionFiles {
		if file.Source == "workdir" && file.Name == "AGENTS.md" {
			foundNested = true
		}
		if file.Source == "workdir" && file.Name == "../AGENTS.md" {
			foundRoot = true
		}
	}
	if !foundNested || !foundRoot {
		t.Fatalf("nested instruction files = %+v, want nested and ancestor AGENTS.md", expected.InstructionFiles)
	}
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# changed ancestor policy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	current, err := Capture(Options{WorkDir: nested, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	if mismatches := Compare(expected, current, CompareOptions{}); !hasMismatch(mismatches, "instruction_files[workdir:../AGENTS.md].sha256 preview=") {
		t.Fatalf("ancestor AGENTS change mismatches = %v", mismatches)
	}
}

func TestCaptureRejectsDirtySubmoduleWithStagedRename(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	subRepo := t.TempDir()
	runTestGit(t, subRepo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(subRepo, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, subRepo, "add", "a.txt")
	runTestGit(t, subRepo, "commit", "-m", "sub one")
	repo := t.TempDir()
	cwd := t.TempDir()
	runTestGit(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "add", "tracked.txt")
	runTestGit(t, repo, "commit", "-m", "initial")
	if _, err := runTestGitAllowFail(repo, "-c", "protocol.file.allow=always", "submodule", "add", subRepo, "sub"); err != nil {
		t.Skipf("submodule add unavailable: %v", err)
	}
	runTestGit(t, repo, "commit", "-m", "add submodule")
	runTestGit(t, repo, "mv", "sub", "moved")
	if err := os.WriteFile(filepath.Join(repo, "moved", "a.txt"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stateRoot := filepath.Join(t.TempDir(), "state")
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "dirty submodule") {
		t.Fatalf("renamed dirty submodule capture error = %v, want dirty-submodule refusal", err)
	}
}

func TestCaptureDetectsSameSizeSameTimestampTrackedEdit(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	runTestGit(t, repo, "config", "core.checkStat", "minimal")
	runTestGit(t, repo, "config", "core.trustctime", "false")
	trackedPath := filepath.Join(repo, "tracked.txt")
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(trackedPath, old, old); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "update-index", "--refresh")
	stateRoot := filepath.Join(t.TempDir(), "state")
	expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trackedPath, []byte("two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(trackedPath, old, old); err != nil {
		t.Fatal(err)
	}
	current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	if mismatches := Compare(expected, current, CompareOptions{}); !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
		t.Fatalf("stat-hidden tracked edit mismatches = %v", mismatches)
	}
}

func TestCaptureDetectsSubmoduleIndexChangeAfterFinalRuntimeRecheck(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	subRepo := t.TempDir()
	runTestGit(t, subRepo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(subRepo, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, subRepo, "add", "a.txt")
	runTestGit(t, subRepo, "commit", "-m", "sub one")
	repo := t.TempDir()
	cwd := t.TempDir()
	runTestGit(t, repo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "add", "tracked.txt")
	runTestGit(t, repo, "commit", "-m", "initial")
	if _, err := runTestGitAllowFail(repo, "-c", "protocol.file.allow=always", "submodule", "add", subRepo, "sub"); err != nil {
		t.Skipf("submodule add unavailable: %v", err)
	}
	runTestGit(t, repo, "commit", "-m", "add submodule")
	old := afterFinalRuntimeRecheck
	afterFinalRuntimeRecheck = func() {
		if _, err := runTestGitAllowFail(filepath.Join(repo, "sub"), "rm", "--cached", "a.txt"); err != nil {
			t.Fatalf("submodule index mutation: %v", err)
		}
	}
	t.Cleanup(func() { afterFinalRuntimeRecheck = old })
	stateRoot := filepath.Join(t.TempDir(), "state")
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
		t.Fatalf("submodule index change error = %v, want tracked-change refusal", err)
	}
}

func TestCaptureDetectsTrackedEditDuringLastInstructionCheck(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	old := beforeLastInstructionCheck
	beforeLastInstructionCheck = func() {
		if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("edited during last instruction scan\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { beforeLastInstructionCheck = old })
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
		t.Fatalf("tracked edit during last instruction scan error = %v, want tracked-change refusal", err)
	}
}

func TestCaptureDetectsIndexOnlyEditDuringLastInstructionCheck(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	old := beforeLastInstructionCheck
	beforeLastInstructionCheck = func() {
		if _, err := runTestGitAllowFail(repo, "rm", "--cached", "tracked.txt"); err != nil {
			t.Fatalf("index-only mutation: %v", err)
		}
	}
	t.Cleanup(func() { beforeLastInstructionCheck = old })
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
		t.Fatalf("index-only change during last instruction check error = %v, want tracked-change refusal", err)
	}
}

func TestCaptureDetectsMetadataChangeDuringFinalDirectStateCheck(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	hook := func() {
		future := time.Now().Add(2 * time.Hour)
		if err := os.Chtimes(filepath.Join(repo, "tracked.txt"), future, future); err != nil {
			t.Fatal(err)
		}
	}
	old := beforeFinalDirectState
	beforeFinalDirectState = hook
	t.Cleanup(func() { beforeFinalDirectState = old })
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
		t.Fatalf("metadata change during final direct state check error = %v, want tracked-change refusal", err)
	}
}

func TestCaptureDetectsTrackedMetadataChangeBetweenCaptures(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(filepath.Join(repo, "tracked.txt"), future, future); err != nil {
		t.Fatal(err)
	}
	current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	if mismatches := Compare(expected, current, CompareOptions{}); !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
		t.Fatalf("mtime-only tracked change mismatches = %v", mismatches)
	}
}

func TestCaptureDetectsSubmoduleHeadDriftAfterFinalContentScan(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	subRepo := t.TempDir()
	runTestGit(t, subRepo, "init", "-b", "main")
	if err := os.WriteFile(filepath.Join(subRepo, "a.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, subRepo, "add", "a.txt")
	runTestGit(t, subRepo, "commit", "-m", "sub base")
	firstCommit := runTestGit(t, subRepo, "rev-parse", "HEAD")
	runTestGit(t, subRepo, "commit", "--allow-empty", "-m", "same tree second commit")
	secondCommit := runTestGit(t, subRepo, "rev-parse", "HEAD")
	if firstCommit == secondCommit {
		t.Fatal("same-tree commits unexpectedly identical")
	}
	repo, cwd := newBindingRepo(t)
	if _, err := runTestGitAllowFail(repo, "-c", "protocol.file.allow=always", "submodule", "add", subRepo, "sub"); err != nil {
		t.Skipf("submodule add unavailable: %v", err)
	}
	runTestGit(t, repo, "commit", "-m", "add submodule")
	stateRoot := filepath.Join(t.TempDir(), "state")
	oldHook := beforeLastInstructionCheck
	beforeLastInstructionCheck = func() {
		beforeLastInstructionCheck = func() {}
		subGitDir, err := resolveGitDir(filepath.Join(repo, "sub"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(subGitDir, "HEAD"), []byte(firstCommit+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { beforeLastInstructionCheck = oldHook })
	if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "tracked changes changed during capture") {
		t.Fatalf("submodule HEAD drift error = %v, want tracked-change refusal", err)
	}
}

func TestCaptureStatusParserSkipsRenameSourcePathname(t *testing.T) {
	repo, _ := newBindingRepo(t)
	original := "1 M. Sxxx"
	if err := os.WriteFile(filepath.Join(repo, original), []byte("rename me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "add", original)
	runTestGit(t, repo, "commit", "-m", "add rename source")
	runTestGit(t, repo, "mv", original, "renamed.txt")
	if err := rejectDirtySubmodulesStatus(repo); err != nil {
		t.Fatalf("rename source pathname misread as dirty submodule: %v", err)
	}
}

func TestCaptureBindingMetadataScanIsSharedWithPersistedDigest(t *testing.T) {
	repo, _ := newBindingRepo(t)
	entries, err := gitOutput(repo, "ls-files", "-s", "-z")
	if err != nil {
		t.Fatal(err)
	}
	old := afterBindingStateDigest
	afterBindingStateDigest = func() {
		afterBindingStateDigest = func() {}
		future := time.Now().Add(2 * time.Hour)
		if err := os.Chtimes(filepath.Join(repo, "tracked.txt"), future, future); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { afterBindingStateDigest = old })
	digest, metadataDigest, err := directTrackedBindingDigestWithMetadata(repo, entries)
	if err != nil {
		t.Fatal(err)
	}
	afterMetadata, err := directTrackedBindingMetadataDigest(repo, entries)
	if err != nil {
		t.Fatal(err)
	}
	if metadataDigest != afterMetadata {
		t.Fatalf("persisted metadata digest came from a stale scan: got %s, want post-change %s", metadataDigest, afterMetadata)
	}
	stateDigest, err := hashDirectTrackedState(repo, entries, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := combineDirectBindingDigests(stateDigest, afterMetadata); digest != want {
		t.Fatalf("persisted binding digest = %s, want combined current state and metadata %s", digest, want)
	}
}

func TestCaptureDetectsWorkdirSymlinkRetargetDuringCapture(t *testing.T) {
	repoA, cwd := newBindingRepo(t)
	repoB, _ := newBindingRepo(t)
	link := filepath.Join(t.TempDir(), "workdir-link")
	if err := os.Symlink(repoA, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	stateRoot := filepath.Join(t.TempDir(), "state")
	old := beforeFinalRuntimeRecheck
	beforeFinalRuntimeRecheck = func() {
		beforeFinalRuntimeRecheck = func() {}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(repoB, link); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { beforeFinalRuntimeRecheck = old })
	if _, err := Capture(Options{WorkDir: link, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "workdir changed") {
		t.Fatalf("workdir symlink retarget error = %v, want workdir-change refusal", err)
	}
}
