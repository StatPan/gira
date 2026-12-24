// Package runbinding captures and compares the local filesystem and git state
// that a prepared Gira run is bound to. A preview can record a Binding and an
// apply can re-capture it after the final remote lookup, before any run state
// is written or any process is started, so local HEAD, tracked-file, AGENTS.md,
// prompt, or state-storage changes cannot silently reuse the preview.
//
// Capture reads the tracked diff from the repository top level with
// config-independent options, pins it to the captured commit with a final HEAD
// recheck, strips inherited GIT_* variables, and revalidates regular
// instruction files before returning, so the caller environment or a file
// mutation during capture cannot redirect or stale the binding.
//
// The package has no Gira-internal dependencies. External tools such as Health
// can import it directly to reuse the same copy checks, or read the JSON
// binding emitted as "local_binding" by `gira run start --verify-local
// --dry-run --json` and compare it with Capture.
package runbinding

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// SchemaVersion is the JSON schema emitted for a Binding.
const SchemaVersion = "gira-run-local-binding/v1"

// Test hooks used by package tests to simulate filesystem or git mutations at
// precise points. They are no-ops in production.
var (
	afterInstructionSnapshot   = func() {}
	afterHeadResolved          = func() {}
	duringInstructionRecheck   = func() {}
	afterRuntimeRecheck        = func() {}
	beforeFinalRuntimeRecheck  = func() {}
	afterFinalRuntimeRecheck   = func() {}
	beforeLastInstructionCheck = func() {}
	beforeFinalDirectState     = func() {}
)

// FileBinding records one instruction file resolved upward from a source root.
type FileBinding struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Path   string `json:"path,omitempty"`
	Exists bool   `json:"exists"`
	SHA256 string `json:"sha256,omitempty"`
}

// Binding is the local state pinned by a run start preview.
type Binding struct {
	SchemaVersion     string        `json:"schema_version"`
	WorkDir           string        `json:"work_dir"`
	WorkDirHeadSHA    string        `json:"workdir_head_sha"`
	WorkDirTopLevel   string        `json:"workdir_top_level"`
	WorkDirDiffSHA256 string        `json:"workdir_diff_sha256"`
	InstructionFiles  []FileBinding `json:"instruction_files"`
	StateRoot         string        `json:"state_root"`
	RunsDir           string        `json:"runs_dir"`
	PromptSHA256      string        `json:"prompt_sha256"`

	workDirInfo os.FileInfo
}

// Options controls Capture.
type Options struct {
	WorkDir              string
	Cwd                  string
	StateRoot            string
	Prompt               []byte
	InstructionFileNames []string
}

// CompareOptions controls Compare.
type CompareOptions struct {
	// IgnorePrompt skips PromptSHA256. External copy checks that do not have
	// the generated prompt bytes can set this while still comparing local
	// HEAD, tracked changes, instruction files, and storage paths.
	IgnorePrompt bool
}

