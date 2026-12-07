//go:build linux || darwin || windows

package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// RenameAside renames path to a free name inside root and returns that
// path. A Candidate that is its own Root is renamed to a name inside that
// Root. An existing name is left alone. On error, path is unchanged.
func (Mover) RenameAside(root, path string) (string, error) {
	return renameAside(root, path)
}

// MoveBack puts the tree at held back at path. An existing path is left
// alone. On error, held is unchanged when the rename was of the whole tree.
func (Mover) MoveBack(root, held, path string) error {
	heldAbs, err := absClean(held)
	if err != nil {
		return err
	}
	pathAbs, err := absClean(path)
	if err != nil {
		return err
	}
	if contains(pathAbs, heldAbs) && heldAbs != pathAbs {
		return restoreInside(root, heldAbs, pathAbs)
	}
	return moveNew(heldAbs, root, pathAbs, root)
}

// Release removes path when it is an empty directory. A missing path, and
// a directory that still holds a name, are left as they are.
func (Mover) Release(_, path string) error {
	abs, err := absClean(path)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(abs)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return nil
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() {
		return nil
	}
	return os.Remove(abs)
}

func renameAside(root, path string) (string, error) {
	abs, err := absClean(path)
	if err != nil {
		return "", err
	}
	rootAbs, err := absClean(root)
	if err != nil {
		return "", err
	}
	if !insideParent(rootAbs, abs) {
		return renameInside(rootAbs, abs)
	}
	parent := filepath.Dir(abs)
	base := filepath.Base(abs)
	var last error
	for n := 1; n < 100000; n++ {
		dest := filepath.Join(parent, fmt.Sprintf(".%s.aside.%d", base, n))
		err := moveNew(abs, rootAbs, dest, rootAbs)
		if err == nil {
			return dest, nil
		}
		last = err
		if !nameTaken(err) {
			return "", err
		}
	}
	return "", last
}

func insideParent(root, path string) bool {
	if path == root {
		return false
	}
	parent := filepath.Dir(path)
	return parent == root || contains(root, parent)
}

func renameInside(root, path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	base := filepath.Base(path)
	for n := 1; n < 100000; n++ {
		name := fmt.Sprintf(".%s.aside.%d", base, n)
		dest := filepath.Join(path, name)
		err := os.Mkdir(dest, 0o700)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			if rmErr := os.Remove(dest); rmErr != nil {
				return "", errors.Join(err, rmErr)
			}
			return "", err
		}
		for _, e := range entries {
			if e.Name() == name {
				continue
			}
			from := filepath.Join(path, e.Name())
			to := filepath.Join(dest, e.Name())
			if err := moveNew(from, root, to, root); err != nil {
				if backErr := restoreInside(root, dest, path); backErr != nil {
					return "", errors.Join(err, backErr)
				}
				return "", err
			}
		}
		if err := os.Chtimes(dest, info.ModTime(), info.ModTime()); err != nil {
			if backErr := restoreInside(root, dest, path); backErr != nil {
				return "", errors.Join(err, backErr)
			}
			return "", err
		}
		return dest, nil
	}
	return "", fs.ErrExist
}

func restoreInside(root, held, path string) error {
	entries, err := os.ReadDir(held)
	if err != nil {
		return err
	}
	for _, e := range entries {
		from := filepath.Join(held, e.Name())
		to := filepath.Join(path, e.Name())
		if err := moveNew(from, root, to, root); err != nil {
			return err
		}
	}
	return os.Remove(held)
}

func absClean(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}
