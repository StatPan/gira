//go:build unix

package gira

import (
	"bytes"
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
	for _, fd := range []int{3, 4, 5, 6, 7} {
		unix.CloseOnExec(fd)
	}
}

func procInitialDirPath(dir *anchoredDir) string {
	if dir == nil || dir.file == nil {
		return ""
	}
	return fmt.Sprintf("/proc/%d/fd/%d", os.Getpid(), int(dir.file.Fd()))
}

type executorOutputAlias struct {
	parent       *os.File
	dirFile      *os.File
	file         *os.File
	dirName      string
	dirInfo      os.FileInfo
	dirIdentity  string
	fileInfo     os.FileInfo
	fileIdentity string
}

// prepareExecutorOutputAlias creates a private single-link output file in a
// hidden sibling directory of the anchored run directory. Executors such as
// codex reject both proc fd symlinks and multi-link files, so the supervisor
// lets the executor write this regular file and then copies the bytes into the
// pinned result inode itself. The parent keeps the parent-directory handle so
// abort paths can remove the private directory even if the supervisor is
// killed before its own cleanup runs, and passes the directory and file
// identities to the supervisor so it never trusts a replacement created before
// supervisor startup.
func prepareExecutorOutputAlias(dir *anchoredDir) (*executorOutputAlias, error) {
	if dir == nil {
		return nil, fmt.Errorf("run directory handle is unavailable")
	}
	runFD, err := dir.dirFD()
	if err != nil {
		return nil, err
	}
	parentFD, err := unix.Openat(runFD, "..", dirHandleFlags(), 0)
	if err != nil {
		return nil, fmt.Errorf("open executor output parent directory: %w", err)
	}
	parent := os.NewFile(uintptr(parentFD), "gira-result-alias-parent")
	if parent == nil {
		_ = unix.Close(parentFD)
		return nil, fmt.Errorf("wrap executor output parent directory descriptor")
	}
	for attempt := 0; attempt < 5; attempt++ {
		var random [16]byte
		if _, err := rand.Read(random[:]); err != nil {
			_ = parent.Close()
			return nil, fmt.Errorf("generate executor output directory name: %w", err)
		}
		dirName := ".gira-executor-" + hex.EncodeToString(random[:])
		if err := unix.Mkdirat(parentFD, dirName, 0o700); err != nil {
			if err == unix.EEXIST {
				continue
			}
			_ = parent.Close()
			return nil, fmt.Errorf("create executor output directory: %w", err)
		}
		aliasDirFD, err := unix.Openat(parentFD, dirName, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			_ = unix.Unlinkat(parentFD, dirName, unix.AT_REMOVEDIR)
			_ = parent.Close()
			return nil, fmt.Errorf("open executor output directory: %w", err)
		}
		aliasDir := os.NewFile(uintptr(aliasDirFD), dirName)
		dirInfo, dirStatErr := aliasDir.Stat()
		if dirStatErr != nil {
			_ = aliasDir.Close()
			_ = unix.Unlinkat(parentFD, dirName, unix.AT_REMOVEDIR)
			_ = parent.Close()
			return nil, fmt.Errorf("inspect executor output directory: %w", dirStatErr)
		}
		dirIdentity := fileSystemIdentity(aliasDir, dirInfo)
		fileFD, err := unix.Openat(aliasDirFD, "result.md", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
		if err != nil {
			_ = aliasDir.Close()
			_ = unix.Unlinkat(parentFD, dirName, unix.AT_REMOVEDIR)
			_ = parent.Close()
			return nil, fmt.Errorf("create executor output file: %w", err)
		}
		file := os.NewFile(uintptr(fileFD), "executor-output")
		fileInfo, fileStatErr := file.Stat()
		fileIdentity := ""
		if fileStatErr == nil {
			fileIdentity = fileSystemIdentity(file, fileInfo)
		}
		if fileStatErr != nil || dirIdentity == "" || fileIdentity == "" {
			_ = file.Close()
			_ = aliasDir.Close()
			_ = removeExecutorOutputDir(parentFD, dirName, dirInfo, dirIdentity, fileIdentity, false)
			_ = parent.Close()
			switch {
			case fileStatErr != nil:
				return nil, fmt.Errorf("inspect executor output file: %w", fileStatErr)
			case dirIdentity == "":
				return nil, fmt.Errorf("executor output directory identity is unavailable")
			default:
				return nil, fmt.Errorf("executor output file identity is unavailable")
			}
		}
		return &executorOutputAlias{
			parent:       parent,
			dirFile:      aliasDir,
			file:         file,
			dirName:      dirName,
			dirInfo:      dirInfo,
			dirIdentity:  dirIdentity,
			fileInfo:     fileInfo,
			fileIdentity: fileIdentity,
		}, nil
	}
	_ = parent.Close()
	return nil, fmt.Errorf("could not allocate a unique executor output directory")
}

func (a *executorOutputAlias) parentDescriptor() *os.File {
	if a == nil {
		return nil
	}
	return a.parent
}

func (a *executorOutputAlias) closeParent() {
	if a == nil {
		return
	}
	if a.parent != nil {
		_ = a.parent.Close()
		a.parent = nil
	}
	if a.dirFile != nil {
		_ = a.dirFile.Close()
		a.dirFile = nil
	}
	if a.file != nil {
		_ = a.file.Close()
		a.file = nil
	}
}

func (a *executorOutputAlias) cleanup() error {
	if a == nil || a.parent == nil {
		return nil
	}
	return removeExecutorOutputDir(int(a.parent.Fd()), a.dirName, a.dirInfo, a.dirIdentity, a.fileIdentity, true)
}

func removeExecutorOutputDir(parentFD int, dirName string, expectedDirInfo os.FileInfo, expectedDirIdentity, expectedFileIdentity string, strictFile bool) error {
	dirFD, err := unix.Openat(parentFD, dirName, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}
		return fmt.Errorf("open executor output directory for cleanup: %w", err)
	}
	dirFile := os.NewFile(uintptr(dirFD), dirName)
	dirInfo, statErr := dirFile.Stat()
	if statErr != nil {
		_ = dirFile.Close()
		return fmt.Errorf("inspect executor output directory for cleanup: %w", statErr)
	}
	if (expectedDirInfo != nil && !os.SameFile(expectedDirInfo, dirInfo)) ||
		(expectedDirIdentity != "" && fileSystemIdentity(dirFile, dirInfo) != expectedDirIdentity) {
		_ = dirFile.Close()
		return fmt.Errorf("executor output directory changed before cleanup")
	}
	var cleanupErr error
	entryFD, openErr := unix.Openat(dirFD, "result.md", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	switch {
	case openErr == nil:
		entry := os.NewFile(uintptr(entryFD), filepath.Join(dirName, "result.md"))
		entryInfo, entryStatErr := entry.Stat()
		entryIdentity := ""
		if entryStatErr == nil {
			entryIdentity = fileSystemIdentity(entry, entryInfo)
		}
		_ = entry.Close()
		if entryStatErr != nil {
			cleanupErr = fmt.Errorf("inspect executor output entry for cleanup: %w", entryStatErr)
		} else if strictFile && (expectedFileIdentity == "" || entryIdentity != expectedFileIdentity) {
			cleanupErr = fmt.Errorf("executor output file changed before cleanup")
		} else if unlinkErr := unix.Unlinkat(dirFD, "result.md", 0); unlinkErr != nil && !errors.Is(unlinkErr, unix.ENOENT) {
			cleanupErr = fmt.Errorf("remove executor output entry: %w", unlinkErr)
		}
	case errors.Is(openErr, unix.ENOENT):
	default:
		cleanupErr = fmt.Errorf("open executor output entry for cleanup: %w", openErr)
	}
	if closeErr := dirFile.Close(); closeErr != nil && cleanupErr == nil {
		cleanupErr = fmt.Errorf("close executor output directory during cleanup: %w", closeErr)
	}
	if cleanupErr == nil {
		if err := unix.Unlinkat(parentFD, dirName, unix.AT_REMOVEDIR); err != nil && !errors.Is(err, unix.ENOENT) {
			cleanupErr = fmt.Errorf("remove executor output directory: %w", err)
		}
	}
	return cleanupErr
}

type supervisorResultAlias struct {
	parentFile   *os.File
	dirName      string
	dirInfo      os.FileInfo
	dirIdentity  string
	dirFile      *os.File
	entry        *os.File
	fileIdentity string
	filePath     string
	info         os.FileInfo
}

var beforeResultSourceRecheck = func() {}

func openSupervisorResultAlias(parentFile *os.File, dirName, expectedDirIdentity, expectedFileIdentity string) (*supervisorResultAlias, error) {
	if parentFile == nil {
		return nil, fmt.Errorf("executor output parent directory descriptor is unavailable")
	}
	if dirName == "" || filepath.Base(dirName) != dirName {
		return nil, fmt.Errorf("invalid executor output directory name %q", dirName)
	}
	if expectedDirIdentity == "" || expectedFileIdentity == "" {
		return nil, fmt.Errorf("executor output identities are unavailable")
	}
	parentFD := int(parentFile.Fd())
	parentPath, err := os.Readlink(fmt.Sprintf("/proc/self/fd/%d", parentFD))
	if err != nil || !filepath.IsAbs(parentPath) {
		_ = parentFile.Close()
		if err != nil {
			return nil, fmt.Errorf("resolve executor output parent directory path: %w", err)
		}
		return nil, fmt.Errorf("executor output parent directory path %q is not absolute", parentPath)
	}
	dirFD, err := unix.Openat(parentFD, dirName, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = parentFile.Close()
		return nil, fmt.Errorf("open executor output directory: %w", err)
	}
	dirFile := os.NewFile(uintptr(dirFD), dirName)
	if dirFile == nil {
		_ = unix.Close(dirFD)
		_ = parentFile.Close()
		return nil, fmt.Errorf("wrap executor output directory descriptor")
	}
	dirInfo, statErr := dirFile.Stat()
	if statErr != nil {
		_ = dirFile.Close()
		_ = parentFile.Close()
		return nil, fmt.Errorf("inspect executor output directory: %w", statErr)
	}
	dirIdentity := fileSystemIdentity(dirFile, dirInfo)
	if dirIdentity == "" || dirIdentity != expectedDirIdentity {
		_ = dirFile.Close()
		_ = parentFile.Close()
		return nil, fmt.Errorf("executor output directory changed before supervisor startup")
	}
	entryFD, err := unix.Openat(dirFD, "result.md", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = dirFile.Close()
		_ = parentFile.Close()
		return nil, fmt.Errorf("open executor output file: %w", err)
	}
	entry := os.NewFile(uintptr(entryFD), filepath.Join(parentPath, dirName, "result.md"))
	if entry == nil {
		_ = unix.Close(entryFD)
		_ = dirFile.Close()
		_ = parentFile.Close()
		return nil, fmt.Errorf("wrap executor output file descriptor")
	}
	info, infoErr := entry.Stat()
	var stat unix.Stat_t
	statErr = unix.Fstat(entryFD, &stat)
	fileIdentity := ""
	if infoErr == nil {
		fileIdentity = fileSystemIdentity(entry, info)
	}
	if infoErr != nil || statErr != nil || !info.Mode().IsRegular() || stat.Nlink != 1 || fileIdentity == "" || fileIdentity != expectedFileIdentity {
		_ = entry.Close()
		_ = dirFile.Close()
		_ = parentFile.Close()
		switch {
		case infoErr != nil:
			return nil, fmt.Errorf("inspect executor output file: %w", infoErr)
		case statErr != nil:
			return nil, fmt.Errorf("inspect executor output file links: %w", statErr)
		case !info.Mode().IsRegular():
			return nil, fmt.Errorf("executor output is not a regular file")
		case stat.Nlink != 1:
			return nil, fmt.Errorf("executor output has multiple hard links")
		default:
			return nil, fmt.Errorf("executor output file changed before supervisor startup")
		}
	}
	return &supervisorResultAlias{
		parentFile:   parentFile,
		dirName:      dirName,
		dirInfo:      dirInfo,
		dirIdentity:  dirIdentity,
		dirFile:      dirFile,
		entry:        entry,
		fileIdentity: fileIdentity,
		filePath:     filepath.Join(parentPath, dirName, "result.md"),
		info:         info,
	}, nil
}

func (a *supervisorResultAlias) copyToResult(resultFile *os.File) (string, error) {
	if a == nil || resultFile == nil {
		return "", fmt.Errorf("executor output alias or result descriptor is unavailable")
	}
	if a.dirFile == nil || a.entry == nil {
		return "", fmt.Errorf("executor output directory or source descriptor is unavailable")
	}
	entryFD, err := unix.Openat(int(a.dirFile.Fd()), "result.md", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", fmt.Errorf("open executor output for transfer: %w", err)
	}
	entry := os.NewFile(uintptr(entryFD), a.filePath)
	if entry == nil {
		_ = unix.Close(entryFD)
		return "", fmt.Errorf("wrap executor output descriptor for transfer")
	}
	defer entry.Close()
	info, err := entry.Stat()
	if err != nil {
		return "", fmt.Errorf("inspect executor output before transfer: %w", err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(a.info, info) {
		return "", fmt.Errorf("executor output changed before transfer")
	}
	var stat unix.Stat_t
	if err := unix.Fstat(entryFD, &stat); err != nil {
		return "", fmt.Errorf("inspect executor output links: %w", err)
	}
	if stat.Nlink != 1 {
		return "", fmt.Errorf("executor output has multiple hard links")
	}
	expectedSize := info.Size()
	if err := resultFile.Truncate(0); err != nil {
		return "", fmt.Errorf("truncate reserved run result: %w", err)
	}
	if _, err := resultFile.Seek(0, io.SeekStart); err != nil {
		return "", fmt.Errorf("seek reserved run result: %w", err)
	}
	h := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(resultFile, h), io.LimitReader(entry, expectedSize+1))
	if copyErr != nil {
		return "", fmt.Errorf("copy executor output to reserved run result: %w", copyErr)
	}
	if written != expectedSize {
		return "", fmt.Errorf("executor output changed during transfer: copied %d of %d bytes", written, expectedSize)
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		return "", fmt.Errorf("inspect reserved run result after transfer: %w", err)
	}
	if resultInfo.Size() != expectedSize {
		return "", fmt.Errorf("reserved run result size %d does not match transferred %d bytes", resultInfo.Size(), expectedSize)
	}
	beforeResultSourceRecheck()
	recheckFD, err := unix.Openat(int(a.dirFile.Fd()), "result.md", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", fmt.Errorf("reopen executor output after transfer: %w", err)
	}
	recheck := os.NewFile(uintptr(recheckFD), a.filePath)
	if recheck == nil {
		_ = unix.Close(recheckFD)
		return "", fmt.Errorf("wrap executor output descriptor after transfer")
	}
	recheckInfo, recheckStatErr := recheck.Stat()
	var recheckStat unix.Stat_t
	recheckFstatErr := unix.Fstat(recheckFD, &recheckStat)
	if recheckStatErr != nil || recheckFstatErr != nil {
		_ = recheck.Close()
		if recheckStatErr != nil {
			return "", fmt.Errorf("inspect executor output after transfer: %w", recheckStatErr)
		}
		return "", fmt.Errorf("inspect executor output links after transfer: %w", recheckFstatErr)
	}
	if !recheckInfo.Mode().IsRegular() || !os.SameFile(a.info, recheckInfo) || recheckStat.Nlink != 1 {
		_ = recheck.Close()
		return "", fmt.Errorf("executor output entry changed during transfer")
	}
	if recheckInfo.Size() != expectedSize {
		_ = recheck.Close()
		return "", fmt.Errorf("executor output changed during transfer")
	}
	h2 := sha256.New()
	recheckWritten, recheckCopyErr := io.Copy(h2, io.LimitReader(recheck, expectedSize+1))
	recheckCloseErr := recheck.Close()
	if recheckCopyErr != nil {
		return "", fmt.Errorf("reread executor output after transfer: %w", recheckCopyErr)
	}
	if recheckCloseErr != nil {
		return "", fmt.Errorf("close executor output after transfer: %w", recheckCloseErr)
	}
	if recheckWritten != expectedSize || !bytes.Equal(h.Sum(nil), h2.Sum(nil)) {
		return "", fmt.Errorf("executor output changed during transfer")
	}
	if err := resultFile.Sync(); err != nil {
		return "", fmt.Errorf("sync reserved run result after transfer: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func verifyReservedResultDigest(resultFile, dirFile *os.File, expectedDigest string) error {
	if resultFile == nil || dirFile == nil {
		return fmt.Errorf("reserved result or run directory descriptor is unavailable")
	}
	expectedDigest = strings.TrimSpace(expectedDigest)
	if expectedDigest == "" {
		return fmt.Errorf("transferred result digest is unavailable")
	}
	resultInfo, err := resultFile.Stat()
	if err != nil {
		return fmt.Errorf("inspect reserved run result descriptor: %w", err)
	}
	dir := &anchoredDir{file: dirFile}
	entry, err := dir.openRead("result.md")
	if err != nil {
		return fmt.Errorf("open reserved run result for digest verification: %w", err)
	}
	entryInfo, statErr := entry.Stat()
	if statErr != nil {
		_ = entry.Close()
		return fmt.Errorf("inspect reserved run result for digest verification: %w", statErr)
	}
	if !os.SameFile(resultInfo, entryInfo) || entryInfo.Size() != resultInfo.Size() {
		_ = entry.Close()
		return fmt.Errorf("reserved run result path changed before digest verification")
	}
	h := sha256.New()
	written, copyErr := io.Copy(h, io.LimitReader(entry, resultInfo.Size()+1))
	closeErr := entry.Close()
	if copyErr != nil {
		return fmt.Errorf("hash reserved run result: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close reserved run result for digest verification: %w", closeErr)
	}
	if written != resultInfo.Size() || hex.EncodeToString(h.Sum(nil)) != expectedDigest {
		return fmt.Errorf("reserved run result bytes do not match transferred executor output")
	}
	afterInfo, afterErr := resultFile.Stat()
	if afterErr != nil {
		return fmt.Errorf("recheck reserved run result descriptor: %w", afterErr)
	}
	if afterInfo.Size() != resultInfo.Size() {
		return fmt.Errorf("reserved run result changed during digest verification")
	}
	return nil
}
func (a *supervisorResultAlias) cleanup() error {
	if a == nil {
		return nil
	}
	var cleanupErr error
	if a.dirFile != nil {
		dirFD := int(a.dirFile.Fd())
		if err := unix.Unlinkat(dirFD, "result.md", 0); err != nil && !errors.Is(err, unix.ENOENT) {
			if errors.Is(err, unix.EISDIR) || errors.Is(err, unix.EPERM) {
				if retryErr := unix.Unlinkat(dirFD, "result.md", unix.AT_REMOVEDIR); retryErr != nil && !errors.Is(retryErr, unix.ENOENT) {
					cleanupErr = fmt.Errorf("remove executor output entry: %w", retryErr)
				}
			} else {
				cleanupErr = fmt.Errorf("remove executor output entry: %w", err)
			}
		}
		if closeErr := a.dirFile.Close(); closeErr != nil && cleanupErr == nil {
			cleanupErr = fmt.Errorf("close executor output directory: %w", closeErr)
		}
		a.dirFile = nil
	}
	if a.entry != nil {
		if closeErr := a.entry.Close(); closeErr != nil && cleanupErr == nil {
			cleanupErr = fmt.Errorf("close executor output source: %w", closeErr)
		}
		a.entry = nil
	}
	if a.parentFile != nil {
		if cleanupErr == nil {
			if err := removeExecutorOutputDir(int(a.parentFile.Fd()), a.dirName, a.dirInfo, a.dirIdentity, a.fileIdentity, false); err != nil {
				cleanupErr = err
			}
		}
		if closeErr := a.parentFile.Close(); closeErr != nil && cleanupErr == nil {
			cleanupErr = fmt.Errorf("close executor output parent directory: %w", closeErr)
		}
		a.parentFile = nil
	}
	return cleanupErr
}

func markResultTransferPending(dirFile *os.File) error {
	if dirFile == nil {
		return fmt.Errorf("run directory descriptor is unavailable")
	}
	fd, err := unix.Openat(int(dirFile.Fd()), runResultTransferMarkerName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return fmt.Errorf("create result transfer marker: %w", err)
	}
	return unix.Close(fd)
}

func clearResultTransferMarker(dirFile *os.File) error {
	if dirFile == nil {
		return fmt.Errorf("run directory descriptor is unavailable")
	}
	if err := unix.Unlinkat(int(dirFile.Fd()), runResultTransferMarkerName, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("remove result transfer marker: %w", err)
	}
	return nil
}

func writeResultTransferCompleteMarker(dirFile *os.File, identity, digest string) error {
	if dirFile == nil {
		return fmt.Errorf("run directory descriptor is unavailable")
	}
	if identity == "" {
		return fmt.Errorf("result identity is unavailable")
	}
	content := identity + "\n"
	if digest != "" {
		content += digest + "\n"
	}
	dir := &anchoredDir{file: dirFile}
	if err := dir.writeFileAtomic(runResultTransferredMarkerName, []byte(content)); err != nil {
		return fmt.Errorf("write result transfer completion marker: %w", err)
	}
	return nil
}

func clearResultTransferCompleteMarker(dirFile *os.File) error {
	if dirFile == nil {
		return fmt.Errorf("run directory descriptor is unavailable")
	}
	if err := unix.Unlinkat(int(dirFile.Fd()), runResultTransferredMarkerName, 0); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("remove result transfer completion marker: %w", err)
	}
	return nil
}

// abandonSupervisorResult removes the pinned result reservation after a failed
// output transfer so partial bytes cannot be published as a completed ordinary
// result. It verifies that removal actually left the reserved pathname absent
// or empty, and truncates the held inode as a fallback when quarantine
// restoration or another cleanup failure leaves the partial entry behind.
func abandonSupervisorResult(resultFile, dirFile *os.File, lock bool) error {
	return abandonSupervisorResultMarkers(resultFile, dirFile, lock, true)
}

func abandonSupervisorResultWithoutMarkerCleanup(resultFile, dirFile *os.File, lock bool) error {
	return abandonSupervisorResultMarkers(resultFile, dirFile, lock, false)
}

func abandonSupervisorResultMarkers(resultFile, dirFile *os.File, lock bool, clearMarkers bool) error {
	var errs []error
	var info os.FileInfo
	if resultFile != nil {
		if current, err := resultFile.Stat(); err != nil {
			errs = append(errs, fmt.Errorf("inspect incomplete run result: %w", err))
		} else {
			info = current
		}
	}
	safe := false
	if dirFile != nil && info != nil {
		dir := &anchoredDir{file: dirFile}
		unlock := func() {}
		lockOK := !lock
		if lock {
			if u, err := dir.lock(); err != nil {
				errs = append(errs, fmt.Errorf("lock run directory for incomplete result cleanup: %w", err))
			} else {
				unlock = u
				lockOK = true
			}
		}
		if lockOK {
			if err := dir.removeIfMatchesChecked("result.md", info, false); err != nil {
				errs = append(errs, fmt.Errorf("remove incomplete run result: %w", err))
			}
			file, openErr := dir.openRead("result.md")
			if openErr != nil {
				if errors.Is(openErr, fs.ErrNotExist) || os.IsNotExist(openErr) {
					safe = true
				} else if resultFile != nil {
					// A restored entry may be unreadable for inspection (for example a
					// transient open failure or restrictive mode). Truncate the pinned
					// reservation through its held descriptor as the fallback.
					if truncErr := resultFile.Truncate(0); truncErr != nil {
						errs = append(errs, fmt.Errorf("truncate incomplete run result: %w", truncErr))
					} else if heldInfo, heldStatErr := resultFile.Stat(); heldStatErr != nil {
						errs = append(errs, fmt.Errorf("inspect truncated incomplete run result: %w", heldStatErr))
					} else if heldInfo.Size() == 0 {
						safe = true
					} else {
						errs = append(errs, fmt.Errorf("incomplete run result remained nonempty after truncation"))
					}
				} else {
					errs = append(errs, fmt.Errorf("verify incomplete result removal: %w", openErr))
				}
			} else {
				entryInfo, entryStatErr := file.Stat()
				if entryStatErr != nil {
					_ = file.Close()
					errs = append(errs, fmt.Errorf("inspect incomplete result after removal: %w", entryStatErr))
				} else if !os.SameFile(info, entryInfo) {
					// A different inode occupies result.md; the held partial reservation
					// is no longer exposed at the result pathname.
					_ = file.Close()
					safe = true
				} else if resultFile != nil {
					if truncErr := resultFile.Truncate(0); truncErr != nil {
						_ = file.Close()
						errs = append(errs, fmt.Errorf("truncate incomplete run result: %w", truncErr))
					} else if verifyInfo, verifyStatErr := file.Stat(); verifyStatErr != nil {
						_ = file.Close()
						errs = append(errs, fmt.Errorf("inspect truncated incomplete result: %w", verifyStatErr))
					} else {
						_ = file.Close()
						if verifyInfo.Size() == 0 {
							safe = true
						} else {
							errs = append(errs, fmt.Errorf("incomplete run result remained nonempty after truncation"))
						}
					}
				} else {
					_ = file.Close()
				}
			}
		}
		if safe && clearMarkers {
			if err := clearResultTransferCompleteMarker(dirFile); err != nil {
				errs = append(errs, err)
			} else if err := clearResultTransferMarker(dirFile); err != nil {
				errs = append(errs, err)
			}
		}
		unlock()
		_ = dir.close()
		dirFile = nil
	}
	if resultFile != nil {
		_ = resultFile.Close()
	}
	if dirFile != nil {
		_ = dirFile.Close()
	}
	if !safe && len(errs) == 0 {
		errs = append(errs, fmt.Errorf("incomplete run result could not be cleared"))
	}
	return errors.Join(errs...)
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

func cleanupVerifiedResultDescriptors(resultFile, dirFile *os.File, exitCode int, expectedDigest string) error {
	var cleanupErr error
	if resultFile != nil && dirFile != nil {
		info, statErr := resultFile.Stat()
		if statErr != nil {
			cleanupErr = fmt.Errorf("inspect supervisor result descriptor: %w", statErr)
		} else if info.Size() == 0 {
			if expectedDigest == "" || !strings.EqualFold(expectedDigest, sha256HexBytes(nil)) {
				cleanupErr = fmt.Errorf("verified run result was truncated to zero bytes after transfer")
			} else {
				dir := &anchoredDir{file: dirFile}
				cleanupErr = dir.removeIfMatches("result.md", info)
				if cleanupErr == nil {
					cleanupErr = verifyRunEntryAbsent(dir, "result.md")
				}
				if cleanupErr == nil {
					cleanupErr = clearResultTransferMarker(dirFile)
				}
				_ = dir.close()
				dirFile = nil
			}
		} else {
			dir := &anchoredDir{file: dirFile}
			cleanupErr = writeVerifiedResultSeal(dir, resultFile, info, exitCode, expectedDigest)
			if cleanupErr == nil {
				cleanupErr = writeResultTransferCompleteMarker(dirFile, fileSystemIdentity(resultFile, info), expectedDigest)
			}
			if cleanupErr == nil {
				cleanupErr = clearResultTransferMarker(dirFile)
			}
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

func verifyRunEntryAbsent(dir *anchoredDir, name string) error {
	file, err := dir.openRead(name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("verify %s removal: %w", name, err)
	}
	info, statErr := file.Stat()
	_ = file.Close()
	if statErr != nil {
		return fmt.Errorf("inspect %s after removal: %w", name, statErr)
	}
	return fmt.Errorf("%s remained after cleanup (size %d)", name, info.Size())
}

func cleanupHeldResultDescriptor(resultFile, dirFile *os.File, expectedDigest string) error {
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
				if expectedDigest == "" || !strings.EqualFold(expectedDigest, sha256HexBytes(nil)) {
					cleanupErr = fmt.Errorf("ordinary run result was truncated to zero bytes after transfer")
				} else {
					cleanupErr = dir.removeIfMatches("result.md", info)
					if cleanupErr == nil {
						cleanupErr = verifyRunEntryAbsent(dir, "result.md")
					}
					if cleanupErr == nil {
						cleanupErr = clearResultTransferCompleteMarker(dirFile)
					}
				}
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

func writeVerifiedResultSeal(dir *anchoredDir, resultFile *os.File, resultInfo os.FileInfo, exitCode int, expectedDigest string) error {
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
	written, copyErr := io.Copy(h, io.LimitReader(entry, resultInfo.Size()+1))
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
	if expectedDigest == "" || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expectedDigest) {
		return fmt.Errorf("reserved run result bytes do not match transferred executor output")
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
