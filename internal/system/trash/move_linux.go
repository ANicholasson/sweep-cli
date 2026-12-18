//go:build linux

package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// errNoFileSystemTrash is the failure when this file system's own trash
// cannot be used. The Candidate stays. It is not copied to the home trash.
var errNoFileSystemTrash = errors.New("this file system has no trash, so nothing was moved; use --delete to remove it")

// errHoldsMount is the failure when a mount point is inside the Candidate.
// The tree stays, so emptying the trash cannot delete into that mount.
var errHoldsMount = errors.New("the Candidate holds a mount point, so it was left in place")

// Open is the user's trash. A Candidate on the same file system as the home
// trash goes to $XDG_DATA_HOME/Trash, or to $HOME/.local/share/Trash when
// XDG_DATA_HOME is unset or not absolute. A Candidate on another file system
// goes to that file system's trash. The directory is created when a path is
// moved, not before.
func Open() (Mover, error) {
	dir, err := dataHome()
	if err != nil {
		return Mover{}, err
	}
	return Mover{home: dir}, nil
}

func dataHome() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" && filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if home == "" {
		return "", ErrUnavailable
	}
	return filepath.Join(home, ".local", "share"), nil
}

func (m Mover) locate(abs, root string) (string, error) {
	if m.dir != "" {
		return m.dir, nil
	}
	if m.home == "" {
		return "", ErrUnavailable
	}
	// A Link at the home trash is followed, because that is where the files
	// land. The Candidate is not: deviceOf stays on the spelled path.
	// A Trash that cannot be resolved still yields the file system it sits
	// on, so a Candidate on another file system is not blocked.
	homeDev, err := resolvedDevice(filepath.Join(m.home, "Trash"))
	if err != nil {
		return "", err
	}
	pathDev, err := deviceOf(abs)
	if err != nil {
		return "", err
	}
	if pathDev == homeDev {
		return filepath.Join(m.home, "Trash"), nil
	}
	// The Root's spelling is resolved only above the Root, so a Link
	// beneath it does not choose another file system's trash.
	top, err := topDir(abs, root)
	if err != nil {
		return "", err
	}
	return topTrash(top)
}

func recordedPath(m Mover, abs, root, trash string) (string, error) {
	if m.dir != "" || m.home == "" || trash == filepath.Join(m.home, "Trash") {
		return abs, nil
	}
	top, err := topDir(abs, root)
	if err != nil {
		return "", err
	}
	resolved, err := resolveAboveRoot(abs, root)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(top, resolved)
	if err != nil || !relativeInside(rel) {
		return "", errNoFileSystemTrash
	}
	return rel, nil
}

func relativeInside(rel string) bool {
	// "." is the top directory. A Candidate that is that Root is renamed
	// aside inside it, and the info file records the top directory.
	if rel == "." {
		return true
	}
	if rel == "" || rel == ".." || filepath.IsAbs(rel) {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// topTrash is $topdir/.Trash/$uid when $topdir/.Trash is a directory with
// the sticky bit set and is not a Link. Otherwise it is $topdir/.Trash-$uid.
// A failure of the first, including a refusal to create the user directory,
// falls through to the second. When neither can be used, the error says so.
func topTrash(top string) (string, error) {
	uid := strconv.Itoa(os.Getuid())
	if sharedTrashOK(filepath.Join(top, ".Trash")) {
		dir := filepath.Join(top, ".Trash", uid)
		if err := ensureTrashDir(dir); err == nil {
			return dir, nil
		}
	}
	dir := filepath.Join(top, ".Trash-"+uid)
	if err := ensureTrashDir(dir); err != nil {
		return "", errNoFileSystemTrash
	}
	return dir, nil
}

func sharedTrashOK(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return false
	}
	return info.Mode()&os.ModeSticky != 0
}

func ensureTrashDir(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return os.Mkdir(path, 0o700)
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%s is not a trash directory", path)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid != uint32(os.Getuid()) {
		return fmt.Errorf("%s is not a trash directory for this user", path)
	}
	return nil
}

