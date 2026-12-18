//go:build linux || darwin

package trash

import (
	"fmt"
	"os"
	"path/filepath"
)

// Mover moves paths into one trash directory and can put them back.
// Move never deletes a path it was asked to move. In and Open make a Mover.
type Mover struct {
	dir   string
	home  string
	where string
}

func In(dir string) Mover { return Mover{dir: dir} }

// Move puts path in the trash. The info file is written first. path is
// renamed onto the same file system. A Link above root is followed,
// because that is how the caller spelled the Root. A Link beneath root
// is not followed. A rename that fails, including one onto another file
// system, leaves path where it was. Move does not copy and it does not
// delete path.
func (m Mover) Move(root, path string) error {
	return m.moveRecorded(root, path, path)
}

// MoveAs moves the tree at held and records path in the trash info.
func (m Mover) MoveAs(root, held, path string) error {
	return m.moveRecorded(root, held, path)
}

func (m Mover) moveRecorded(root, held, record string) error {
	if m.dir == "" && m.home == "" {
		return ErrUnavailable
	}
	heldAbs, err := filepath.Abs(held)
	if err != nil {
		return err
	}
	heldAbs = filepath.Clean(heldAbs)
	recordAbs, err := filepath.Abs(record)
	if err != nil {
		return err
	}
	recordAbs = filepath.Clean(recordAbs)
	trash, err := m.locate(heldAbs, root)
	if err != nil {
		return err
	}
	files, info := m.itemDirs(trash)
	if err := os.MkdirAll(files, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	name, infoPath, err := place(recordAbs, files, info)
	if err != nil {
		return err
	}
	dest := filepath.Join(files, name)
	if err := renameBetween(heldAbs, root, false, dest, "", true); err != nil {
		_ = os.Remove(infoPath)
		return err
	}
	return nil
}

// Restore puts the most recent Move of path back. path must be gone from
// where it was. The file in the trash keeps its identity.
func (m Mover) Restore(root, path string) error {
	if m.dir == "" && m.home == "" {
		return ErrUnavailable
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	trash, err := m.locate(abs, root)
	if err != nil {
		return err
	}
	files, info := m.itemDirs(trash)
	name, infoPath, err := find(abs, info)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("%s is still there, so it was not restored", abs)
	} else if !os.IsNotExist(err) {
		return err
	}
	src := filepath.Join(files, name)
	if err := renameBetween(src, "", true, abs, root, false); err != nil {
		return err
	}
	if err := os.Remove(infoPath); err != nil {
		return err
	}
	return nil
}
