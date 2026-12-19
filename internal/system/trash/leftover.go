//go:build linux || darwin || windows

package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
)

// Read lists every Leftover record under roots. A directory that cannot
// be listed is skipped. A record directory that is a Link is an error.
// The same record found under two Roots is listed once.
func Read(roots []string) ([]domain.Leftover, error) {
	var out []domain.Leftover
	seen := map[string]bool{}
	for _, root := range roots {
		if root == "" {
			continue
		}
		abs, err := absClean(root)
		if err != nil {
			return nil, err
		}
		if err := walkRecords(abs, abs, &out, seen); err != nil {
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
	return clearRecord(root, path)
}

// PutBack puts item back at its original path. Both paths must sit beneath
// root, and a Link on the way is refused, before anything is moved. A
// Candidate that is its own Root gets its children back, and a child whose
// name is already there stays in the aside directory. Any other original
// path that is already there is left alone and the record stays.
func (Mover) PutBack(root string, item domain.Leftover) (clean.PutResult, error) {
	rootAbs, err := absClean(root)
	if err != nil {
		return 0, err
	}
	path := item.Path
	aside := item.Aside
	if err := beneathRoot(rootAbs, path); err != nil {
		return 0, err
	}
	if err := beneathRoot(rootAbs, aside); err != nil {
		return 0, err
	}
	dir := item.Dir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(aside), domain.RecordDir)
	}
	if err := beneathRoot(rootAbs, dir); err != nil {
		return 0, err
	}
	asideInfo, asideErr := os.Lstat(aside)
	pathInfo, pathErr := os.Lstat(path)
	switch {
	case asideErr != nil && !os.IsNotExist(asideErr):
		return 0, asideErr
	case pathErr != nil && !os.IsNotExist(pathErr):
		return 0, pathErr
	case asideErr != nil:
		// A nested Candidate renamed beside itself can be carried into a
		// parent aside, so the recorded aside path is missing. Put that
		// tree back beside the record when it is still there. A Candidate
		// that is its own Root has the aside inside it, so the names go
		// back into that Root. A tree this Clean has already put back is
		// reported restored, so the Clean does not remove it. An aside
		// that never happened, or a Candidate that is already back in its
		// own parent, drops the record.
		home := filepath.Dir(dir)
		if carriedAside(dir) && home != filepath.Dir(path) {
			restored, keep, err := restoreCarried(rootAbs, dir, path, aside)
			if err != nil {
				return 0, err
			}
			if keep {
				return clean.PutLeft, nil
			}
			// The tree was moved back, or it already sits beside the
			// record under its own name. The original path merely
			// existing is not a restore: an own-Root record can be
			// written before the aside is created, and that Root is
			// still there.
			beside := filepath.Join(home, filepath.Base(path))
			putBack := restored || (beside != path && nameExists(beside))
			if !putBack && pathInfo != nil && !recordIn(path, dir) {
				putBack = true
			}
			if putBack {
				if err := dropFound(rootAbs, dir, path); err != nil {
					return 0, err
				}
				return clean.PutRestored, nil
			}
		}
		if err := dropFound(rootAbs, dir, path); err != nil {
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
		if err := dropFound(rootAbs, dir, path); err != nil {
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
	if err := dropFound(rootAbs, dir, path); err != nil {
		return 0, err
	}
	return clean.PutRestored, nil
}

// dropFound removes the record from the directory it was found in and from
// the directory beside the Candidate. A parent restore can move the record
// between those two before this Candidate is put back.
func dropFound(root, dir, path string) error {
	if err := dropRecord(root, dir, path); err != nil {
		return err
	}
	return clearRecord(root, path)
}

// note writes a durable record of path and aside in the directory that holds
// the aside name, before a rename. That directory is the Candidate's parent,
// so every Root that holds the aside name also holds the record. A record
// that already names a different aside for path is left in place.
func note(root, path, aside string) error {
	home := filepath.Dir(aside)
	if err := beneathRoot(root, home); err != nil {
		return err
	}
	return saveRecord(root, home, path, aside)
}

// forget removes the record for path. The record sits beside the Candidate
// or, when the Candidate is its own Root, inside that Root.
func forget(root, path string) error {
	return clearRecord(root, path)
}

// forgetEither removes a record named by any of paths. An error leaves the
// record for the next Clean.
func forgetEither(root string, paths ...string) {
	rootAbs, err := absClean(root)
	if err != nil {
		return
	}
	for _, p := range paths {
		_ = clearRecord(rootAbs, p)
	}
}

// clearRecord removes a record for path from the directory beside path and,
// when path is still a directory, from inside it.
func clearRecord(root, path string) error {
	var err error
	seen := map[string]bool{}
	for _, home := range recordHomes(root, path) {
		dir := filepath.Join(home, domain.RecordDir)
		if seen[dir] {
			continue
		}
		seen[dir] = true
		if dropErr := dropRecord(root, dir, path); dropErr != nil {
			err = errors.Join(err, dropErr)
		}
	}
	return err
}

func recordHomes(root, path string) []string {
	var homes []string
	parent := filepath.Dir(path)
	if beneathRoot(root, parent) == nil {
		homes = append(homes, parent)
	}
	info, statErr := os.Lstat(path)
	if statErr == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0 && beneathRoot(root, path) == nil {
		homes = append(homes, path)
	}
	return homes
}

// beneathRoot reports whether path is path or beneath root, and whether
// every existing component from root is a real directory or the final file.
// A Link on the way is refused. A missing final component is allowed.
func beneathRoot(root, path string) error {
	abs, err := absClean(path)
	if err != nil {
		return err
	}
	if abs != root && !contains(root, abs) {
		return fmt.Errorf("%s is outside the Root %s", path, root)
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("%s is outside the Root %s", path, root)
	}
	cur := root
	info, err := os.Lstat(cur)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a Link", cur)
	}
	if rel == "." {
		return nil
	}
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		if name == "" || name == "." {
			continue
		}
		cur = filepath.Join(cur, name)
		info, err = os.Lstat(cur)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a Link", cur)
		}
	}
	return nil
}

