package runbinding

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

func resolveGitDir(topLevel string) (string, error) {
	dotGit := filepath.Join(topLevel, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return dotGit, nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(dotGit)
		if err != nil {
			return "", err
		}
		resolvedInfo, err := os.Stat(resolved)
		if err != nil {
			return "", err
		}
		if resolvedInfo.IsDir() {
			return resolved, nil
		}
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, "gitdir: ") {
		return "", fmt.Errorf("%s is not a git directory reference", dotGit)
	}
	dir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir: "))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(topLevel, dir)
	}
	return filepath.Clean(dir), nil
}

func resolveCommonGitDir(gitDir string) string {
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err != nil {
		return gitDir
	}
	dir := strings.TrimSpace(string(data))
	if dir == "" {
		return gitDir
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(gitDir, dir)
	}
	return filepath.Clean(dir)
}

func packedRefSHA(roots []string, ref string) (string, error) {
	for _, root := range roots {
		data, err := os.ReadFile(filepath.Join(root, "packed-refs"))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", err
		}
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "^") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			if fields[1] == ref && isGitSHA(fields[0]) {
				return strings.ToLower(fields[0]), nil
			}
		}
	}
	return "", nil
}

// resolveHeadDirect reads HEAD and its target refs from the git directory
// without spawning a git subprocess, so it can be the final HEAD check after
// all git queries.
func resolveHeadDirect(topLevel string) (string, error) {
	gitDir, err := resolveGitDir(topLevel)
	if err != nil {
		return "", fmt.Errorf("resolve git directory: %w", err)
	}
	commonDir := resolveCommonGitDir(gitDir)
	value, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", fmt.Errorf("read HEAD: %w", err)
	}
	current := strings.TrimSpace(string(value))
	for depth := 0; depth < 8; depth++ {
		if isGitSHA(current) {
			return strings.ToLower(current), nil
		}
		if !strings.HasPrefix(current, "ref: ") {
			return "", fmt.Errorf("unsupported HEAD content %q", current)
		}
		ref := strings.TrimSpace(strings.TrimPrefix(current, "ref: "))
		if ref == "" || strings.HasPrefix(ref, "/") || strings.Contains(ref, "..") {
			return "", fmt.Errorf("invalid HEAD ref %q", ref)
		}
		found := false
		for _, root := range []string{gitDir, commonDir} {
			data, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(ref)))
			if readErr == nil {
				current = strings.TrimSpace(string(data))
				found = true
				break
			}
			if !os.IsNotExist(readErr) {
				return "", fmt.Errorf("read HEAD ref %q: %w", ref, readErr)
			}
		}
		if found {
			continue
		}
		packed, packedErr := packedRefSHA([]string{commonDir, gitDir}, ref)
		if packedErr != nil {
			return "", packedErr
		}
		if packed != "" {
			return packed, nil
		}
		return "", fmt.Errorf("HEAD ref %q was not found", ref)
	}
	return "", fmt.Errorf("HEAD symbolic ref chain is too deep")
}

func writeDigestChunk(h hash.Hash, label string, data []byte) {
	_, _ = io.WriteString(h, label)
	_, _ = fmt.Fprintf(h, "%d\x00", len(data))
	_, _ = h.Write(data)
	_, _ = h.Write([]byte{0})
}