// Capture resolves the physical work directory, git HEAD and tracked diff,
// instruction files found upward from cwd and workdir, physical state root and
// runs directory, and prompt digest.
func Capture(opts Options) (Binding, error) {
	workDir, err := ResolveExistingDir(opts.WorkDir)
	if err != nil {
		return Binding{}, fmt.Errorf("resolve workdir: %w", err)
	}
	workDirInfo, err := os.Stat(workDir)
	if err != nil {
		return Binding{}, fmt.Errorf("inspect workdir: %w", err)
	}
	if !workDirInfo.IsDir() {
		return Binding{}, fmt.Errorf("workdir %q is not a directory", workDir)
	}
	cwd := opts.Cwd
	if cwd == "" {
		cwd, err = os.Getwd()
		if err != nil {
			return Binding{}, fmt.Errorf("resolve cwd: %w", err)
		}
	}
	cwd, err = ResolveExistingDir(cwd)
	if err != nil {
		return Binding{}, fmt.Errorf("resolve cwd: %w", err)
	}
	// Read instruction files before the final git and storage capture. If the
	// instruction read is slow or blocked, any HEAD, tracked-file, or storage
	// change made meanwhile is included in the returned binding and therefore
	// caught by the preview comparison instead of being hidden behind an
	// earlier snapshot.
	names := opts.InstructionFileNames
	if len(names) == 0 {
		names = []string{"AGENTS.md"}
	}
	sources := []struct {
		name string
		dir  string
	}{
		{name: "cwd", dir: cwd},
		{name: "workdir", dir: workDir},
	}
	readInstructions := func() ([]FileBinding, error) {
		files := make([]FileBinding, 0, len(names)*len(sources))
		for _, source := range sources {
			for _, fileName := range names {
				captured, err := captureInstructionFiles(source.name, source.dir, fileName)
				if err != nil {
					return nil, err
				}
				files = append(files, captured...)
			}
		}
		return files, nil
	}
	files, err := readInstructions()
	if err != nil {
		return Binding{}, err
	}
	afterInstructionSnapshot()
	head, err := gitOutput(workDir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return Binding{}, fmt.Errorf("resolve workdir git HEAD: %w", err)
	}
	headSHA := strings.ToLower(trimGitOutputLine(head))
	if !isGitSHA(headSHA) {
		return Binding{}, fmt.Errorf("workdir git HEAD %q is not a full commit SHA", headSHA)
	}
	afterHeadResolved()
	topLevel, err := gitOutput(workDir, "rev-parse", "--show-toplevel")
	if err != nil {
		return Binding{}, fmt.Errorf("resolve workdir git top level: %w", err)
	}
	topLevelPath, err := ResolveExistingDir(trimGitOutputLine(topLevel))
	if err != nil {
		return Binding{}, fmt.Errorf("resolve workdir git top level: %w", err)
	}
	if err := rejectHiddenIndexFlags(topLevelPath); err != nil {
		return Binding{}, err
	}
	// Diff against the captured commit rather than the symbolic name HEAD so a
	// commit made by another process during the git subprocess sequence cannot
	// keep the old HEAD with an empty diff. Both the worktree diff and the
	// staged index diff are bound, and submodule ignoring is explicitly
	// disabled.
	diffDigest, err := captureTrackedDiffDigest(topLevelPath, headSHA)
	if err != nil {
		return Binding{}, fmt.Errorf("resolve workdir tracked diff: %w", err)
	}
	initialEntries, err := gitOutput(topLevelPath, "ls-files", "-s", "-z")
	if err != nil {
		return Binding{}, fmt.Errorf("inspect tracked entries: %w", err)
	}
	directDigest, err := directTrackedStateDigest(topLevelPath, initialEntries)
	if err != nil {
		return Binding{}, fmt.Errorf("capture direct tracked state: %w", err)
	}
	directBindingDigest, err := directTrackedBindingDigest(topLevelPath, initialEntries)
	if err != nil {
		return Binding{}, fmt.Errorf("capture direct tracked binding: %w", err)
	}
	initialBindingMetadataDigest, err := directTrackedBindingMetadataDigest(topLevelPath, initialEntries)
	if err != nil {
		return Binding{}, fmt.Errorf("capture tracked binding metadata: %w", err)
	}
	combinedDiffDigest := combineTrackedDigests(diffDigest, directBindingDigest)
	stateRoot, err := ResolveTargetPath(opts.StateRoot)
	if err != nil {
		return Binding{}, fmt.Errorf("resolve state root: %w", err)
	}
	runsDir, err := ResolveTargetPath(filepath.Join(stateRoot, "runs"))
	if err != nil {
		return Binding{}, fmt.Errorf("resolve runs directory: %w", err)
	}
	// Instruction files must still match the snapshot taken at the start; a
	// file replaced between its read and the end of capture must not be
	// accepted with the earlier content digest.
	duringInstructionRecheck()
	finalFiles, err := readInstructions()
	if err != nil {
		return Binding{}, err
	}
	if !sameInstructionBindings(files, finalFiles) {
		return Binding{}, fmt.Errorf("instruction files changed during capture; retry")
	}
	files = finalFiles
	// The instruction recheck can be slow (for example when an instruction file
	// is large), so re-read and revalidate HEAD, the tracked diff, and the
	// original storage expressions after it completes.
	lastEntries := initialEntries
	checkDirectPointers := func() error {
		directHead, err := resolveHeadDirect(topLevelPath)
		if err != nil {
			return fmt.Errorf("recheck workdir git HEAD directly: %w", err)
		}
		if directHead != headSHA {
			return fmt.Errorf("workdir git HEAD changed from %s to %s during capture; retry", headSHA, directHead)
		}
		resolvedWorkDir, err := ResolveExistingDir(workDir)
		if err != nil {
			return fmt.Errorf("recheck workdir: %w", err)
		}
		if resolvedWorkDir != workDir {
			return fmt.Errorf("workdir changed from %q to %q during capture; retry", workDir, resolvedWorkDir)
		}
		currentInfo, err := os.Stat(workDir)
		if err != nil {
			return fmt.Errorf("recheck workdir: %w", err)
		}
		if !currentInfo.IsDir() || !os.SameFile(workDirInfo, currentInfo) {
			return fmt.Errorf("workdir identity changed during capture; retry")
		}
		recheckStateRoot, err := ResolveTargetPath(opts.StateRoot)
		if err != nil {
			return fmt.Errorf("recheck state root: %w", err)
		}
		if recheckStateRoot != stateRoot {
			return fmt.Errorf("state root changed from %q to %q during capture; retry", stateRoot, recheckStateRoot)
		}
		recheckRunsDir, err := ResolveTargetPath(filepath.Join(recheckStateRoot, "runs"))
		if err != nil {
			return fmt.Errorf("recheck runs directory: %w", err)
		}
		if recheckRunsDir != runsDir {
			return fmt.Errorf("runs directory changed from %q to %q during capture; retry", runsDir, recheckRunsDir)
		}
		return nil
	}
	checkDirectState := func() error {
		if directNow, err := directTrackedStateDigest(topLevelPath, lastEntries); err != nil {
			return fmt.Errorf("recheck direct tracked state: %w", err)
		} else if directNow != directDigest {
			return fmt.Errorf("direct tracked changes changed during capture; retry")
		}
		return checkDirectPointers()
	}
	checkRuntimeConsistency := func() error {
		headOutput, err := gitOutput(workDir, "rev-parse", "--verify", "HEAD")
		if err != nil {
			return fmt.Errorf("recheck workdir git HEAD: %w", err)
		}
		headValue := strings.ToLower(trimGitOutputLine(headOutput))
		if headValue != headSHA {
			return fmt.Errorf("workdir git HEAD changed from %s to %s during capture; retry", headSHA, headValue)
		}
		topOutput, err := gitOutput(workDir, "rev-parse", "--show-toplevel")
		if err != nil {
			return fmt.Errorf("recheck workdir git top level: %w", err)
		}
		recheckTopLevelPath, err := ResolveExistingDir(trimGitOutputLine(topOutput))
		if err != nil {
			return fmt.Errorf("recheck workdir git top level: %w", err)
		}
		if recheckTopLevelPath != topLevelPath {
			return fmt.Errorf("workdir git top level changed from %q to %q during capture; retry", topLevelPath, recheckTopLevelPath)
		}
		if err := rejectHiddenIndexFlags(recheckTopLevelPath); err != nil {
			return err
		}
		recheckDiffDigest, err := captureTrackedDiffDigest(recheckTopLevelPath, headSHA)
		if err != nil {
			return fmt.Errorf("recheck workdir tracked diff: %w", err)
		}
		if recheckDiffDigest != diffDigest {
			return fmt.Errorf("workdir tracked changes changed during capture; retry")
		}
		entries, err := gitOutput(topLevelPath, "ls-files", "-s", "-z")
		if err != nil {
			return fmt.Errorf("recheck tracked entries: %w", err)
		}
		lastEntries = entries
		return checkDirectState()
	}
	if err := checkRuntimeConsistency(); err != nil {
		return Binding{}, err
	}
	afterRuntimeRecheck()
	// Revalidate the instruction snapshot after the final git and storage
	// operations so an instruction-file change made during those reads cannot
	// leave a stale digest.
	lastFiles, err := readInstructions()
	if err != nil {
		return Binding{}, err
	}
	if !sameInstructionBindings(files, lastFiles) {
		return Binding{}, fmt.Errorf("instruction files changed during capture; retry")
	}
	files = lastFiles
	beforeFinalRuntimeRecheck()
	if err := checkRuntimeConsistency(); err != nil {
		return Binding{}, err
	}
	afterFinalRuntimeRecheck()
	finalInstructionFiles, err := readInstructions()
	if err != nil {
		return Binding{}, err
	}
	if !sameInstructionBindings(files, finalInstructionFiles) {
		return Binding{}, fmt.Errorf("instruction files changed during capture; retry")
	}
	files = finalInstructionFiles
	metadataDigest, err := directTrackedMetadataDigest(topLevelPath, lastEntries)
	if err != nil {
		return Binding{}, fmt.Errorf("capture tracked metadata: %w", err)
	}
	beforeFinalDirectState()
	if err := checkDirectState(); err != nil {
		return Binding{}, err
	}
	beforeLastInstructionCheck()
	lastInstructionFiles, err := readInstructions()
	if err != nil {
		return Binding{}, err
	}
	if !sameInstructionBindings(files, lastInstructionFiles) {
		return Binding{}, fmt.Errorf("instruction files changed during capture; retry")
	}
	files = lastInstructionFiles
	metadataAfterInstructions, err := directTrackedMetadataDigest(topLevelPath, lastEntries)
	if err != nil {
		return Binding{}, fmt.Errorf("recheck tracked metadata: %w", err)
	}
	if metadataAfterInstructions != metadataDigest {
		return Binding{}, fmt.Errorf("tracked changes changed during capture; retry")
	}
	finalBindingMetadataDigest, err := directTrackedBindingMetadataDigest(topLevelPath, lastEntries)
	if err != nil {
		return Binding{}, fmt.Errorf("recheck tracked binding metadata: %w", err)
	}
	if finalBindingMetadataDigest != initialBindingMetadataDigest {
		return Binding{}, fmt.Errorf("tracked changes changed during capture; retry")
	}
	if err := checkDirectPointers(); err != nil {
		return Binding{}, err
	}
	binding := Binding{
		SchemaVersion:     SchemaVersion,
		WorkDir:           workDir,
		WorkDirHeadSHA:    headSHA,
		WorkDirTopLevel:   topLevelPath,
		WorkDirDiffSHA256: combinedDiffDigest,
		InstructionFiles:  files,
		StateRoot:         stateRoot,
		RunsDir:           runsDir,
		PromptSHA256:      sha256Hex(opts.Prompt),
		workDirInfo:       workDirInfo,
	}
	return binding, nil
}

