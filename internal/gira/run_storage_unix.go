//go:build unix

package gira

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func isFDExhaustion(err error) bool {
	return errors.Is(err, unix.EMFILE) || errors.Is(err, unix.ENFILE)
}

type anchoredDir struct {
	file *os.File
	path string
}

func newAnchoredDir(fd int, path string) *anchoredDir {
	return &anchoredDir{file: os.NewFile(uintptr(fd), path), path: path}
}

func openVerifiedDirPath(path string) (*anchoredDir, error) {
	return walkVerifiedDirPath(path, true)
}

func openVerifiedExistingDirPath(path string) (*anchoredDir, error) {
	return walkVerifiedDirPath(path, false)
}

func markSupervisorFDsCloseOnExec() {
	for _, fd := range []int{3, 4, 5, 6} {
		unix.CloseOnExec(fd)
	}
}

func procInitialDirPath(dir *anchoredDir) string {
	if dir == nil || dir.file == nil {
		return ""
	}
	return fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), int(dir.file.Fd()))
}

type supervisorResultAlias struct {
	parentFD   int
	dirFD      int
	parentName string
	filePath   string
	info       os.FileInfo
}

// openSupervisorResultAlias creates a private single-link output file in a
// hidden sibling directory of the anchored run directory. Executors such as
// codex reject both proc fd symlinks and multi-link files, so the supervisor
// lets the executor write this regular file and then copies the bytes into the
// pinned result inode itself.
func openSupervisorResultAlias(runDir *os.File) (*supervisorResultAlias, error) {
	if runDir == nil {
		return nil, fmt.Errorf("run directory descriptor is unavailable")
	}
	runFD := int(runDir.Fd())
	parentFD, err := unix.Openat(runFD, "..", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open executor output parent directory: %w", err)
	}
	for attempt := 0; attempt < 5; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			_ = unix.Close(parentFD)
			return nil, fmt.Errorf("generate executor output directory name: %w", err)
		}
		parentName := ".gira-executor-" + hex.EncodeToString(random[:])
		if err := unix.Mkdirat(parentFD, parentName, 0o700); err != nil {
			if err == unix.EEXIST {
				continue
			}
			_ = unix.Close(parentFD)
			return nil, fmt.Errorf("create executor output directory: %w", err)
		}
		dirFD, err := unix.Openat(parentFD, parentName, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			_ = unix.Unlinkat(parentFD, parentName, unix.AT_REMOVEDIR)
			_ = unix.Close(parentFD)
			return nil, fmt.Errorf("open executor output directory: %w", err)
		}
		fileFD, err := unix.Openat(dirFD, "result.md", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if err != nil {
			_ = unix.Close(dirFD)
			_ = unix.Unlinkat(parentFD, parentName, unix.AT_REMOVEDIR)
			_ = unix.Close(parentFD)
			return nil, fmt.Errorf("create executor output file: %w", err)
		}
		file := os.NewFile(uintptr(fileFD), "executor-output")
		info, statErr := file.Stat()
		closeErr := file.Close()
		if statErr != nil || closeErr != nil {
			_ = unix.Unlinkat(dirFD, "result.md", 0)
			_ = unix.Close(dirFD)
			_ = unix.Unlinkat(parentFD, parentName, unix.AT_REMOVEDIR)
			_ = unix.Close(parentFD)
			if statErr != nil {
				return nil, fmt.Errorf("inspect executor output file: %w", statErr)
			}
			return nil, fmt.Errorf("close executor output file: %w", closeErr)
		}
		dirPath, linkErr := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", dirFD))
		if linkErr != nil || !filepath.IsAbs(dirPath) {
			_ = unix.Unlinkat(dirFD, "result.md", 0)
			_ = unix.Close(dirFD)
			_ = unix.Unlinkat(parentFD, parentName, unix.AT_REMOVEDIR)
			_ = unix.Close(parentFD)
			if linkErr != nil {
				return nil, fmt.Errorf("resolve executor output directory path: %w", linkErr)
			}
			return nil, fmt.Errorf("executor output directory path %q is not absolute", dirPath)
		}
		return &supervisorResultAlias{
			parentFD:   parentFD,
			dirFD:      dirFD,
			parentName: parentName,
			filePath:   filepath.Join(dirPath, "result.md"),
			info:       info,
		}, nil
	}
	_ = unix.Close(parentFD)
	return nil, fmt.Errorf("could not allocate a unique executor output directory")
}

