//go:build !unix

package gira

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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

func verifiedExecutorBindingSupported() bool { return false }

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
	return &anchoredDir{root: child, path: filepath.Join(d.path, name)}, nil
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
	return d.root.Open(name)
}

func (d *anchoredDir) openAppend(name string) (*os.File, error) {
	if err := d.checkRoot(); err != nil {
		return nil, err
	}
	if err := d.rejectSymlink(name); err != nil {
		return nil, err
	}
	return d.root.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}

func (d *anchoredDir) executorResult(name string) (string, *os.File, error) {
	return "", nil, fmt.Errorf("verified run execution is not supported on this platform because the executor result destination cannot be bound to the verified directory handle")
}