// MatchesWorkDir reports whether info identifies the same physical directory
// captured as WorkDir. Bindings decoded from JSON do not carry filesystem
// identity and return false.
func (b Binding) MatchesWorkDir(info os.FileInfo) bool {
	return b.workDirInfo != nil && info != nil && os.SameFile(b.workDirInfo, info)
}

func captureTrackedDiffDigest(topLevelPath, headSHA string) (string, error) {
	baseArgs := []string{
		"diff",
		"--no-ext-diff",
		"--no-textconv",
		"--no-relative",
		"--no-color",
		"--no-renames",
		"--binary",
		"--unified=3",
		"--src-prefix=a/",
		"--dst-prefix=b/",
		"--ignore-submodules=none",
		"--submodule=short",
	}
	worktree, err := gitOutput(topLevelPath, append(append([]string(nil), baseArgs...), headSHA)...)
	if err != nil {
		return "", fmt.Errorf("worktree diff: %w", err)
	}
	if err := rejectDirtySubmodulesStatus(topLevelPath); err != nil {
		return "", err
	}
	staged, err := gitOutput(topLevelPath, append(append([]string(nil), baseArgs...), "--cached", headSHA)...)
	if err != nil {
		return "", fmt.Errorf("staged diff: %w", err)
	}
	var combined bytes.Buffer
	fmt.Fprintf(&combined, "worktree\x00%d\x00", len(worktree))
	combined.Write(worktree)
	fmt.Fprintf(&combined, "staged\x00%d\x00", len(staged))
	combined.Write(staged)
	return sha256Hex(combined.Bytes()), nil
}

