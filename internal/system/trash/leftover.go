//go:build linux || darwin || windows

package trash

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
)

// leftoverDir is the directory inside a Root that holds one file per
// Leftover. The file is written and the directory is synced before the
// Candidate is renamed, so a stop at any later point can still name both
// paths. A Candidate that is its own Root keeps this directory where it is
// while its other children move.
const leftoverDir = ".sweep-leftovers"

// Read lists every Leftover record under roots. A directory that cannot
// be listed is skipped. A record directory that cannot be read is an error.
// The same record found under two Roots is listed once.
func Read(roots []string) ([]domain.Leftover, error) {
	var out []domain.Leftover
	seen := map[string]bool{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		if err := walkRecords(root, &out, seen); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (Mover) Records(root string) ([]domain.Leftover, error) {
	return Read([]string{root})
}

func (Mover) Clear(root, path string) error {
	root, err := absClean(root)
	if err != nil {
		return err
	}
	return forget(root, path)
}

// PutBack puts item back at its original path. A Candidate that is its own
// Root gets its children back, and a child whose name is already there stays
// in the aside directory. Any other original path that is already there is
// left alone and the record stays.
func (Mover) PutBack(root string, item domain.Leftover) (clean.PutResult, error) {
	rootAbs, err := absClean(root)
	if err != nil {
		return 0, err
	}
	path := item.Path
	aside := item.Aside
	asideInfo, asideErr := os.Lstat(aside)
	pathInfo, pathErr := os.Lstat(path)
	switch {
	case asideErr != nil && !os.IsNotExist(asideErr):
		return 0, asideErr
	case pathErr != nil && !os.IsNotExist(pathErr):
		return 0, pathErr
	case asideErr != nil:
		if err := forget(rootAbs, path); err != nil {
			return 0, err
		}
		return clean.PutCleared, nil
	case contains(path, aside) && aside != path && asideInfo.IsDir():
		stayed, err := restoreChildren(rootAbs, aside, path)
		if err != nil {
			return 0, err
		}
		if stayed {
			return clean.PutLeft, nil
		}
		if err := forget(rootAbs, path); err != nil {
			return 0, err
		}
		return clean.PutRestored, nil
	case pathInfo != nil:
		return clean.PutLeft, nil
	}
	if err := moveNew(aside, rootAbs, path, rootAbs); err != nil {
		if nameTaken(err) {
			return clean.PutLeft, nil
		}
		return 0, err
	}
	if err := forget(rootAbs, path); err != nil {
		return 0, err
	}
	return clean.PutRestored, nil
}

// note writes a durable record of path and aside inside root before a rename.
// An earlier record for path is removed first.
func note(root, path, aside string) error {
	dir := filepath.Join(root, leftoverDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(dir)); err != nil {
		return err
	}
	if err := forget(root, path); err != nil {
		return err
	}
	id, err := nextID(dir)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.WriteString(path + "\n" + aside + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, id)); err != nil {
		return err
	}
	ok = true
	return syncDir(dir)
}

// forgetEither removes a record named by any of paths. The root is cleaned
// first. An error leaves the record for the next Clean.
func forgetEither(root string, paths ...string) {
	rootAbs, err := absClean(root)
	if err != nil {
		return
	}
	for _, p := range paths {
		_ = forget(rootAbs, p)
	}
}

// forget removes the record whose original path or aside path is path.
// A missing record is not an error. root is already clean and absolute.
func forget(root, path string) error {
	dir := filepath.Join(root, leftoverDir)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	removed := false
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		full := filepath.Join(dir, e.Name())
		item, ok := readRecord(full)
		if !ok {
			continue
		}
		if item.Path != path && item.Aside != path {
			continue
		}
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return err
		}
		removed = true
	}
	if !removed {
		return nil
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(left) == 0 {
		if err := os.Remove(dir); err != nil && !os.IsNotExist(err) {
			return err
		}
		return syncDir(filepath.Dir(dir))
	}
	return syncDir(dir)
}

func nextID(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, e := range entries {
		used[e.Name()] = true
	}
	for n := 1; n < 100000; n++ {
		id := strconv.Itoa(n)
		if !used[id] {
			return id, nil
		}
	}
	return "", errors.New("no free name")
}

func walkRecords(dir string, out *[]domain.Leftover, seen map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.Name() != leftoverDir || !e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if err := readRecordDir(filepath.Join(dir, e.Name()), out, seen); err != nil {
			return err
		}
	}
	for _, e := range entries {
		if e.Name() == leftoverDir || !e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if strings.Contains(e.Name(), ".aside.") {
			continue
		}
		if err := walkRecords(filepath.Join(dir, e.Name()), out, seen); err != nil {
			return err
		}
	}
	return nil
}

func readRecordDir(dir string, out *[]domain.Leftover, seen map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		item, ok := readRecord(filepath.Join(dir, e.Name()))
		if !ok {
			continue
		}
		key := item.Path + "\n" + item.Aside
		if seen[key] {
			continue
		}
		seen[key] = true
		*out = append(*out, item)
	}
	return nil
}

func readRecord(path string) (domain.Leftover, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.Leftover{}, false
	}
	text := string(data)
	original, aside, ok := strings.Cut(text, "\n")
	if !ok {
		return domain.Leftover{}, false
	}
	aside = strings.TrimSuffix(aside, "\n")
	if original == "" || aside == "" || strings.Contains(aside, "\n") {
		return domain.Leftover{}, false
	}
	return domain.Leftover{Path: original, Aside: aside}, true
}

// restoreChildren moves the names in held back into path. A name that is
// already in path stays in held. stayed is true when any name stayed.
// When nothing stayed, held is removed.
func restoreChildren(root, held, path string) (stayed bool, err error) {
	names, err := namesIn(root, held)
	if err != nil {
		return false, err
	}
	var moved []string
	for _, name := range names {
		if name == "." || name == ".." {
			continue
		}
		dest := filepath.Join(path, name)
		if _, statErr := os.Lstat(dest); statErr == nil {
			stayed = true
			continue
		} else if !os.IsNotExist(statErr) {
			return stayed, statErr
		}
		if err := moveNew(filepath.Join(held, name), root, dest, root); err != nil {
			if nameTaken(err) {
				stayed = true
				continue
			}
			if backErr := restoreNames(root, path, held, moved); backErr != nil {
				return true, errors.Join(err, backErr)
			}
			return false, err
		}
		moved = append(moved, name)
	}
	if stayed {
		return true, nil
	}
	return false, removeEmptyName(root, filepath.Dir(held), filepath.Base(held))
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	err = f.Sync()
	cerr := f.Close()
	if err != nil {
		if syncUnsupported(err) {
			return nil
		}
		return err
	}
	return cerr
}

func syncUnsupported(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	if errno == syscall.EINVAL || errno == syscall.ENOTSUP {
		return true
	}
	// Windows reports ERROR_INVALID_FUNCTION for a directory sync.
	return runtime.GOOS == "windows" && errno == 1
}