func (a *supervisorResultAlias) copyToResult(resultFile *os.File) error {
	if a == nil || resultFile == nil {
		return fmt.Errorf("executor output alias or result descriptor is unavailable")
	}
	entryFD, err := unix.Openat(a.dirFD, "result.md", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open executor output for transfer: %w", err)
	}
	entry := os.NewFile(uintptr(entryFD), a.filePath)
	defer entry.Close()
	info, err := entry.Stat()
	if err != nil {
		return fmt.Errorf("inspect executor output before transfer: %w", err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(a.info, info) {
		return fmt.Errorf("executor output changed before transfer")
	}
	var stat unix.Stat_t
	if err := unix.Fstat(entryFD, &stat); err != nil {
		return fmt.Errorf("inspect executor output links: %w", err)
	}
	if stat.Nlink != 1 {
		return fmt.Errorf("executor output has multiple hard links")
	}
	if err := resultFile.Truncate(0); err != nil {
		return fmt.Errorf("truncate reserved run result: %w", err)
	}
	if _, err := resultFile.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("seek reserved run result: %w", err)
	}
	if _, err := io.Copy(resultFile, entry); err != nil {
		return fmt.Errorf("copy executor output to reserved run result: %w", err)
	}
	return nil
}

func (a *supervisorResultAlias) cleanup() error {
	if a == nil {
		return nil
	}
	var cleanupErr error
	if a.dirFD >= 0 {
		entryFD, err := unix.Openat(a.dirFD, "result.md", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		switch {
		case err == nil:
			entry := os.NewFile(uintptr(entryFD), a.filePath)
			info, statErr := entry.Stat()
			_ = entry.Close()
			if statErr != nil {
				cleanupErr = fmt.Errorf("inspect executor output during cleanup: %w", statErr)
			} else if !os.SameFile(a.info, info) {
				cleanupErr = fmt.Errorf("executor output changed before cleanup")
			} else if unlinkErr := unix.Unlinkat(a.dirFD, "result.md", 0); unlinkErr != nil && unlinkErr != unix.ENOENT {
				cleanupErr = fmt.Errorf("remove executor output file: %w", unlinkErr)
			}
		case errors.Is(err, unix.ENOENT):
		default:
			cleanupErr = fmt.Errorf("open executor output during cleanup: %w", err)
		}
		if closeErr := unix.Close(a.dirFD); closeErr != nil && cleanupErr == nil {
			cleanupErr = fmt.Errorf("close executor output directory: %w", closeErr)
		}
		a.dirFD = -1
	}
	if a.parentFD >= 0 {
		if cleanupErr == nil {
			if err := unix.Unlinkat(a.parentFD, a.parentName, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
				cleanupErr = fmt.Errorf("remove executor output directory: %w", err)
			}
		}
		if closeErr := unix.Close(a.parentFD); closeErr != nil && cleanupErr == nil {
			cleanupErr = fmt.Errorf("close executor output parent directory: %w", closeErr)
		}
		a.parentFD = -1
	}
	return cleanupErr
}

func (d *anchoredDir) identityInfo() (os.FileInfo, error) {
	if d == nil || d.file == nil {
		return nil, fmt.Errorf("verified directory handle is closed")
	}
	return d.file.Stat()
}

func (d *anchoredDir) identityString() string {
	if d == nil || d.file == nil {
		return ""
	}
	info, err := d.file.Stat()
	if err != nil {
		return ""
	}
	return fileSystemIdentity(d.file, info)
}

var verifiedExecutorBindingSupported = platformVerifiedExecutorSupported

func platformVerifiedExecutorSupported() bool {
	return VerifiedExecutorSupported()
}

// VerifiedExecutorSupported reports whether this platform can bind the
// verified executor result descriptor through /proc/<pid>/fd.
func VerifiedExecutorSupported() bool {
	info, err := os.Stat("/proc/self/fd")
	return err == nil && info.IsDir()
}

func walkVerifiedDirPath(path string, create bool) (*anchoredDir, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("verified state path %q is not absolute", path)
	}
	rootFD, err := unix.Open("/", dirHandleFlags(), 0)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root: %w", err)
	}
	current := rootFD
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			_ = unix.Close(current)
			return nil, fmt.Errorf("verified state path %q contains ..", path)
		}
		flags := dirHandleFlags()
		next, openErr := unix.Openat(current, part, flags, 0)
		if openErr == unix.ENOENT && create {
			if mkErr := unix.Mkdirat(current, part, 0o700); mkErr != nil && mkErr != unix.EEXIST {
				_ = unix.Close(current)
				return nil, fmt.Errorf("create verified state directory %q component %q: %w", path, part, mkErr)
			}
			next, openErr = unix.Openat(current, part, flags, 0)
		}
		if openErr != nil {
			_ = unix.Close(current)
			if openErr == unix.ENOENT {
				return nil, &os.PathError{Op: "openat", Path: path, Err: openErr}
			}
			if openErr == unix.ELOOP || openErr == unix.ENOTDIR {
				return nil, fmt.Errorf("verified state path %q component %q is not a physical directory: %w", path, part, openErr)
			}
			return nil, fmt.Errorf("open verified state directory %q component %q: %w", path, part, openErr)
		}
		var stat unix.Stat_t
		if statErr := unix.Fstat(next, &stat); statErr != nil {
			_ = unix.Close(next)
			_ = unix.Close(current)
			return nil, fmt.Errorf("inspect verified state directory %q component %q: %w", path, part, statErr)
		}
		if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
			_ = unix.Close(next)
			_ = unix.Close(current)
			return nil, fmt.Errorf("verified state path %q component %q is not a physical directory", path, part)
		}
		_ = unix.Close(current)
		current = next
	}
	return newAnchoredDir(current, path), nil
}