func combineTrackedDigests(diffDigest, directDigest string) string {
	h := sha256.New()
	writeDigestChunk(h, "gitdiff\x00", []byte(diffDigest))
	writeDigestChunk(h, "direct\x00", []byte(directDigest))
	return hex.EncodeToString(h.Sum(nil))
}

func captureTrackedBindingDigest(topLevelPath, headSHA string) (string, error) {
	diffDigest, err := captureTrackedDiffDigest(topLevelPath, headSHA)
	if err != nil {
		return "", err
	}
	entries, err := gitOutput(topLevelPath, "ls-files", "-s", "-z")
	if err != nil {
		return "", fmt.Errorf("inspect tracked entries: %w", err)
	}
	directDigest, err := directTrackedBindingDigest(topLevelPath, entries)
	if err != nil {
		return "", fmt.Errorf("capture direct tracked binding: %w", err)
	}
	return combineTrackedDigests(diffDigest, directDigest), nil
}

func rejectDirtySubmodulesStatus(topLevelPath string) error {
	output, err := gitOutput(topLevelPath, "status", "--porcelain=2", "--ignore-submodules=none", "-z")
	if err != nil {
		return fmt.Errorf("inspect submodule working trees: %w", err)
	}
	skipRenameSource := false
	for _, record := range bytes.Split(output, []byte{0}) {
		if skipRenameSource {
			skipRenameSource = false
			continue
		}
		if len(record) == 0 {
			continue
		}
		parts := strings.SplitN(string(record), " ", 4)
		if len(parts) > 0 && parts[0] == "2" {
			skipRenameSource = true
		}
		if len(parts) < 3 || (parts[0] != "1" && parts[0] != "2") || !strings.HasPrefix(parts[2], "S") {
			continue
		}
		sub := parts[2]
		if len(sub) >= 4 && (sub[2] != '.' || sub[3] != '.') {
			return fmt.Errorf("dirty submodule working tree detected (%s); clean or commit submodule changes before using local binding", sub)
		}
	}
	return nil
}

