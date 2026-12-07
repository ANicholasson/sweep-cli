//go:build linux || darwin

package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// RenameAside renames path to a free name in its parent directory. An
// existing name is left alone. On error, path is unchanged.
func (Mover) RenameAside(root, path string) (string, error) {
	abs, err := absClean(path)
	if err != nil {
		return "", err
	}
	parent := filepath.Dir(abs)
	base := filepath.Base(abs)
	var last error
	for n := 1; n < 100000; n++ {
		dest := filepath.Join(parent, fmt.Sprintf(".%s.aside.%d", base, n))
		err := renameNoReplace(abs, root, dest, root)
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

// MoveBack renames held to path. An existing path is left alone and held
// stays where it is.
func (Mover) MoveBack(root, held, path string) error {
	heldAbs, err := absClean(held)
	if err != nil {
		return err
	}
	pathAbs, err := absClean(path)
	if err != nil {
		return err
	}
	return renameNoReplace(heldAbs, root, pathAbs, root)
}

func absClean(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func nameTaken(err error) bool {
	return errors.Is(err, os.ErrExist) || errors.Is(err, syscall.ENOTEMPTY)
}