func marshalRecord(path, aside string) []byte {
	return []byte(strconv.Quote(path) + "\n" + strconv.Quote(aside) + "\n")
}

func unmarshalRecord(data []byte) (domain.Leftover, bool) {
	text := strings.TrimSuffix(string(data), "\n")
	line, rest, ok := strings.Cut(text, "\n")
	if !ok || strings.Contains(rest, "\n") {
		return domain.Leftover{}, false
	}
	path, err := strconv.Unquote(line)
	if err != nil {
		return domain.Leftover{}, false
	}
	aside, err := strconv.Unquote(rest)
	if err != nil || path == "" || aside == "" {
		return domain.Leftover{}, false
	}
	return domain.Leftover{Path: path, Aside: aside}, true
}

func walkRecords(root, dir string, out *[]domain.Leftover, seen map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.Name() != domain.RecordDir || !e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		if err := takeRecords(root, filepath.Join(dir, e.Name()), out, seen); err != nil {
			return err
		}
	}
	for _, e := range entries {
		if e.Name() == domain.RecordDir || !e.IsDir() || e.Type()&os.ModeSymlink != 0 {
			continue
		}
		full := filepath.Join(dir, e.Name())
		// A directory whose name is an aside name is still walked. A
		// record nested under it has to be found. A Link is not followed.
		if err := walkRecords(root, full, out, seen); err != nil {
			return err
		}
	}
	return nil
}

func nameExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// recordIn reports whether the record directory is the Candidate or inside it.
func recordIn(path, dir string) bool {
	path = filepath.Clean(path)
	dir = filepath.Clean(dir)
	return dir == path || strings.HasPrefix(dir, path+string(filepath.Separator))
}

// carriedAside reports whether dir, the record directory, sits inside a
// directory whose name is an aside name.
func carriedAside(dir string) bool {
	cur := filepath.Dir(dir)
	for {
		if strings.Contains(filepath.Base(cur), ".aside.") {
			return true
		}
		next := filepath.Dir(cur)
		if next == cur {
			return false
		}
		cur = next
	}
}

// restoreCarried puts a carried leftover back in the directory that holds
// the record. restored means the tree was put back. keep means the aside
// is still there and was not moved, so the record stays.
func restoreCarried(root, dir, path, aside string) (restored, keep bool, err error) {
	home := filepath.Dir(dir)
	localAside := filepath.Join(home, filepath.Base(aside))
	info, statErr := os.Lstat(localAside)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return false, false, nil
		}
		return false, false, statErr
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, false, nil
	}
	if err := beneathRoot(root, localAside); err != nil {
		return false, false, err
	}
	if filepath.Dir(aside) == path {
		if err := beneathRoot(root, home); err != nil {
			return false, false, err
		}
		stayed, err := restoreChildren(root, localAside, home)
		if err != nil {
			return false, false, err
		}
		if stayed {
			return false, true, nil
		}
		return true, false, nil
	}
	localPath := filepath.Join(home, filepath.Base(path))
	if _, err := os.Lstat(localPath); err == nil {
		return false, true, nil
	} else if !os.IsNotExist(err) {
		return false, false, err
	}
	if err := beneathRoot(root, localPath); err != nil {
		return false, false, err
	}
	if err := moveNew(localAside, root, localPath, root); err != nil {
		if nameTaken(err) {
			return false, true, nil
		}
		return false, false, err
	}
	return true, false, nil
}

func takeRecords(root, dir string, out *[]domain.Leftover, seen map[string]bool) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	items, err := readRecordDir(root, dir)
	if err != nil {
		return err
	}
	for _, item := range items {
		key := item.Path + "\n" + item.Aside
		if seen[key] {
			continue
		}
		seen[key] = true
		*out = append(*out, item)
	}
	return nil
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

// staleTempName reports whether name is a temp left by a Clean that is no
// longer writing it. A temp whose process is still running is left alone.
func staleTempName(name string) bool {
	if !strings.HasPrefix(name, ".tmp-") {
		return false
	}
	pid, ok := tempPID(name)
	if !ok || pid == os.Getpid() {
		return true
	}
	return !processAlive(pid)
}

func tempPID(name string) (int, bool) {
	rest, ok := strings.CutPrefix(name, ".tmp-")
	if !ok {
		return 0, false
	}
	text, _, ok := strings.Cut(rest, "-")
	if !ok || text == "" {
		return 0, false
	}
	pid, err := strconv.Atoi(text)
	if err != nil || pid <= 0 {
		return 0, false
	}
	return pid, true
}

func hasEntries(names []string) bool {
	for _, name := range names {
		if name != "." && name != ".." {
			return true
		}
	}
	return false
}