func sameInstructionBindings(a, b []FileBinding) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func captureInstructionFiles(source, dir, name string) ([]FileBinding, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("instruction file name is empty")
	}
	var files []FileBinding
	current := dir
	for {
		candidate := filepath.Join(current, name)
		if _, err := os.Lstat(candidate); err == nil {
			file, err := captureInstructionCandidate(source, candidate)
			if err != nil {
				return nil, err
			}
			relative, relErr := filepath.Rel(dir, candidate)
			if relErr != nil {
				return nil, fmt.Errorf("resolve instruction file name for %q: %w", candidate, relErr)
			}
			file.Name = filepath.ToSlash(relative)
			files = append(files, file)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("inspect %s instruction file %q: %w", source, candidate, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	if len(files) == 0 {
		return []FileBinding{{Source: source, Name: name, Exists: false}}, nil
	}
	return files, nil
}

func captureInstructionCandidate(source, candidate string) (FileBinding, error) {
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return FileBinding{}, fmt.Errorf("resolve %s instruction file %q: %w", source, candidate, err)
	}
	first, err := readRegularInstructionFile(resolved)
	if err != nil {
		return FileBinding{}, fmt.Errorf("read %s instruction file %q: %w", source, resolved, err)
	}
	second, err := readRegularInstructionFile(resolved)
	if err != nil {
		return FileBinding{}, fmt.Errorf("recheck %s instruction file %q: %w", source, resolved, err)
	}
	if !os.SameFile(first.info, second.info) || !bytes.Equal(first.data, second.data) {
		return FileBinding{}, fmt.Errorf("%s instruction file %q changed while it was read; retry", source, resolved)
	}
	finalResolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return FileBinding{}, fmt.Errorf("recheck %s instruction file %q: %w", source, candidate, err)
	}
	if finalResolved != resolved {
		return FileBinding{}, fmt.Errorf("%s instruction file %q now resolves to %q; retry", source, candidate, finalResolved)
	}
	currentInfo, err := os.Stat(resolved)
	if err != nil {
		return FileBinding{}, fmt.Errorf("recheck %s instruction file %q: %w", source, resolved, err)
	}
	if !currentInfo.Mode().IsRegular() || !os.SameFile(second.info, currentInfo) {
		return FileBinding{}, fmt.Errorf("%s instruction file %q changed while it was read; retry", source, resolved)
	}
	return FileBinding{
		Source: source,
		Name:   filepath.Base(candidate),
		Path:   resolved,
		Exists: true,
		SHA256: sha256Hex(second.data),
	}, nil
}

