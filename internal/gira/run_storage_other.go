//go:build !unix

package gira

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func isFDExhaustion(error) bool { return false }

type anchoredDir struct {
	root *os.Root
	path string
}

func openVerifiedDirPath(path string) (*anchoredDir, error) {
	return walkVerifiedDirPath(path, true)
}

func openVerifiedExistingDirPath(path string) (*anchoredDir, error) {
	return walkVerifiedDirPath(path, false)
}

func markSupervisorFDsCloseOnExec() {}

func procInitialDirPath(dir *anchoredDir) string { return "" }

type executorOutputAlias struct {
	dirName      string
	dirIdentity  string
	fileIdentity string
}

func prepareExecutorOutputAlias(*anchoredDir) (*executorOutputAlias, error) {
	return nil, fmt.Errorf("executor result aliases are not supported on this platform")
}

func (a *executorOutputAlias) parentDescriptor() *os.File { return nil }

func (a *executorOutputAlias) cleanup() error { return nil }

func (a *executorOutputAlias) closeParent() {}

type supervisorResultAlias struct{ filePath string }

func openSupervisorResultAlias(*os.File, string, string, string) (*supervisorResultAlias, error) {
	return nil, fmt.Errorf("executor result aliases are not supported on this platform")
}

func markResultTransferPending(*os.File) error {
	return fmt.Errorf("result transfer markers are not supported on this platform")
}

func clearResultTransferMarker(*os.File) error {
	return fmt.Errorf("result transfer markers are not supported on this platform")
}

func writeResultTransferCompleteMarker(*os.File, string, string) error {
	return fmt.Errorf("result transfer markers are not supported on this platform")
}

func clearResultTransferCompleteMarker(*os.File) error {
	return fmt.Errorf("result transfer markers are not supported on this platform")
}

func (a *supervisorResultAlias) copyToResult(*os.File) (string, error) {
	return "", fmt.Errorf("executor result aliases are not supported on this platform")
}

func verifyReservedResultDigest(*os.File, *os.File, string) error {
	return fmt.Errorf("reserved result digest verification is not supported on this platform")
}

func (a *supervisorResultAlias) cleanup() error { return nil }

func abandonSupervisorResult(*os.File, *os.File, bool) error {
	return fmt.Errorf("executor result transfer abandonment is not supported on this platform")
}

func abandonSupervisorResultWithoutMarkerCleanup(*os.File, *os.File, bool) error {
	return fmt.Errorf("executor result transfer abandonment is not supported on this platform")
}

func (d *anchoredDir) identityInfo() (os.FileInfo, error) {
	if d == nil || d.root == nil {
		return nil, fmt.Errorf("verified directory handle is closed")
	}
	return d.root.Stat(".")
}

func (d *anchoredDir) identityString() string {
	if d == nil || d.root == nil {
		return ""
	}
	info, err := d.root.Stat(".")
	if err != nil {
		return ""
	}
	file, err := os.Open(d.path)
	if err != nil {
		return ""
	}
	defer file.Close()
	openedInfo, err := file.Stat()
	if err != nil || !os.SameFile(info, openedInfo) {
		return ""
	}
	return fileSystemIdentity(file, openedInfo)
}

var verifiedExecutorBindingSupported = platformVerifiedExecutorSupported

func platformVerifiedExecutorSupported() bool { return false }

// VerifiedExecutorSupported reports whether this platform can bind the
// verified executor result descriptor through /proc/<pid>/fd.
func VerifiedExecutorSupported() bool { return false }

func walkVerifiedDirPath(path string, create bool) (*anchoredDir, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("verified state path %q is not absolute", path)
	}
	volume := filepath.VolumeName(path)
	rootName := volume + string(os.PathSeparator)
	if volume == "" {
		rootName = string(os.PathSeparator)
	}
	current, err := os.OpenRoot(rootName)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root: %w", err)
	}
	for _, part := range strings.Split(path[len(volume):], string(os.PathSeparator)) {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			_ = current.Close()
			return nil, fmt.Errorf("verified state path %q contains ..", path)
		}
		info, lstatErr := current.Lstat(part)
		if lstatErr != nil {
			if os.IsNotExist(lstatErr) {
				if !create {
					_ = current.Close()
					return nil, lstatErr
				}
				if mkErr := current.Mkdir(part, 0o700); mkErr != nil && !os.IsExist(mkErr) {
					_ = current.Close()
					return nil, fmt.Errorf("create verified state directory %q component %q: %w", path, part, mkErr)
				}
				info, lstatErr = current.Lstat(part)
			}
			if lstatErr != nil {
				_ = current.Close()
				return nil, fmt.Errorf("inspect verified state directory %q component %q: %w", path, part, lstatErr)
			}
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			_ = current.Close()
			return nil, fmt.Errorf("verified state path %q component %q is not a physical directory", path, part)
		}
		next, openErr := current.OpenRoot(part)
		if openErr != nil {
			_ = current.Close()
			return nil, fmt.Errorf("open verified state directory %q component %q: %w", path, part, openErr)
		}
		openedInfo, statErr := next.Stat(".")
		if statErr != nil || !os.SameFile(info, openedInfo) {
			_ = next.Close()
			_ = current.Close()
			if statErr != nil {
				return nil, fmt.Errorf("inspect opened state directory %q component %q: %w", path, part, statErr)
			}
			return nil, fmt.Errorf("verified state path %q component %q changed during verification", path, part)
		}
		_ = current.Close()
		current = next
	}
	return &anchoredDir{root: current, path: path}, nil
}