func (d *anchoredDir) dirFD() (int, error) {
	if d == nil || d.file == nil {
		return -1, fmt.Errorf("verified directory handle is closed")
	}
	return int(d.file.Fd()), nil
}

func (d *anchoredDir) close() error {
	if d == nil || d.file == nil {
		return nil
	}
	err := d.file.Close()
	d.file = nil
	return err
}

func lockRunDirectoryPath(path string) (func(), error) {
	dir, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	info, err := dir.Stat()
	if err != nil {
		_ = dir.Close()
		return nil, err
	}
	if !info.IsDir() {
		_ = dir.Close()
		return nil, fmt.Errorf("run directory lock path %q is not a directory", path)
	}
	fd := int(dir.Fd())
	for {
		err = unix.Flock(fd, unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		_ = dir.Close()
		return nil, err
	}
	return func() {
		_ = unix.Flock(fd, unix.LOCK_UN)
		_ = dir.Close()
	}, nil
}

func (d *anchoredDir) lock() (func(), error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	lockFD, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: d.path, Err: err}
	}
	for {
		err = unix.Flock(lockFD, unix.LOCK_EX)
		if !errors.Is(err, unix.EINTR) {
			break
		}
	}
	if err != nil {
		_ = unix.Close(lockFD)
		return nil, err
	}
	return func() {
		_ = unix.Flock(lockFD, unix.LOCK_UN)
		_ = unix.Close(lockFD)
	}, nil
}

func (d *anchoredDir) mkdir(name string) error {
	fd, err := d.dirFD()
	if err != nil {
		return err
	}
	if err := unix.Mkdirat(fd, name, 0o700); err != nil {
		return &os.PathError{Op: "mkdirat", Path: filepath.Join(d.path, name), Err: err}
	}
	return nil
}

