//go:build linux

package trash

import (
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

// Open is the trash in $SWEEP_TRASH when that is set, and otherwise in
// $XDG_DATA_HOME/Trash, or in $HOME/.local/share/Trash when XDG_DATA_HOME
// is unset. SWEEP_TRASH is for tests. The directory is created when a
// path is moved, not before.
func Open() (Mover, error) {
	var chosen Mover
	if ok, err := applySweepTrash(&chosen); ok || err != nil {
		return chosen, err
	}
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Mover{}, err
		}
		dir = filepath.Join(home, ".local", "share")
	}
	return In(filepath.Join(dir, "Trash")), nil
}

func (m Mover) locate(string, string) (string, error) {
	if m.dir == "" {
		return "", ErrUnavailable
	}
	return m.dir, nil
}

func (Mover) itemDirs(trash string) (string, string) {
	return filepath.Join(trash, "files"), filepath.Join(trash, "info")
}

func renameAt(olddirfd int, oldpath string, newdirfd int, newpath string) error {
	return syscall.Renameat(olddirfd, oldpath, newdirfd, newpath)
}

func renameExclusive(olddirfd int, oldpath string, newdirfd int, newpath string) error {
	return unix.Renameat2(olddirfd, oldpath, newdirfd, newpath, unix.RENAME_NOREPLACE)
}

func openAt(dirfd int, path string, flags int, mode uint32) (int, error) {
	return syscall.Openat(dirfd, path, flags, mode)
}
