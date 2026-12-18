//go:build windows

package trash

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// dirMoveAs puts the tree at held into m.dir and records record.
func (m Mover) dirMoveAs(root, held, record string) error {
	if m.dir == "" {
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
	files := filepath.Join(m.dir, "files")
	info := filepath.Join(m.dir, "info")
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
	// A Link above the Root is followed. A Link beneath it is not. The
	// trash may sit behind a Link.
	if err := renameBetween(heldAbs, root, false, dest, "", true); err != nil {
		_ = os.Remove(infoPath)
		return err
	}
	return nil
}

// dirRestore puts the most recent Move of path back. path must be gone
// from where it was. The file in the trash keeps its identity.
func (m Mover) dirRestore(root, path string) error {
	if m.dir == "" {
		return ErrUnavailable
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	name, infoPath, err := find(abs, filepath.Join(m.dir, "info"))
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("%s is still there, so it was not restored", abs)
	} else if !os.IsNotExist(err) {
		return err
	}
	src := filepath.Join(m.dir, "files", name)
	// The trash may sit behind a Link. The path is put back through the
	// Root's spelling, and a Link beneath the Root is not followed.
	if err := renameBetween(src, "", true, abs, root, false); err != nil {
		return err
	}
	if err := os.Remove(infoPath); err != nil {
		return err
	}
	return nil
}

// contains reports whether path is root or lies beneath it. The comparison
// is the cleaned text, which is the spelling the Plan recorded.
func contains(root, path string) bool {
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}
