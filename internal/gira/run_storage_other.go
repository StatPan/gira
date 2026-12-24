//go:build !unix

package gira

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type anchoredDir struct {
	path string
}

func openVerifiedDirPath(path string) (*anchoredDir, error) {
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("verified state path %q is not absolute", path)
	}
	if err := ensurePhysicalDir(path); err != nil {
		return nil, err
	}
	return &anchoredDir{path: path}, nil
}

func ensurePhysicalDir(path string) error {
	volume := filepath.VolumeName(path)
	current := volume + string(os.PathSeparator)
	if volume == "" {
		current = string(os.PathSeparator)
	}
	for _, part := range strings.Split(path[len(volume):], string(os.PathSeparator)) {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			return fmt.Errorf("verified state path %q contains ..", path)
		}
		candidate := filepath.Join(current, part)
		info, err := os.Lstat(candidate)
		if err != nil {
			if !os.IsNotExist(err) {
				return fmt.Errorf("inspect verified state path %q: %w", candidate, err)
			}
			if err := os.Mkdir(candidate, 0o700); err != nil {
				if !os.IsExist(err) {
					return fmt.Errorf("create verified state directory %q: %w", candidate, err)
				}
				info, err = os.Lstat(candidate)
				if err != nil {
					return fmt.Errorf("inspect verified state path %q: %w", candidate, err)
				}
			} else {
				current = candidate
				continue
			}
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("verified state path %q is not a physical directory", candidate)
		}
		current = candidate
	}
	return nil
}

func (d *anchoredDir) close() error { return nil }

func (d *anchoredDir) mkdir(name string) error {
	if err := os.Mkdir(filepath.Join(d.path, name), 0o700); err != nil {
		return err
	}
	return nil
}

func (d *anchoredDir) openSubdir(name string) (*anchoredDir, error) {
	child := filepath.Join(d.path, name)
	info, err := os.Lstat(child)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("verified run directory %q is not a physical directory", child)
	}
	return &anchoredDir{path: child}, nil
}

func (d *anchoredDir) writeFile(name string, data []byte, exclusive bool) error {
	flags := os.O_WRONLY | os.O_CREATE
	if exclusive {
		flags |= os.O_EXCL
	} else {
		flags |= os.O_TRUNC
	}
	file, err := os.OpenFile(filepath.Join(d.path, name), flags, 0o600)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func (d *anchoredDir) openRead(name string) (*os.File, error) {
	return os.Open(filepath.Join(d.path, name))
}

func (d *anchoredDir) openAppend(name string) (*os.File, error) {
	return os.OpenFile(filepath.Join(d.path, name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
}