// resolveAboveRoot resolves a Link above root, so the top directory is the
// mount that holds the file. A Link at root or beneath it stays spelled.
func resolveAboveRoot(path, root string) (string, error) {
	path = filepath.Clean(path)
	root = filepath.Clean(root)
	if root != "" && contains(root, path) {
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return "", err
		}
		if rel == "." {
			return resolved, nil
		}
		return filepath.Join(resolved, rel), nil
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", err
		}
		return path, nil
	}
	return resolved, nil
}

func topDir(path, root string) (string, error) {
	resolved, err := resolveAboveRoot(path, root)
	if err != nil {
		return "", err
	}
	dev, err := deviceOf(resolved)
	if err != nil {
		return "", err
	}
	cur := filepath.Clean(resolved)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur, nil
		}
		parentDev, err := deviceOf(parent)
		if err != nil {
			return "", err
		}
		if parentDev != dev {
			return cur, nil
		}
		cur = parent
	}
}

// resolvedDevice is the file system path will be created on. Links are
// followed. A component that is missing, or that exists but cannot be
// resolved, uses the nearest ancestor that can.
func resolvedDevice(path string) (uint64, error) {
	cur := filepath.Clean(path)
	var first error
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			dev, statErr := statDevice(resolved)
			if statErr == nil {
				return dev, nil
			}
			err = statErr
		}
		if first == nil {
			first = err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return 0, first
		}
		cur = parent
	}
}

func statDevice(path string) (uint64, error) {
	var st syscall.Stat_t
	if err := syscall.Lstat(path, &st); err != nil {
		return 0, err
	}
	return uint64(st.Dev), nil
}

func deviceOf(path string) (uint64, error) {
	cur := filepath.Clean(path)
	for {
		dev, err := statDevice(cur)
		if err == nil {
			return dev, nil
		}
		if !os.IsNotExist(err) {
			return 0, err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return 0, err
		}
		cur = parent
	}
}

// refuseMount reports a mount inside path. The directory is opened from
// root one component at a time, the same walk as openBeneath, so a Link
// that replaced the Root or a directory on the way is not listed. The
// final component may be a file or a Link; that has no tree to search.
// A mount inside the tree would be renamed with it.
func refuseMount(path, root string) error {
	parent := filepath.Dir(path)
	name := filepath.Base(path)
	dirfd, err := openForMount(parent, root)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(dirfd) }()
	fd, err := openAt(dirfd, name, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
			return nil
		}
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	return walkMount(fd)
}

// openForMount is the Root walk openBeneath uses. Root "/" contains every
// absolute path, which contains does not report, so that Root is walked
// from "/" one component at a time instead of opened by its spelling.
func openForMount(dir, root string) (int, error) {
	dir = filepath.Clean(dir)
	root = filepath.Clean(root)
	if root == string(filepath.Separator) && filepath.IsAbs(dir) {
		return walkFromSlash(dir)
	}
	return openBeneath(dir, root)
}

func walkFromSlash(dir string) (int, error) {
	fd, err := openFinalNoFollow(string(filepath.Separator))
	if err != nil {
		return -1, err
	}
	if dir == string(filepath.Separator) {
		return fd, nil
	}
	for _, name := range strings.Split(strings.TrimPrefix(dir, string(filepath.Separator)), string(filepath.Separator)) {
		if name == "" || name == "." {
			continue
		}
		next, err := openAt(fd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
		_ = syscall.Close(fd)
		if err != nil {
			return -1, &os.PathError{Op: "open", Path: dir, Err: err}
		}
		fd = next
	}
	return fd, nil
}

func walkMount(fd int) error {
	names, err := namesOf(fd)
	if err != nil {
		return err
	}
	for _, name := range names {
		if name == "." || name == ".." {
			continue
		}
		child, err := openChild(fd, name)
		if err != nil {
			if errors.Is(err, syscall.EXDEV) {
				return errHoldsMount
			}
			if errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
				continue
			}
			return err
		}
		err = walkMount(child)
		_ = syscall.Close(child)
		if err != nil {
			return err
		}
	}
	return nil
}

func itemDirs(trash string) (string, string) {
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