func (d *anchoredDir) close() error {
	if d == nil || d.root == nil {
		return nil
	}
	err := d.root.Close()
	d.root = nil
	return err
}

func (d *anchoredDir) checkRoot() error {
	if d == nil || d.root == nil {
		return fmt.Errorf("verified directory handle is closed")
	}
	return nil
}

func (d *anchoredDir) rejectSymlink(name string) error {
	info, err := d.root.Lstat(name)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%q is a symbolic link", filepath.Join(d.path, name))
	}
	return nil
}

func lockRunDirectoryPath(path string) (func(), error) {
	lockPath := filepath.Join(path, ".gira-run.lock")
	file, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open run directory lock: %w", err)
	}
	if err := lockRunDirectoryFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock run directory: %w", err)
	}
	return func() {
		unlockRunDirectoryFile(file)
		_ = file.Close()
	}, nil
}

func (d *anchoredDir) lock() (func(), error) {
	if err := d.checkRoot(); err != nil {
		return nil, err
	}
	const lockName = ".gira-run.lock"
	if err := d.rejectSymlink(lockName); err != nil {
		return nil, err
	}
	file, err := d.root.OpenFile(lockName, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open run directory lock: %w", err)
	}
	if err := lockRunDirectoryFile(file); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("lock run directory: %w", err)
	}
	return func() {
		unlockRunDirectoryFile(file)
		_ = file.Close()
	}, nil
}

func (d *anchoredDir) mkdir(name string) error {
	if err := d.checkRoot(); err != nil {
		return err
	}
	return d.root.Mkdir(name, 0o700)
}

func (d *anchoredDir) openSubdir(name string) (*anchoredDir, error) {
	if err := d.checkRoot(); err != nil {
		return nil, err
	}
	if err := d.rejectSymlink(name); err != nil {
		return nil, err
	}
	info, err := d.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("verified run directory %q is not a physical directory", filepath.Join(d.path, name))
	}
	child, err := d.root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	openedInfo, err := child.Stat(".")
	if err != nil || !os.SameFile(info, openedInfo) {
		_ = child.Close()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("verified run directory %q changed during verification", filepath.Join(d.path, name))
	}
	return &anchoredDir{root: child, path: filepath.Join(d.path, name)}, nil
}

