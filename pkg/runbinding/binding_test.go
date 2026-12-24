package runbinding

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runTestGit(t *testing.T, dir string, args ...string) string {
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

func newBindingRepo(t *testing.T) (repo string, cwd string) {
	t.Helper()
	repo = t.TempDir()
	cwd = t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# repo policy\n"), 0o600); err != nil {
		t.Fatalf("write workdir AGENTS.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cwd, "AGENTS.md"), []byte("# cwd policy\n"), 0o600); err != nil {
		t.Fatalf("write cwd AGENTS.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatalf("write tracked file: %v", err)
	}
	runTestGit(t, repo, "init", "-b", "main")
	runTestGit(t, repo, "add", "AGENTS.md", "tracked.txt")
	runTestGit(t, repo, "commit", "-m", "initial")
	return repo, cwd
}

func sha256String(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func TestCaptureAndCompareMatch(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	binding, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt-a")})
	if err != nil {
		t.Fatalf("Capture error: %v", err)
	}
	if err := Validate(binding); err != nil {
		t.Fatalf("Validate error: %v", err)
	}
	if binding.SchemaVersion != SchemaVersion {
		t.Fatalf("schema_version = %q", binding.SchemaVersion)
	}
	head := runTestGit(t, repo, "rev-parse", "HEAD")
	if binding.WorkDirHeadSHA != head {
		t.Fatalf("workdir_head_sha = %q, want %q", binding.WorkDirHeadSHA, head)
	}
	top, err := ResolveExistingDir(repo)
	if err != nil {
		t.Fatalf("resolve repo: %v", err)
	}
	if binding.WorkDirTopLevel != top {
		t.Fatalf("workdir_top_level = %q, want %q", binding.WorkDirTopLevel, top)
	}
	cleanDigest, err := captureTrackedBindingDigest(top, head)
	if err != nil {
		t.Fatalf("capture clean tracked diff digest: %v", err)
	}
	if binding.WorkDirDiffSHA256 != cleanDigest {
		t.Fatalf("clean workdir diff hash = %q, want %q", binding.WorkDirDiffSHA256, cleanDigest)
	}
	if binding.PromptSHA256 != sha256String("prompt-a") {
		t.Fatalf("prompt_sha256 = %q", binding.PromptSHA256)
	}
	if len(binding.InstructionFiles) != 2 {
		t.Fatalf("instruction_files = %+v, want cwd and workdir", binding.InstructionFiles)
	}
	bySource := map[string]FileBinding{}
	for _, file := range binding.InstructionFiles {
		bySource[file.Source] = file
	}
	if file := bySource["cwd"]; !file.Exists || file.Name != "AGENTS.md" || file.SHA256 != sha256String("# cwd policy\n") {
		t.Fatalf("cwd AGENTS binding = %+v", file)
	}
	if file := bySource["workdir"]; !file.Exists || file.Name != "AGENTS.md" || file.SHA256 != sha256String("# repo policy\n") {
		t.Fatalf("workdir AGENTS binding = %+v", file)
	}
	wantStateRoot, err := ResolveTargetPath(stateRoot)
	if err != nil {
		t.Fatalf("resolve state root: %v", err)
	}
	if binding.StateRoot != wantStateRoot || binding.RunsDir != filepath.Join(wantStateRoot, "runs") {
		t.Fatalf("storage binding = %q / %q", binding.StateRoot, binding.RunsDir)
	}
	if mismatches := Compare(binding, binding, CompareOptions{}); len(mismatches) != 0 {
		t.Fatalf("identical binding mismatches = %v", mismatches)
	}
}

func TestCaptureDetectsLocalChanges(t *testing.T) {
	t.Run("prompt", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt-a")})
		if err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt-b")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "prompt_sha256 preview=") {
			t.Fatalf("prompt change mismatches = %v", mismatches)
		}
		if ignored := Compare(expected, current, CompareOptions{IgnorePrompt: true}); len(ignored) != 0 {
			t.Fatalf("ignored prompt mismatches = %v", ignored)
		}
	})

	t.Run("agents content", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("# changed policy\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "instruction_files[workdir:AGENTS.md].sha256 preview=") {
			t.Fatalf("AGENTS change mismatches = %v", mismatches)
		}
	})

	t.Run("agents missing", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(repo, "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "instruction_files[workdir:AGENTS.md].exists preview=true current=false") {
			t.Fatalf("AGENTS removal mismatches = %v", mismatches)
		}
	})

	t.Run("tracked file", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
			t.Fatalf("tracked file change mismatches = %v", mismatches)
		}
	})

	t.Run("head", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		runTestGit(t, repo, "commit", "--allow-empty", "-m", "advance")
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "workdir_head_sha preview=") {
			t.Fatalf("HEAD change mismatches = %v", mismatches)
		}
	})

	t.Run("nested workdir with diff.relative detects repo-root edit", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		nested := filepath.Join(repo, "nested")
		if err := os.Mkdir(nested, 0o700); err != nil {
			t.Fatal(err)
		}
		runTestGit(t, repo, "config", "diff.relative", "true")
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: nested, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if expected.WorkDirTopLevel != mustPhysical(t, repo) {
			t.Fatalf("nested workdir top level = %q, want %q", expected.WorkDirTopLevel, mustPhysical(t, repo))
		}
		if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("changed outside nested\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: nested, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
			t.Fatalf("root edit from nested workdir with diff.relative mismatches = %v", mismatches)
		}
	})

	t.Run("inherited git environment cannot redirect checkout", func(t *testing.T) {
		repoA, cwd := newBindingRepo(t)
		repoB, _ := newBindingRepo(t)
		runTestGit(t, repoB, "commit", "--allow-empty", "-m", "different head")
		headA := runTestGit(t, repoA, "rev-parse", "HEAD")
		headB := runTestGit(t, repoB, "rev-parse", "HEAD")
		if headA == headB {
			t.Fatal("fixture repositories must have different HEADs")
		}
		t.Setenv("GIT_DIR", filepath.Join(repoB, ".git"))
		t.Setenv("GIT_WORK_TREE", repoB)
		t.Setenv("GIT_INDEX_FILE", filepath.Join(repoB, ".git", "index"))
		t.Setenv("GIT_CONFIG_PARAMETERS", "'diff.relative'='true'")
		stateRoot := filepath.Join(t.TempDir(), "state")
		binding, err := Capture(Options{WorkDir: repoA, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if binding.WorkDirHeadSHA != headA {
			t.Fatalf("captured head %q, want repo A head %q (not repo B %q)", binding.WorkDirHeadSHA, headA, headB)
		}
		if binding.WorkDirTopLevel != mustPhysical(t, repoA) {
			t.Fatalf("captured top level = %q, want %q", binding.WorkDirTopLevel, mustPhysical(t, repoA))
		}
	})

	t.Run("trailing whitespace repository path", func(t *testing.T) {
		parent := t.TempDir()
		plainRepo := filepath.Join(parent, "repo")
		spaceRepo := filepath.Join(parent, "repo ")
		cwd := t.TempDir()
		for _, repo := range []string{plainRepo, spaceRepo} {
			if err := os.Mkdir(repo, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			runTestGit(t, repo, "init", "-b", "main")
			runTestGit(t, repo, "add", "tracked.txt")
			runTestGit(t, repo, "commit", "-m", "initial")
		}
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: spaceRepo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if expected.WorkDirTopLevel != mustPhysical(t, spaceRepo) {
			t.Fatalf("top level = %q, want trailing-space repo %q", expected.WorkDirTopLevel, mustPhysical(t, spaceRepo))
		}
		if err := os.WriteFile(filepath.Join(spaceRepo, "tracked.txt"), []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: spaceRepo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
			t.Fatalf("tracked edit in trailing-space repo not detected: %v", mismatches)
		}
	})

	t.Run("trailing carriage-return repository path", func(t *testing.T) {
		parent := t.TempDir()
		plainRepo := filepath.Join(parent, "repo")
		crRepo := filepath.Join(parent, "repo\r")
		cwd := t.TempDir()
		for _, repo := range []string{plainRepo, crRepo} {
			if err := os.Mkdir(repo, 0o700); err != nil {
				t.Skipf("repository path with carriage return unavailable: %v", err)
			}
			if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			runTestGit(t, repo, "init", "-b", "main")
			runTestGit(t, repo, "add", "tracked.txt")
			runTestGit(t, repo, "commit", "-m", "initial")
		}
		stateRoot := filepath.Join(t.TempDir(), "state")
		expected, err := Capture(Options{WorkDir: crRepo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if expected.WorkDirTopLevel != mustPhysical(t, crRepo) {
			t.Fatalf("top level = %q, want trailing-CR repo %q", expected.WorkDirTopLevel, mustPhysical(t, crRepo))
		}
		if err := os.WriteFile(filepath.Join(crRepo, "tracked.txt"), []byte("two\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: crRepo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "workdir_diff_sha256 preview=") {
			t.Fatalf("tracked edit in trailing-CR repo not detected: %v", mismatches)
		}
	})

	t.Run("assume unchanged and skip worktree flags fail closed", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := filepath.Join(t.TempDir(), "state")
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err != nil {
			t.Fatalf("clean capture: %v", err)
		}
		runTestGit(t, repo, "update-index", "--assume-unchanged", "tracked.txt")
		if err := os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("hidden edit\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "assume-unchanged") {
			t.Fatalf("assume-unchanged capture error = %v, want fail closed", err)
		}
		runTestGit(t, repo, "update-index", "--no-assume-unchanged", "tracked.txt")
		runTestGit(t, repo, "update-index", "--skip-worktree", "tracked.txt")
		if _, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")}); err == nil || !strings.Contains(err.Error(), "skip-worktree") {
			t.Fatalf("skip-worktree capture error = %v, want fail closed", err)
		}
	})
}

func mustPhysical(t *testing.T, path string) string {
	t.Helper()
	resolved, err := ResolveExistingDir(path)
	if err != nil {
		t.Fatalf("resolve %q: %v", path, err)
	}
	return resolved
}

func TestCaptureDetectsStorageChanges(t *testing.T) {
	t.Run("state root symlink retarget", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		dirA := t.TempDir()
		dirB := t.TempDir()
		linkParent := t.TempDir()
		link := filepath.Join(linkParent, "state")
		if err := os.Symlink(dirA, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: link, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dirB, link); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: link, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "state_root preview=") || !hasMismatch(mismatches, "runs_dir preview=") {
			t.Fatalf("state root retarget mismatches = %v", mismatches)
		}
	})

	t.Run("runs directory symlink", func(t *testing.T) {
		repo, cwd := newBindingRepo(t)
		stateRoot := t.TempDir()
		callerRuns := t.TempDir()
		if err := os.Symlink(callerRuns, filepath.Join(stateRoot, "runs")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		expected, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		if err := Validate(expected); err != nil {
			t.Fatalf("unchanged runs symlink binding must validate: %v", err)
		}
		if expected.RunsDir != mustPhysical(t, callerRuns) {
			t.Fatalf("runs binding = %q, want physical symlink target %q", expected.RunsDir, mustPhysical(t, callerRuns))
		}
		retarget := t.TempDir()
		if err := os.Remove(filepath.Join(stateRoot, "runs")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(retarget, filepath.Join(stateRoot, "runs")); err != nil {
			t.Fatal(err)
		}
		current, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
		if err != nil {
			t.Fatal(err)
		}
		mismatches := Compare(expected, current, CompareOptions{})
		if !hasMismatch(mismatches, "runs_dir preview=") {
			t.Fatalf("runs symlink retarget mismatches = %v", mismatches)
		}
	})
}

func TestResolveTargetPathPhysicalSymlinkAndMissing(t *testing.T) {
	base := t.TempDir()
	otherSub := filepath.Join(base, "other", "sub")
	if err := os.MkdirAll(otherSub, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(otherSub, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	resolved, err := ResolveTargetPath(link + "/../new")
	if err != nil {
		t.Fatalf("ResolveTargetPath symlink dotdot: %v", err)
	}
	physicalBase, err := ResolveExistingDir(base)
	if err != nil {
		t.Fatal(err)
	}
	if resolved != filepath.Join(physicalBase, "other", "new") {
		t.Fatalf("resolved = %q, want physical sibling under other", resolved)
	}
	if _, err := ResolveTargetPath(base + "/missing/../new"); err == nil {
		t.Fatal("missing component before .. must fail closed")
	}
}

func TestValidateRejectsMalformedBinding(t *testing.T) {
	repo, cwd := newBindingRepo(t)
	stateRoot := filepath.Join(t.TempDir(), "state")
	binding, err := Capture(Options{WorkDir: repo, Cwd: cwd, StateRoot: stateRoot, Prompt: []byte("prompt")})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		mutate func(*Binding)
	}{
		{name: "schema", mutate: func(b *Binding) { b.SchemaVersion = "other" }},
		{name: "relative workdir", mutate: func(b *Binding) { b.WorkDir = "relative" }},
		{name: "bad head", mutate: func(b *Binding) { b.WorkDirHeadSHA = "abc" }},
		{name: "bad diff hash", mutate: func(b *Binding) { b.WorkDirDiffSHA256 = "abc" }},
		{name: "bad prompt hash", mutate: func(b *Binding) { b.PromptSHA256 = "abc" }},
		{name: "relative runs dir", mutate: func(b *Binding) { b.RunsDir = "runs" }},
		{name: "duplicate instruction file", mutate: func(b *Binding) { b.InstructionFiles = append(b.InstructionFiles, b.InstructionFiles[0]) }},
		{name: "missing instruction file with hash", mutate: func(b *Binding) {
			b.InstructionFiles[0].Exists = false
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mutated := binding
			mutated.InstructionFiles = append([]FileBinding(nil), binding.InstructionFiles...)
			tc.mutate(&mutated)
			if err := Validate(mutated); err == nil {
				t.Fatalf("Validate accepted malformed binding: %+v", mutated)
			}
		})
	}
}

func hasMismatch(mismatches []string, prefix string) bool {
	for _, mismatch := range mismatches {
		if strings.HasPrefix(mismatch, prefix) {
			return true
		}
	}
	return false
}