func (d *anchoredDir) openSubdir(name string) (*anchoredDir, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	childFD, err := unix.Openat(fd, name, dirHandleFlags(), 0)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	var stat unix.Stat_t
	if statErr := unix.Fstat(childFD, &stat); statErr != nil {
		_ = unix.Close(childFD)
		return nil, &os.PathError{Op: "fstat", Path: filepath.Join(d.path, name), Err: statErr}
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFDIR {
		_ = unix.Close(childFD)
		return nil, fmt.Errorf("verified run directory %q is not a physical directory", filepath.Join(d.path, name))
	}
	return newAnchoredDir(childFD, filepath.Join(d.path, name)), nil
}

func (d *anchoredDir) readDir() ([]fs.DirEntry, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	dirFD, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: d.path, Err: err}
	}
	dir := os.NewFile(uintptr(dirFD), d.path)
	entries, readErr := dir.ReadDir(-1)
	closeErr := dir.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	return entries, nil
}

func (d *anchoredDir) writeFile(name string, data []byte, exclusive bool) error {
	fd, err := d.dirFD()
	if err != nil {
		return err
	}
	flags := unix.O_WRONLY | unix.O_CREAT | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if exclusive {
		flags |= unix.O_EXCL
	} else {
		flags |= unix.O_TRUNC
	}
	fileFD, err := unix.Openat(fd, name, flags, 0o600)
	if err != nil {
		return &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	file := os.NewFile(uintptr(fileFD), filepath.Join(d.path, name))
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return nil
}

func (d *anchoredDir) writeFileAtomic(name string, data []byte) error {
	return d.writeFileAtomicChecked(name, data, nil)
}

func (d *anchoredDir) writeFileAtomicChecked(name string, data []byte, beforeRename func() error) error {
	fd, err := d.dirFD()
	if err != nil {
		return err
	}
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		tmpName := fmt.Sprintf(".%s.tmp.%d.%d", name, os.Getpid(), time.Now().UnixNano()+int64(attempt))
		fileFD, err := unix.Openat(fd, tmpName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if err != nil {
			if errors.Is(err, unix.EEXIST) {
				continue
			}
			return &os.PathError{Op: "openat", Path: filepath.Join(d.path, tmpName), Err: err}
		}
		file := os.NewFile(uintptr(fileFD), filepath.Join(d.path, tmpName))
		if _, writeErr := file.Write(data); writeErr != nil {
			_ = file.Close()
			_ = unix.Unlinkat(fd, tmpName, 0)
			return writeErr
		}
		if syncErr := file.Sync(); syncErr != nil {
			_ = file.Close()
			_ = unix.Unlinkat(fd, tmpName, 0)
			return syncErr
		}
		if closeErr := file.Close(); closeErr != nil {
			_ = unix.Unlinkat(fd, tmpName, 0)
			return closeErr
		}
		if beforeRename != nil {
			if checkErr := beforeRename(); checkErr != nil {
				_ = unix.Unlinkat(fd, tmpName, 0)
				return checkErr
			}
		}
		if renameErr := unix.Renameat(fd, tmpName, fd, name); renameErr != nil {
			_ = unix.Unlinkat(fd, tmpName, 0)
			lastErr = renameErr
			continue
		}
		return nil
	}
	if lastErr != nil {
		return lastErr
	}
	return fmt.Errorf("could not allocate a temporary file for %q", filepath.Join(d.path, name))
}

func (d *anchoredDir) createExclusive(name string) (*os.File, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	fileFD, err := unix.Openat(fd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	return os.NewFile(uintptr(fileFD), filepath.Join(d.path, name)), nil
}

func (d *anchoredDir) remove(name string) error {
	fd, err := d.dirFD()
	if err != nil {
		return err
	}
	if err := unix.Unlinkat(fd, name, 0); err != nil {
		return &os.PathError{Op: "unlinkat", Path: filepath.Join(d.path, name), Err: err}
	}
	return nil
}

func (d *anchoredDir) resultHasContent(name string) (bool, error) {
	file, err := d.openRead(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	return info.Size() > 0, nil
}

func cleanupVerifiedResultDescriptors(resultFile, dirFile *os.File, exitCode int) error {
	var cleanupErr error
	if resultFile != nil && dirFile != nil {
		info, statErr := resultFile.Stat()
		if statErr != nil {
			cleanupErr = fmt.Errorf("inspect supervisor result descriptor: %w", statErr)
		} else if info.Size() == 0 {
			dir := &anchoredDir{file: dirFile}
			cleanupErr = dir.removeIfMatches("result.md", info)
			_ = dir.close()
			dirFile = nil
		} else {
			dir := &anchoredDir{file: dirFile}
			cleanupErr = writeVerifiedResultSeal(dir, resultFile, info, exitCode)
		}
	}
	if dirFile != nil {
		_ = dirFile.Close()
	}
	if resultFile != nil {
		_ = resultFile.Close()
	}
	return cleanupErr
}

func cleanupHeldResultDescriptor(resultFile, dirFile *os.File) error {
	var cleanupErr error
	if resultFile != nil && dirFile != nil {
		dir := &anchoredDir{file: dirFile}
		unlock, lockErr := dir.lock()
		if lockErr != nil {
			cleanupErr = fmt.Errorf("lock held result directory: %w", lockErr)
		} else {
			info, statErr := resultFile.Stat()
			if statErr != nil {
				cleanupErr = fmt.Errorf("inspect held result descriptor: %w", statErr)
			} else if info.Size() == 0 {
				cleanupErr = dir.removeIfMatches("result.md", info)
			}
			unlock()
		}
		_ = dir.close()
		dirFile = nil
	}
	if dirFile != nil {
		_ = dirFile.Close()
	}
	if resultFile != nil {
		_ = resultFile.Close()
	}
	return cleanupErr
}

func writeVerifiedResultSeal(dir *anchoredDir, resultFile *os.File, resultInfo os.FileInfo, exitCode int) error {
	entry, err := dir.openRead("result.md")
	if err != nil {
		return fmt.Errorf("open result for supervisor seal: %w", err)
	}
	entryInfo, statErr := entry.Stat()
	if statErr != nil {
		_ = entry.Close()
		return fmt.Errorf("inspect result for supervisor seal: %w", statErr)
	}
	if !os.SameFile(resultInfo, entryInfo) || entryInfo.Size() != resultInfo.Size() {
		_ = entry.Close()
		return fmt.Errorf("result path changed before supervisor seal")
	}
	identity := fileSystemIdentity(entry, entryInfo)
	h := sha256.New()
	written, copyErr := io.Copy(h, entry)
	closeErr := entry.Close()
	if copyErr != nil {
		return fmt.Errorf("hash result for supervisor seal: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close result for supervisor seal: %w", closeErr)
	}
	afterInfo, afterErr := resultFile.Stat()
	if afterErr != nil {
		return fmt.Errorf("recheck supervisor result descriptor: %w", afterErr)
	}
	if written != resultInfo.Size() || afterInfo.Size() != resultInfo.Size() {
		return fmt.Errorf("result changed while supervisor seal was computed")
	}
	if err := resultFile.Sync(); err != nil {
		return fmt.Errorf("sync sealed result: %w", err)
	}
	seal := runResultSeal{
		SchemaVersion: runResultSealSchemaVersion,
		Identity:      identity,
		Size:          resultInfo.Size(),
		SHA256:        hex.EncodeToString(h.Sum(nil)),
		ExitCode:      exitCode,
	}
	data, err := json.MarshalIndent(seal, "", "  ")
	if err != nil {
		return fmt.Errorf("encode supervisor result seal: %w", err)
	}
	data = append(data, '\n')
	if err := dir.writeFileAtomic(runResultSealName, data); err != nil {
		return fmt.Errorf("write supervisor result seal: %w", err)
	}
	return nil
}

func (d *anchoredDir) resultEntryState(name string) (bool, bool, error) {
	file, err := d.openRead(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return false, false, nil
		}
		return false, false, err
	}
	info, statErr := file.Stat()
	closeErr := file.Close()
	if statErr != nil {
		return false, false, statErr
	}
	if closeErr != nil {
		return false, false, closeErr
	}
	return true, info.Size() > 0, nil
}

func (d *anchoredDir) removeIfMatches(name string, expected os.FileInfo) error {
	return d.removeIfMatchesChecked(name, expected, true)
}

func (d *anchoredDir) removeIfOwned(name string, expected os.FileInfo) error {
	return d.removeIfMatchesChecked(name, expected, false)
}

func (d *anchoredDir) removeIfMatchesChecked(name string, expected os.FileInfo, checkSize bool) error {
	if expected == nil {
		return nil
	}
	fd, err := d.dirFD()
	if err != nil {
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	quarantine := ".gira-cleanup-" + hex.EncodeToString(random[:])
	// Atomically move whatever currently occupies name into a private
	// quarantine entry. The entry inspected below is then the exact entry
	// removed, so a replacement installed at name after this rename cannot be
	// deleted by our cleanup.
	if err := unix.Renameat(fd, name, fd, quarantine); err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	restore := func() error {
		if restoreErr := renameNoReplaceFD(fd, quarantine, name); restoreErr != nil {
			return fmt.Errorf("restore quarantined %q entry from %q: %w", name, quarantine, restoreErr)
		}
		return nil
	}
	current, err := d.openRead(quarantine)
	if err != nil {
		return restore()
	}
	info, statErr := current.Stat()
	if statErr != nil {
		_ = current.Close()
		return errors.Join(statErr, restore())
	}
	sameOwner := os.SameFile(expected, info)
	if checkSize {
		sameOwner = sameOwner && info.Size() == expected.Size()
	}
	if !sameOwner {
		_ = current.Close()
		return restore()
	}
	removeErr := unix.Unlinkat(fd, quarantine, 0)
	_ = current.Close()
	return removeErr
}

func (d *anchoredDir) removeIfOwnedDigest(name string, expected os.FileInfo, digest [32]byte, size int) error {
	if expected == nil {
		return nil
	}
	fd, err := d.dirFD()
	if err != nil {
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	quarantine := ".gira-cleanup-" + hex.EncodeToString(random[:])
	if err := unix.Renameat(fd, name, fd, quarantine); err != nil {
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ENOENT) {
			return nil
		}
		return err
	}
	restore := func(cause error) error {
		if restoreErr := renameNoReplaceFD(fd, quarantine, name); restoreErr != nil {
			return errors.Join(cause, fmt.Errorf("restore quarantined %q entry from %q: %w", name, quarantine, restoreErr))
		}
		return cause
	}
	current, err := d.openRead(quarantine)
	if err != nil {
		return restore(err)
	}
	info, statErr := current.Stat()
	if statErr != nil {
		_ = current.Close()
		return restore(statErr)
	}
	if !os.SameFile(expected, info) || info.Size() != int64(size) {
		_ = current.Close()
		return restore(fmt.Errorf("result entry %q changed before removal; preserved existing content", name))
	}
	data, readErr := io.ReadAll(current)
	closeErr := current.Close()
	if readErr != nil {
		return restore(readErr)
	}
	if closeErr != nil {
		return restore(closeErr)
	}
	if sha256.Sum256(data) != digest {
		return restore(fmt.Errorf("result entry %q content changed before removal; preserved existing content", name))
	}
	return unix.Unlinkat(fd, quarantine, 0)
}

func (d *anchoredDir) cloneHandle() (*os.File, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	dupFD, err := unix.Dup(fd)
	if err != nil {
		return nil, err
	}
	unix.CloseOnExec(dupFD)
	return os.NewFile(uintptr(dupFD), d.path), nil
}

func (d *anchoredDir) openRead(name string) (*os.File, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	fileFD, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	file := os.NewFile(uintptr(fileFD), filepath.Join(d.path, name))
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, &os.PathError{Op: "fstat", Path: filepath.Join(d.path, name), Err: err}
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, fmt.Errorf("%q is not a regular file (%s)", filepath.Join(d.path, name), info.Mode())
	}
	return file, nil
}

func (d *anchoredDir) openAppend(name string) (*os.File, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	info, err := d.openRead(name)
	if err == nil {
		_ = info.Close()
	} else if !errors.Is(err, fs.ErrNotExist) && !os.IsNotExist(err) {
		return nil, err
	}
	fileFD, err := unix.Openat(fd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_APPEND|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	file := os.NewFile(uintptr(fileFD), filepath.Join(d.path, name))
	statInfo, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !statInfo.Mode().IsRegular() {
		_ = file.Close()
		return nil, fmt.Errorf("%q is not a regular file (%s)", filepath.Join(d.path, name), statInfo.Mode())
	}
	return file, nil
}
