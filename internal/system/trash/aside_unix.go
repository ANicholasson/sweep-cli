//go:build linux || darwin

package trash

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"golang.org/x/sys/unix"
)

func moveNew(oldpath, oldRoot, newpath, newRoot string) error {
	return renameNoReplace(oldpath, oldRoot, newpath, newRoot)
}

func nameTaken(err error) bool {
	return errors.Is(err, os.ErrExist) || errors.Is(err, syscall.ENOTEMPTY)
}

func mkdirIn(root, dir, name string, mode os.FileMode) error {
	fd, err := openBeneath(dir, root)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	if err := unix.Mkdirat(fd, name, unixMode(mode)); err != nil {
		return &os.PathError{Op: "mkdir", Path: name, Err: err}
	}
	return nil
}

func setModeIn(root, dir, name string, mode os.FileMode) error {
	parent, err := openBeneath(dir, root)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(parent) }()
	child, err := openAt(parent, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return &os.PathError{Op: "chmod", Path: name, Err: err}
	}
	defer func() { _ = syscall.Close(child) }()
	if err := unix.Fchmod(child, unixMode(mode)); err != nil {
		return &os.PathError{Op: "chmod", Path: name, Err: err}
	}
	return nil
}

func unixMode(mode os.FileMode) uint32 {
	perm := uint32(mode.Perm())
	if mode&os.ModeSetuid != 0 {
		perm |= unix.S_ISUID
	}
	if mode&os.ModeSetgid != 0 {
		perm |= unix.S_ISGID
	}
	if mode&os.ModeSticky != 0 {
		perm |= unix.S_ISVTX
	}
	return perm
}

func namesIn(root, dir string) ([]string, error) {
	fd, err := openBeneath(dir, root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = syscall.Close(fd) }()
	return namesOf(fd)
}

func setMtimeIn(root, dir, name string, when time.Time) error {
	parent, err := openBeneath(dir, root)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(parent) }()
	ts := unix.NsecToTimespec(when.UnixNano())
	if err := unix.UtimesNanoAt(parent, name, []unix.Timespec{ts, ts}, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return &os.PathError{Op: "chtimes", Path: name, Err: err}
	}
	return nil
}

func removeEmptyName(root, dir, name string) error {
	parent, child, err := openEmpty(root, dir, name)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(parent) }()
	if child < 0 {
		return &os.PathError{Op: "remove", Path: name, Err: syscall.ENOTEMPTY}
	}
	if err := syscall.Close(child); err != nil {
		return err
	}
	if err := unix.Unlinkat(parent, name, unix.AT_REMOVEDIR); err != nil {
		return &os.PathError{Op: "remove", Path: name, Err: err}
	}
	return nil
}

func releaseIf(root, path string, id scan.FileID) error {
	name := filepath.Base(path)
	parent, child, err := openEmpty(root, filepath.Dir(path), name)
	if err != nil {
		return nil
	}
	defer func() { _ = syscall.Close(parent) }()
	if child < 0 {
		return nil
	}
	var st unix.Stat_t
	statErr := unix.Fstat(child, &st)
	closeErr := syscall.Close(child)
	if statErr != nil || closeErr != nil || uint64(st.Dev) != id.Volume || uint64(st.Ino) != id.File {
		return nil
	}
	if err := unix.Unlinkat(parent, name, unix.AT_REMOVEDIR); err != nil {
		return nil
	}
	return nil
}

// openEmpty opens dir without following a Link at root or beneath it, and
// opens name the same way when it is an empty directory. child is -1 when
// name is a Link, is not a directory, or still holds a name. The caller
// closes both descriptors.
func openEmpty(root, dir, name string) (parent, child int, err error) {
	if name == "" || name == "." || name == ".." {
		return -1, -1, &os.PathError{Op: "open", Path: name, Err: syscall.EINVAL}
	}
	parent, err = openBeneath(dir, root)
	if err != nil {
		return -1, -1, err
	}
	child, err = openAt(parent, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return parent, -1, nil
	}
	names, nerr := namesOf(child)
	if nerr != nil {
		_ = syscall.Close(child)
		return parent, -1, nil
	}
	for _, n := range names {
		if n != "." && n != ".." {
			_ = syscall.Close(child)
			return parent, -1, nil
		}
	}
	return parent, child, nil
}
