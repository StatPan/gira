package runbinding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withCaptureHooks(t *testing.T, instructionHook, headHook func()) {
	t.Helper()
	afterInstructionSnapshot = func() {}
	afterHeadResolved = func() {}
	duringInstructionRecheck = func() {}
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
