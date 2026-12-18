//go:build linux || darwin || windows

package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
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
	rootAbs, err := absClean(root)
	if err != nil {
		return err
	}
	if contains(pathAbs, heldAbs) && heldAbs != pathAbs {
		if err := restoreInside(rootAbs, heldAbs, pathAbs); err != nil {
			return err
		}
		forgetEither(root, held, path)
		return nil
	}
	if err := moveNew(heldAbs, rootAbs, pathAbs, rootAbs); err != nil {
		return err
	}
	forgetEither(root, held, path)
	return nil
}

// Release removes path when it is still the empty directory id names. A
// missing path, a Link, a different file, and a directory that holds a
// name are left alone. The open does not follow a Link at root or beneath
// it, so a Link swapped in above path cannot remove a directory outside
// every Root. An error removing the shell is not returned: the tree is
// already taken, and the shell staying is not a failed removal.
func (Mover) Release(root, path string, id scan.FileID) error {
	abs, err := absClean(path)
	if err != nil {
		return nil
	}
	rootAbs, err := absClean(root)
	if err != nil {
		return nil
	}
	return releaseIf(rootAbs, abs, id)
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
		if _, statErr := os.Lstat(dest); statErr == nil {
			continue
		} else if !os.IsNotExist(statErr) {
			return "", statErr
		}
		// The record is durable before the rename, and it keeps the path
		// the caller spelled.
		if err := note(rootAbs, path, dest); err != nil {
			return "", err
		}
		err := moveNew(abs, rootAbs, dest, rootAbs)
		if err == nil {
			holdWhile()
			return dest, nil
		}
		_ = forget(rootAbs, path)
		last = err
		if !nameTaken(err) {
			return "", err
		}
	}
	return "", last
}

// holdWhile waits while the file named by SWEEP_HOLD exists. A test sets
// that file so a kill lands after the aside name exists and before the
// Clean goes on to trash or delete.
func holdWhile() {
	name := os.Getenv("SWEEP_HOLD")
	if name == "" {
		return
	}
	for {
		_, err := os.Lstat(name)
		if err != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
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
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", &os.PathError{Op: "rename", Path: path, Err: errors.New("it is a Link")}
	}
	base := filepath.Base(path)
	for n := 1; n < 100000; n++ {
		name := fmt.Sprintf(".%s.aside.%d", base, n)
		dest := filepath.Join(path, name)
		if _, statErr := os.Lstat(dest); statErr == nil {
			continue
		} else if !os.IsNotExist(statErr) {
			return "", statErr
		}
		if err := note(root, path, dest); err != nil {
			return "", err
		}
		err := mkdirIn(root, path, name, info.Mode())
		if err != nil {
			_ = forget(root, path)
			if os.IsExist(err) {
				continue
			}
			return "", err
		}
		if err := moveChildren(root, path, dest, name); err != nil {
			if backErr := restoreInside(root, dest, path); backErr != nil {
				return "", errors.Join(err, backErr)
			}
			_ = forget(root, path)
			return "", err
		}
		if err := setMtimeIn(root, path, name, info.ModTime()); err != nil {
			if backErr := restoreInside(root, dest, path); backErr != nil {
				return "", errors.Join(err, backErr)
			}
			_ = forget(root, path)
			return "", err
		}
		if err := setModeIn(root, path, name, info.Mode()); err != nil {
			if backErr := restoreInside(root, dest, path); backErr != nil {
				return "", errors.Join(err, backErr)
			}
			_ = forget(root, path)
			return "", err
		}
		holdWhile()
		return dest, nil
	}
	return "", fs.ErrExist
}

func moveChildren(root, path, dest, aside string) error {
	names, err := namesIn(root, path)
	if err != nil {
		return err
	}
	for _, name := range names {
		if name == "." || name == ".." || name == aside || name == domain.RecordDir {
			continue
		}
		if err := moveNew(filepath.Join(path, name), root, filepath.Join(dest, name), root); err != nil {
			return err
		}
	}
	return nil
}

func restoreInside(root, held, path string) error {
	names, err := namesIn(root, held)
	if err != nil {
		return err
	}
	var moved []string
	for _, name := range names {
		if name == "." || name == ".." {
			continue
		}
		if err := moveNew(filepath.Join(held, name), root, filepath.Join(path, name), root); err != nil {
			if backErr := restoreNames(root, path, held, moved); backErr != nil {
				return errors.Join(err, backErr)
			}
			return err
		}
		moved = append(moved, name)
	}
	return removeEmptyName(root, filepath.Dir(held), filepath.Base(held))
}

func restoreNames(root, fromDir, toDir string, names []string) error {
	var err error
	for i := len(names) - 1; i >= 0; i-- {
		if moveErr := moveNew(filepath.Join(fromDir, names[i]), root, filepath.Join(toDir, names[i]), root); moveErr != nil {
			err = errors.Join(err, moveErr)
		}
	}
	return err
}

func absClean(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}