func (d *anchoredDir) readDir() ([]fs.DirEntry, error) {
	if err := d.checkRoot(); err != nil {
		return nil, err
	}
	dir, err := d.root.Open(".")
	if err != nil {
		return nil, err
	}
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
	if err := d.checkRoot(); err != nil {
		return err
	}
	if err := d.rejectSymlink(name); err != nil {
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE
	if exclusive {
		flags |= os.O_EXCL
	} else {
		flags |= os.O_TRUNC
	}
	file, err := d.root.OpenFile(name, flags, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func (d *anchoredDir) writeFileAtomic(name string, data []byte) error {
	return d.writeFileAtomicChecked(name, data, nil)
}

func (d *anchoredDir) writeFileAtomicChecked(name string, data []byte, beforeRename func() error) error {
	if err := d.checkRoot(); err != nil {
		return err
	}
	for attempt := 0; attempt < 5; attempt++ {
		tmpName := fmt.Sprintf(".%s.tmp.%d.%d", name, os.Getpid(), time.Now().UnixNano()+int64(attempt))
		file, err := d.root.OpenFile(tmpName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return err
		}
		if _, writeErr := file.Write(data); writeErr != nil {
			_ = file.Close()
			_ = d.root.Remove(tmpName)
			return writeErr
		}
		if syncErr := file.Sync(); syncErr != nil {
			_ = file.Close()
			_ = d.root.Remove(tmpName)
			return syncErr
		}
		if closeErr := file.Close(); closeErr != nil {
			_ = d.root.Remove(tmpName)
			return closeErr
		}
		if beforeRename != nil {
			if checkErr := beforeRename(); checkErr != nil {
				_ = d.root.Remove(tmpName)
				return checkErr
			}
		}
		if renameErr := d.root.Rename(tmpName, name); renameErr != nil {
			_ = d.root.Remove(tmpName)
			return renameErr
		}
		return nil
	}
	return fmt.Errorf("could not allocate a temporary file for %q", filepath.Join(d.path, name))
}

func (d *anchoredDir) createExclusive(name string) (*os.File, error) {
	if err := d.checkRoot(); err != nil {
		return nil, err
	}
	if err := d.rejectSymlink(name); err != nil {
		return nil, err
	}
	return d.root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
}

func (d *anchoredDir) remove(name string) error {
	if err := d.checkRoot(); err != nil {
		return err
	}
	return d.root.Remove(name)
}

func (d *anchoredDir) resultHasContent(name string) (bool, error) {
	file, err := d.openRead(name)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	if info.IsDir() {
		return false, fmt.Errorf("%q is a directory", filepath.Join(d.path, name))
	}
	return info.Size() > 0, nil
}

func (d *anchoredDir) openRead(name string) (*os.File, error) {
	if err := d.checkRoot(); err != nil {
		return nil, err
	}
	if err := d.rejectSymlink(name); err != nil {
		return nil, err
	}
	file, err := d.root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, fmt.Errorf("%q is not a regular file (%s)", filepath.Join(d.path, name), info.Mode())
	}
	return file, nil
}

func (d *anchoredDir) openAppend(name string) (*os.File, error) {
	if err := d.checkRoot(); err != nil {
		return nil, err
	}
	if err := d.rejectSymlink(name); err != nil {
		return nil, err
	}
	if existing, err := d.openRead(name); err == nil {
		_ = existing.Close()
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	file, err := d.root.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() {
		_ = file.Close()
		return nil, fmt.Errorf("%q is not a regular file (%s)", filepath.Join(d.path, name), info.Mode())
	}
	return file, nil
}

func cleanupVerifiedResultDescriptors(resultFile, dirFile *os.File, _ int, _ string) error {
	if dirFile != nil {
		_ = dirFile.Close()
	}
	if resultFile != nil {
		_ = resultFile.Close()
	}
	return nil
}

func cleanupHeldResultDescriptor(resultFile, dirFile *os.File, _ string) error {
	if dirFile != nil {
		_ = dirFile.Close()
	}
	if resultFile != nil {
		_ = resultFile.Close()
	}
	return nil
}

func (d *anchoredDir) resultEntryState(name string) (bool, bool, error) {
	file, err := d.openRead(name)
	if err != nil {
		if os.IsNotExist(err) {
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
	if err := d.checkRoot(); err != nil {
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	quarantine := ".gira-cleanup-" + hex.EncodeToString(random[:])
	if err := d.root.Rename(name, quarantine); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	restore := func() error {
		if err := d.root.Link(quarantine, name); err != nil {
			return fmt.Errorf("restore quarantined %q entry from %q: %w", name, quarantine, err)
		}
		return d.root.Remove(quarantine)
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
	removeErr := d.root.Remove(quarantine)
	_ = current.Close()
	return removeErr
}

func (d *anchoredDir) removeIfOwnedDigest(name string, expected os.FileInfo, digest [32]byte, size int) error {
	if expected == nil {
		return nil
	}
	if err := d.checkRoot(); err != nil {
		return err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	quarantine := ".gira-cleanup-" + hex.EncodeToString(random[:])
	if err := d.root.Rename(name, quarantine); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	restore := func(cause error) error {
		if linkErr := d.root.Link(quarantine, name); linkErr != nil {
			return errors.Join(cause, fmt.Errorf("restore quarantined %q entry from %q: %w", name, quarantine, linkErr))
		}
		if removeErr := d.root.Remove(quarantine); removeErr != nil {
			return errors.Join(cause, fmt.Errorf("remove quarantine %q: %w", quarantine, removeErr))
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
	return d.root.Remove(quarantine)
}

func (d *anchoredDir) cloneHandle() (*os.File, error) {
	return nil, fmt.Errorf("verified directory handle duplication is not supported on this platform")
}