type instructionSnapshot struct {
	info os.FileInfo
	data []byte
}

func readRegularInstructionFile(path string) (instructionSnapshot, error) {
	pre, err := os.Stat(path)
	if err != nil {
		return instructionSnapshot{}, err
	}
	if !pre.Mode().IsRegular() {
		return instructionSnapshot{}, fmt.Errorf("not a regular file (%s)", pre.Mode())
	}
	file, err := openInstructionFileNonblocking(path)
	if err != nil {
		return instructionSnapshot{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return instructionSnapshot{}, err
	}
	if !info.Mode().IsRegular() {
		return instructionSnapshot{}, fmt.Errorf("not a regular file (%s)", info.Mode())
	}
	if !os.SameFile(pre, info) {
		return instructionSnapshot{}, fmt.Errorf("file changed before it was opened")
	}
	data, err := io.ReadAll(file)
	if err != nil {
		return instructionSnapshot{}, err
	}
	after, err := file.Stat()
	if err != nil {
		return instructionSnapshot{}, err
	}
	if !after.Mode().IsRegular() || !os.SameFile(info, after) {
		return instructionSnapshot{}, fmt.Errorf("file changed while it was read")
	}
	return instructionSnapshot{info: info, data: data}, nil
}

func trimGitOutputLine(data []byte) string {
	// Strip only Git's single output terminator newline. Repository paths may
	// legitimately end in whitespace, including a carriage return on Unix.
	return strings.TrimSuffix(string(data), "\n")
}

// rejectHiddenIndexFlags fails closed on assume-unchanged and skip-worktree
// entries because git diff can omit their working-tree edits, which would
// otherwise let a changed tracked file reuse a clean binding.
func rejectHiddenIndexFlags(topLevel string) error {
	unmerged, err := gitOutput(topLevel, "ls-files", "-u", "-z")
	if err != nil {
		return fmt.Errorf("inspect unmerged index entries: %w", err)
	}
	for _, entry := range strings.Split(string(unmerged), "\x00") {
		if entry != "" {
			return fmt.Errorf("unmerged index entry %q is not supported by --verify-local; resolve or abort the merge before using local binding", entry)
		}
	}
	output, err := gitOutput(topLevel, "ls-files", "-v", "-z")
	if err != nil {
		return fmt.Errorf("inspect tracked index flags: %w", err)
	}
	for _, entry := range strings.Split(string(output), "\x00") {
		if entry == "" {
			continue
		}
		if len(entry) < 2 || entry[1] != ' ' {
			return fmt.Errorf("inspect tracked index flags: malformed ls-files entry %q", entry)
		}
		tag := entry[0]
		if tag != 'S' && (tag < 'a' || tag > 'z') {
			continue
		}
		label := "assume-unchanged"
		if tag == 'S' || tag == 's' {
			label = "skip-worktree"
		}
		return fmt.Errorf("tracked path %q has git index flag %s; clear it before using --verify-local so hidden edits cannot bypass the binding", entry[2:], label)
	}
	return nil
}

func gitOutput(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = gitEnvironment()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		message := strings.TrimSpace(stderr.String())
		if message != "" {
			return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, message)
		}
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return stdout.Bytes(), nil
}

