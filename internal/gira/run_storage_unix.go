//go:build unix

package gira

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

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

func verifiedExecutorBindingSupported() bool { return true }

func walkVerifiedDirPath(path string, create bool) (*anchoredDir, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("verified state path %q is not absolute", path)
	}
	rootFD, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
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
		flags := unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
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
	childFD, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	return newAnchoredDir(childFD, filepath.Join(d.path, name)), nil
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
	if info.IsDir() {
		return false, fmt.Errorf("%q is a directory", filepath.Join(d.path, name))
	}
	return info.Size() > 0, nil
}

func (d *anchoredDir) executorResult(name string) (string, *os.File, error) {
	if d == nil || d.file == nil {
		return "", nil, fmt.Errorf("verified directory handle is closed")
	}
	fdDir := "/proc/self/fd"
	if info, err := os.Stat(fdDir); err != nil || !info.IsDir() {
		fdDir = "/dev/fd"
		if info, err := os.Stat(fdDir); err != nil || !info.IsDir() {
			return "", nil, fmt.Errorf("cannot bind executor result destination: no fd directory available")
		}
	}
	// ExtraFiles[0] is fd 3 in the child process on Unix.
	return fdDir + "/3/" + name, d.file, nil
}

func (d *anchoredDir) openRead(name string) (*os.File, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	fileFD, err := unix.Openat(fd, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	return os.NewFile(uintptr(fileFD), filepath.Join(d.path, name)), nil
}

func (d *anchoredDir) openAppend(name string) (*os.File, error) {
	fd, err := d.dirFD()
	if err != nil {
		return nil, err
	}
	fileFD, err := unix.Openat(fd, name, unix.O_WRONLY|unix.O_CREAT|unix.O_APPEND|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: filepath.Join(d.path, name), Err: err}
	}
	return os.NewFile(uintptr(fileFD), filepath.Join(d.path, name)), nil
}