func digestWorktreeEntry(h hash.Hash, fullPath string) error {
	info, err := os.Lstat(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			_, _ = io.WriteString(h, "missing\x00")
			return nil
		}
		return err
	}
	_, _ = fmt.Fprintf(h, "mode=%s\x00", info.Mode().String())
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(fullPath)
		if err != nil {
			return err
		}
		writeDigestChunk(h, "link\x00", []byte(target))
		return nil
	}
	if info.IsDir() {
		return filepath.WalkDir(fullPath, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(fullPath, path)
			if err != nil {
				return err
			}
			if rel == "." {
				return nil
			}
			if rel == ".git" || strings.HasPrefix(rel, ".git"+string(os.PathSeparator)) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			_, _ = fmt.Fprintf(h, "entry=%s\x00", filepath.ToSlash(rel))
			entryPath := filepath.Join(fullPath, rel)
			entryInfo, lstatErr := os.Lstat(entryPath)
			if lstatErr != nil {
				return lstatErr
			}
			_, _ = fmt.Fprintf(h, "entrymode=%s\x00", entryInfo.Mode().String())
			switch {
			case entryInfo.Mode()&os.ModeSymlink != 0:
				target, readErr := os.Readlink(entryPath)
				if readErr != nil {
					return readErr
				}
				writeDigestChunk(h, "entrylink\x00", []byte(target))
			case entryInfo.Mode().IsRegular():
				file, openErr := openInstructionFileNonblocking(entryPath)
				if openErr != nil {
					return openErr
				}
				data, readErr := io.ReadAll(file)
				closeErr := file.Close()
				if readErr != nil {
					return readErr
				}
				if closeErr != nil {
					return closeErr
				}
				sum := sha256.Sum256(data)
				writeDigestChunk(h, "entrycontent\x00", []byte(hex.EncodeToString(sum[:])))
			}
			return nil
		})
	}
	if info.Mode().IsRegular() {
		file, err := openInstructionFileNonblocking(fullPath)
		if err != nil {
			return err
		}
		statInfo, statErr := file.Stat()
		if statErr != nil {
			_ = file.Close()
			return statErr
		}
		if !statInfo.Mode().IsRegular() {
			_ = file.Close()
			return fmt.Errorf("tracked path %q changed to a non-regular file", fullPath)
		}
		data, readErr := io.ReadAll(file)
		closeErr := file.Close()
		if readErr != nil {
			return readErr
		}
		if closeErr != nil {
			return closeErr
		}
		sum := sha256.Sum256(data)
		writeDigestChunk(h, "content\x00", []byte(hex.EncodeToString(sum[:])))
	}
	return nil
}