// gitEnvironment drops inherited GIT_* variables so the capture cannot be
// redirected to another repository, index, work tree, or config by the caller
// environment. Git options that could hide or rewrite the tracked diff are
// also passed explicitly to git diff.
func gitEnvironment() []string {
	env := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	config := [][2]string{
		{"core.quotepath", "false"},
		{"diff.algorithm", "myers"},
		{"diff.indentHeuristic", "false"},
		{"diff.interHunkContext", "0"},
		{"diff.context", "3"},
		{"diff.suppressBlankEmpty", "false"},
		{"diff.renames", "false"},
		{"diff.relative", "false"},
		{"diff.submodule", "short"},
	}
	env = append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", len(config)))
	for i, pair := range config {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, pair[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, pair[1]))
	}
	return env
}

// ResolveTargetPath returns the absolute physical path for an existing or
// not-yet-created location. Existing components are resolved through symlinks
// in order; a missing component begins an unresolved tail that must not contain
// "..", so a symlink followed by ".." follows the physical target and a missing
// component before ".." fails closed.
func ResolveTargetPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("path is empty")
	}
	raw := path
	if !filepath.IsAbs(raw) {
		wd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", path, err)
		}
		physicalWD, err := ResolveExistingDir(wd)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", path, err)
		}
		raw = physicalWD + string(os.PathSeparator) + raw
	}
	volume := filepath.VolumeName(raw)
	rest := raw[len(volume):]
	current := volume + string(os.PathSeparator)
	if volume == "" {
		current = string(os.PathSeparator)
	}
	missing := false
	tail := []string{}
	for _, part := range splitPathComponents(rest) {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if missing {
				return "", fmt.Errorf("path %q contains .. after a missing component", path)
			}
			current = filepath.Dir(current)
			continue
		}
		if missing {
			tail = append(tail, part)
			continue
		}
		candidate := filepath.Join(current, part)
		if _, err := os.Lstat(candidate); err != nil {
			if os.IsNotExist(err) {
				missing = true
				tail = append(tail, part)
				continue
			}
			return "", fmt.Errorf("inspect %q: %w", candidate, err)
		}
		resolved, err := filepath.EvalSymlinks(candidate)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", candidate, err)
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return "", fmt.Errorf("inspect %q: %w", resolved, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("path %q traverses non-directory %q", path, resolved)
		}
		current = resolved
	}
	result := current
	for _, part := range tail {
		result = filepath.Join(result, part)
	}
	return filepath.Clean(result), nil
}

// ResolveExistingDir returns the physical absolute path of an existing directory.
func ResolveExistingDir(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("path is empty")
	}
	resolved, err := ResolveTargetPath(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", path)
	}
	return resolved, nil
}

func splitPathComponents(rest string) []string {
	parts := []string{}
	start := 0
	for i := 0; i < len(rest); i++ {
		if os.IsPathSeparator(rest[i]) {
			if i > start {
				parts = append(parts, rest[start:i])
			}
			start = i + 1
		}
	}
	if start < len(rest) {
		parts = append(parts, rest[start:])
	}
	return parts
}

// Validate checks the structural integrity of a Binding.
func Validate(b Binding) error {
	if b.SchemaVersion != SchemaVersion {
		return fmt.Errorf("schema_version is %q, want %q", b.SchemaVersion, SchemaVersion)
	}
	for _, field := range []struct {
		name  string
		value string
	}{
		{name: "work_dir", value: b.WorkDir},
		{name: "workdir_top_level", value: b.WorkDirTopLevel},
		{name: "state_root", value: b.StateRoot},
		{name: "runs_dir", value: b.RunsDir},
	} {
		if !filepath.IsAbs(field.value) {
			return fmt.Errorf("%s %q is not an absolute path", field.name, field.value)
		}
	}
	if !isGitSHA(b.WorkDirHeadSHA) {
		return fmt.Errorf("workdir_head_sha %q is not a full commit SHA", b.WorkDirHeadSHA)
	}
	if !isSHA256(b.WorkDirDiffSHA256) {
		return fmt.Errorf("workdir_diff_sha256 %q is not a SHA-256 hex digest", b.WorkDirDiffSHA256)
	}
	if !isSHA256(b.PromptSHA256) {
		return fmt.Errorf("prompt_sha256 %q is not a SHA-256 hex digest", b.PromptSHA256)
	}
	seen := map[string]bool{}
	for i, file := range b.InstructionFiles {
		if strings.TrimSpace(file.Source) == "" || strings.TrimSpace(file.Name) == "" {
			return fmt.Errorf("instruction_files[%d] is missing source or name", i)
		}
		key := file.Source + "\x00" + file.Name
		if seen[key] {
			return fmt.Errorf("instruction_files[%d] duplicates %s:%s", i, file.Source, file.Name)
		}
		seen[key] = true
		if file.Exists {
			if !filepath.IsAbs(file.Path) {
				return fmt.Errorf("instruction_files[%d].path %q is not absolute", i, file.Path)
			}
			if !isSHA256(file.SHA256) {
				return fmt.Errorf("instruction_files[%d].sha256 %q is not a SHA-256 hex digest", i, file.SHA256)
			}
		} else if file.SHA256 != "" {
			return fmt.Errorf("instruction_files[%d] is missing but has a sha256", i)
		}
	}
	return nil
}

