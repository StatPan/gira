// Package runbinding captures and compares the local filesystem and git state
// that a prepared Gira run is bound to. A preview can record a Binding and an
// apply can re-capture it after the final remote lookup, before any run state
// is written or any process is started, so local HEAD, tracked-file, AGENTS.md,
// prompt, or state-storage changes cannot silently reuse the preview.
//
// Capture reads the tracked diff from the repository top level with
// config-independent options and strips inherited GIT_* variables so the
// caller environment cannot redirect the binding to another checkout.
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
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// SchemaVersion is the JSON schema emitted for a Binding.
const SchemaVersion = "gira-run-local-binding/v1"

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
	files := make([]FileBinding, 0, len(names)*2)
	for _, source := range []struct {
		name string
		dir  string
	}{
		{name: "cwd", dir: cwd},
		{name: "workdir", dir: workDir},
	} {
		for _, fileName := range names {
			file, err := captureInstructionFile(source.name, source.dir, fileName)
			if err != nil {
				return Binding{}, err
			}
			files = append(files, file)
		}
	}
	head, err := gitOutput(workDir, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return Binding{}, fmt.Errorf("resolve workdir git HEAD: %w", err)
	}
	headSHA := strings.ToLower(trimGitOutputLine(head))
	if !isGitSHA(headSHA) {
		return Binding{}, fmt.Errorf("workdir git HEAD %q is not a full commit SHA", headSHA)
	}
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
	diff, err := gitOutput(topLevelPath, "diff", "--no-ext-diff", "--no-textconv", "--no-relative", "--no-color", "--no-renames", "--binary", "HEAD")
	if err != nil {
		return Binding{}, fmt.Errorf("resolve workdir tracked diff: %w", err)
	}
	stateRoot, err := ResolveTargetPath(opts.StateRoot)
	if err != nil {
		return Binding{}, fmt.Errorf("resolve state root: %w", err)
	}
	runsDir, err := ResolveTargetPath(filepath.Join(stateRoot, "runs"))
	if err != nil {
		return Binding{}, fmt.Errorf("resolve runs directory: %w", err)
	}
	binding := Binding{
		SchemaVersion:     SchemaVersion,
		WorkDir:           workDir,
		WorkDirHeadSHA:    headSHA,
		WorkDirTopLevel:   topLevelPath,
		WorkDirDiffSHA256: sha256Hex(diff),
		InstructionFiles:  files,
		StateRoot:         stateRoot,
		RunsDir:           runsDir,
		PromptSHA256:      sha256Hex(opts.Prompt),
	}
	return binding, nil
}

func captureInstructionFile(source, dir, name string) (FileBinding, error) {
	if strings.TrimSpace(name) == "" {
		return FileBinding{}, fmt.Errorf("instruction file name is empty")
	}
	current := dir
	for {
		candidate := filepath.Join(current, name)
		if _, err := os.Lstat(candidate); err == nil {
			resolved, err := filepath.EvalSymlinks(candidate)
			if err != nil {
				return FileBinding{}, fmt.Errorf("resolve %s instruction file %q: %w", source, candidate, err)
			}
			info, err := os.Stat(resolved)
			if err != nil {
				return FileBinding{}, fmt.Errorf("inspect %s instruction file %q: %w", source, resolved, err)
			}
			if info.IsDir() {
				return FileBinding{}, fmt.Errorf("%s instruction file %q is a directory", source, resolved)
			}
			content, err := os.ReadFile(resolved)
			if err != nil {
				return FileBinding{}, fmt.Errorf("read %s instruction file %q: %w", source, resolved, err)
			}
			return FileBinding{
				Source: source,
				Name:   name,
				Path:   resolved,
				Exists: true,
				SHA256: sha256Hex(content),
			}, nil
		} else if !os.IsNotExist(err) {
			return FileBinding{}, fmt.Errorf("inspect %s instruction file %q: %w", source, candidate, err)
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return FileBinding{Source: source, Name: name, Exists: false}, nil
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
	return append(env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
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