func hashDirectTrackedState(topLevelPath string, entriesOutput []byte, includeIndex bool) (string, error) {
	gitDir, err := resolveGitDir(topLevelPath)
	if err != nil {
		return "", fmt.Errorf("resolve git directory: %w", err)
	}
	var indexData []byte
	if includeIndex {
		indexData, err = os.ReadFile(filepath.Join(gitDir, "index"))
		if err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("read git index: %w", err)
		}
	}
	h := sha256.New()
	writeDigestChunk(h, "entries\x00", entriesOutput)
	if includeIndex {
		writeDigestChunk(h, "index\x00", indexData)
	}
	for _, raw := range bytes.Split(entriesOutput, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		tab := bytes.IndexByte(raw, '\t')
		if tab < 0 {
			return "", fmt.Errorf("malformed tracked entry %q", raw)
		}
		header := raw[:tab]
		path := string(raw[tab+1:])
		if path == "" || strings.HasPrefix(path, "/") || filepath.IsAbs(path) {
			return "", fmt.Errorf("invalid tracked path %q", path)
		}
		for _, part := range strings.Split(path, "/") {
			if part == ".." {
				return "", fmt.Errorf("invalid tracked path %q", path)
			}
		}
		writeDigestChunk(h, "entry\x00", header)
		fullPath := filepath.Join(topLevelPath, filepath.FromSlash(path))
		if err := digestWorktreeEntry(h, fullPath); err != nil {
			return "", fmt.Errorf("hash tracked path %q: %w", path, err)
		}
		fields := strings.Fields(string(header))
		if len(fields) >= 1 && fields[0] == "160000" {
			subGitDir, gitDirErr := resolveGitDir(fullPath)
			if gitDirErr != nil {
				if os.IsNotExist(gitDirErr) {
					writeDigestChunk(h, "submodule-uninitialized\x00", nil)
				} else {
					return "", fmt.Errorf("resolve submodule git directory %q: %w", path, gitDirErr)
				}
			} else {
				subHead, headErr := resolveHeadDirect(fullPath)
				if headErr != nil {
					writeDigestChunk(h, "subhead-error\x00", []byte(headErr.Error()))
				} else {
					writeDigestChunk(h, "subhead\x00", []byte(subHead))
				}
				if includeIndex {
					subIndex, indexErr := os.ReadFile(filepath.Join(subGitDir, "index"))
					if indexErr != nil {
						if !os.IsNotExist(indexErr) {
							return "", fmt.Errorf("read submodule index %q: %w", path, indexErr)
						}
						writeDigestChunk(h, "subindex-missing\x00", nil)
					} else {
						writeDigestChunk(h, "subindex\x00", subIndex)
					}
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// directTrackedStateDigest hashes the index bytes, tracked entry list, and the
// worktree contents named by that list without invoking git. It detects edits
// made during or after the final git subprocesses.
func directTrackedStateDigest(topLevelPath string, entriesOutput []byte) (string, error) {
	return hashDirectTrackedState(topLevelPath, entriesOutput, true)
}

// Test hook used to simulate a tracked metadata change between the direct
// state scan and the metadata scan that feeds the persisted binding digest.
var afterBindingStateDigest = func() {}

func combineDirectBindingDigests(stateDigest, metadataDigest string) string {
	h := sha256.New()
	writeDigestChunk(h, "state\x00", []byte(stateDigest))
	writeDigestChunk(h, "metadata\x00", []byte(metadataDigest))
	return hex.EncodeToString(h.Sum(nil))
}

// directTrackedBindingDigestWithMetadata hashes tracked entry contents and
// worktree metadata without index stat-cache bytes, returning both the
// persisted digest and the metadata digest used for final consistency checks
// from a single metadata scan.
func directTrackedBindingDigestWithMetadata(topLevelPath string, entriesOutput []byte) (string, string, error) {
	stateDigest, err := hashDirectTrackedState(topLevelPath, entriesOutput, false)
	if err != nil {
		return "", "", err
	}
	afterBindingStateDigest()
	metadataDigest, err := directTrackedBindingMetadataDigest(topLevelPath, entriesOutput)
	if err != nil {
		return "", "", err
	}
	return combineDirectBindingDigests(stateDigest, metadataDigest), metadataDigest, nil
}

// directTrackedBindingDigest hashes the tracked entry contents and worktree
// metadata without index stat-cache bytes, so it can be persisted in a binding
// without false mismatches from index refresh metadata while still detecting
// metadata-only worktree changes such as mtime rewrites.
func directTrackedBindingDigest(topLevelPath string, entriesOutput []byte) (string, error) {
	digest, _, err := directTrackedBindingDigestWithMetadata(topLevelPath, entriesOutput)
	return digest, err
}

func metadataStructSignature(value reflect.Value) string {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return "nil"
		}
		value = value.Elem()
	}
	if !value.IsValid() {
		return ""
	}
	if value.Kind() == reflect.Struct {
		var b strings.Builder
		valueType := value.Type()
		for i := 0; i < value.NumField(); i++ {
			name := valueType.Field(i).Name
			lower := strings.ToLower(name)
			if strings.Contains(lower, "atim") || strings.Contains(lower, "atime") || lower == "lastaccesstime" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte(',')
			}
			b.WriteString(name)
			b.WriteByte('=')
			b.WriteString(metadataStructSignature(value.Field(i)))
		}
		return b.String()
	}
	switch value.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return fmt.Sprintf("%d", value.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return fmt.Sprintf("%d", value.Uint())
	case reflect.String:
		return value.String()
	case reflect.Bool:
		return fmt.Sprintf("%t", value.Bool())
	default:
		return fmt.Sprintf("%v", value.Interface())
	}
}

func metadataSignature(info os.FileInfo) string {
	return fmt.Sprintf("mode=%s,size=%d,mod=%d,sys=%s", info.Mode().String(), info.Size(), info.ModTime().UnixNano(), metadataStructSignature(reflect.ValueOf(info.Sys())))
}

func hashMetadataPath(h hash.Hash, fullPath string, recursive bool) error {
	info, err := os.Lstat(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			_, _ = io.WriteString(h, "missing\x00")
			return nil
		}
		return err
	}
	_, _ = fmt.Fprintf(h, "meta=%s\x00", metadataSignature(info))
	if !recursive || !info.IsDir() {
		return nil
	}
	return filepath.WalkDir(fullPath, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(fullPath, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if rel == ".git" || strings.HasPrefix(rel, ".git"+string(os.PathSeparator)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		entryInfo, lstatErr := os.Lstat(path)
		if lstatErr != nil {
			return lstatErr
		}
		_, _ = fmt.Fprintf(h, "entry=%s\x00%s\x00", filepath.ToSlash(rel), metadataSignature(entryInfo))
		return nil
	})
}

func trackedMetadataDigest(topLevelPath string, entriesOutput []byte, includeIndexes bool) (string, error) {
	h := sha256.New()
	writeDigestChunk(h, "entries\x00", entriesOutput)
	if includeIndexes {
		if gitDir, err := resolveGitDir(topLevelPath); err == nil {
			if indexData, readErr := os.ReadFile(filepath.Join(gitDir, "index")); readErr == nil {
				writeDigestChunk(h, "index\x00", indexData)
			} else if !os.IsNotExist(readErr) {
				return "", fmt.Errorf("read git index metadata: %w", readErr)
			}
		} else {
			return "", fmt.Errorf("resolve git directory metadata: %w", err)
		}
	}
	for _, raw := range bytes.Split(entriesOutput, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		tab := bytes.IndexByte(raw, '\t')
		if tab < 0 {
			return "", fmt.Errorf("malformed tracked entry %q", raw)
		}
		header := raw[:tab]
		path := string(raw[tab+1:])
		writeDigestChunk(h, "entry\x00", header)
		fullPath := filepath.Join(topLevelPath, filepath.FromSlash(path))
		fields := strings.Fields(string(header))
		recursive := len(fields) >= 1 && fields[0] == "160000"
		if err := hashMetadataPath(h, fullPath, recursive); err != nil {
			return "", fmt.Errorf("stat tracked path %q: %w", path, err)
		}
		if recursive {
			if subGitDir, gitErr := resolveGitDir(fullPath); gitErr == nil {
				subHead, headErr := resolveHeadDirect(fullPath)
				if headErr != nil {
					writeDigestChunk(h, "subhead-error\x00", []byte(headErr.Error()))
				} else {
					writeDigestChunk(h, "subhead\x00", []byte(subHead))
				}
				if includeIndexes {
					if subIndex, readErr := os.ReadFile(filepath.Join(subGitDir, "index")); readErr == nil {
						writeDigestChunk(h, "subindex\x00", subIndex)
					} else if !os.IsNotExist(readErr) {
						return "", fmt.Errorf("read submodule index metadata %q: %w", path, readErr)
					}
				}
			} else if !os.IsNotExist(gitErr) {
				return "", fmt.Errorf("resolve submodule git directory metadata %q: %w", path, gitErr)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// directTrackedMetadataDigest re-stats tracked worktree paths, initialized
// submodule HEADs, and submodule contents without reading file data. It is
// used after the final instruction read to detect content or HEAD changes that
// would only be visible through metadata (size, modification, inode change, or
// commit identity).
func directTrackedMetadataDigest(topLevelPath string, entriesOutput []byte) (string, error) {
	return trackedMetadataDigest(topLevelPath, entriesOutput, true)
}

// directTrackedBindingMetadataDigest omits index stat-cache bytes from the
// persisted metadata digest while retaining worktree metadata and submodule
// HEADs.
func directTrackedBindingMetadataDigest(topLevelPath string, entriesOutput []byte) (string, error) {
	return trackedMetadataDigest(topLevelPath, entriesOutput, false)
}