// Compare returns human-readable mismatches between the previewed binding and
// the current binding. It returns an empty slice when they match.
func Compare(expected, current Binding, opts CompareOptions) []string {
	mismatches := []string{}
	addString := func(field, previewValue, currentValue string) {
		if previewValue != currentValue {
			mismatches = append(mismatches, fmt.Sprintf("%s preview=%q current=%q", field, previewValue, currentValue))
		}
	}
	addString("schema_version", expected.SchemaVersion, current.SchemaVersion)
	addString("work_dir", expected.WorkDir, current.WorkDir)
	addString("workdir_head_sha", expected.WorkDirHeadSHA, current.WorkDirHeadSHA)
	addString("workdir_top_level", expected.WorkDirTopLevel, current.WorkDirTopLevel)
	addString("workdir_diff_sha256", expected.WorkDirDiffSHA256, current.WorkDirDiffSHA256)
	addString("state_root", expected.StateRoot, current.StateRoot)
	addString("runs_dir", expected.RunsDir, current.RunsDir)
	if !opts.IgnorePrompt {
		addString("prompt_sha256", expected.PromptSHA256, current.PromptSHA256)
	}
	mismatches = append(mismatches, compareInstructionFiles(expected.InstructionFiles, current.InstructionFiles)...)
	return mismatches
}

func compareInstructionFiles(expected, current []FileBinding) []string {
	mismatches := []string{}
	expectedMap := map[string]FileBinding{}
	currentMap := map[string]FileBinding{}
	keys := []string{}
	addKey := func(key string) {
		if !containsString(keys, key) {
			keys = append(keys, key)
		}
	}
	for _, file := range expected {
		key := file.Source + ":" + file.Name
		expectedMap[key] = file
		addKey(key)
	}
	for _, file := range current {
		key := file.Source + ":" + file.Name
		currentMap[key] = file
		addKey(key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		previewFile, previewOK := expectedMap[key]
		currentFile, currentOK := currentMap[key]
		if !previewOK {
			mismatches = append(mismatches, fmt.Sprintf("instruction_files[%s] preview=<missing> current.exists=%t current.path=%q current.sha256=%q", key, currentFile.Exists, currentFile.Path, currentFile.SHA256))
			continue
		}
		if !currentOK {
			mismatches = append(mismatches, fmt.Sprintf("instruction_files[%s] preview.exists=%t preview.path=%q preview.sha256=%q current=<missing>", key, previewFile.Exists, previewFile.Path, previewFile.SHA256))
			continue
		}
		if previewFile.Exists != currentFile.Exists {
			mismatches = append(mismatches, fmt.Sprintf("instruction_files[%s].exists preview=%t current=%t", key, previewFile.Exists, currentFile.Exists))
		}
		if previewFile.Path != currentFile.Path {
			mismatches = append(mismatches, fmt.Sprintf("instruction_files[%s].path preview=%q current=%q", key, previewFile.Path, currentFile.Path))
		}
		if previewFile.SHA256 != currentFile.SHA256 {
			mismatches = append(mismatches, fmt.Sprintf("instruction_files[%s].sha256 preview=%q current=%q", key, previewFile.SHA256, currentFile.SHA256))
		}
	}
	return mismatches
}

func containsString(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func isSHA256(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func isGitSHA(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
