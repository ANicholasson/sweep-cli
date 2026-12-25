// Package git asks the git program whether a path holds a file it tracks.
// It only reads. It never runs a git command that writes, and the index of
// a repository it asks about stays byte for byte as it was.
package git

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

// Local is the git program on this machine.
type Local struct {
	// Bin is the program to run. Empty runs git from PATH.
	Bin string
}

var _ safety.Git = Local{}

// State reports whether any repository whose work tree contains path tracks
// a file beneath it, not only the nearest one. An empty answer inside a
// work tree is Untracked, except a file named .git, which is Unknown. A
// non-empty answer is Tracked. "not a git repository" is Outside when no
// directory from path upward holds a .git entry. A symlink on the way is
// followed first, because that is the path git searches. On macOS and
// Windows a directory name is matched without regard to case, so an index
// entry that differs only in case from the name on disk still counts.
//
// A .git entry git cannot read, including one git skipped to answer from a
// repository above it, a missing program, and any failed question are
// Unknown. State only sees a repository a .git entry in the work tree
// points at.
//
// A repository nested inside path is a separate work tree. The nearest
// listing does not include its tracked files, so State asks each nested
// repository before it reports Outside or Untracked. A git failure there
// is Unknown.
func (l Local) State(path string) safety.State {
	if regularFile(path) {
		return l.fileState(path)
	}
	state := l.ask(path)
	switch state {
	case safety.Tracked, safety.Unknown:
		return state
	}
	nested, err := l.nested(path)
	if err != nil || nested == safety.Unknown {
		return safety.Unknown
	}
	if nested == safety.Tracked {
		return safety.Tracked
	}
	return state
}

func regularFile(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular()
}

func (l Local) fileState(path string) safety.State {
	dir, name := filepath.Dir(path), filepath.Base(path)
	out, err := l.git(dir, "ls-files", "-z", "--", ":(literal)"+name)
	if err != nil {
		return notRepository(err, dir)
	}
	top, skipped, ok := l.workTree(dir)
	if !ok || skipped {
		return safety.Unknown
	}
	if len(bytes.Trim(out, "\x00")) != 0 {
		return safety.Tracked
	}
	state := l.beyondNearest(dir, top, path)
	if state == safety.Untracked && name == ".git" {
		return safety.Unknown
	}
	return state
}

func (l Local) ask(path string) safety.State {
	state, top, ok := l.askNearest(path)
	if !ok {
		return safety.Unknown
	}
	if state == safety.Tracked || state == safety.Unknown {
		return state
	}
	// The path git opened can be the target of a junction or a bind mount.
	// A repository on the caller's spelling is not a parent of that target,
	// and it can still track the directory.
	above, ok := l.reposAbove(top, path)
	if !ok {
		return safety.Unknown
	}
	if above {
		return safety.Tracked
	}
	return state
}

// askNearest asks only the repository git answers from for path. It does
// not ask a repository above that one. A linked worktree uses this for a
// repository nested inside it, so the worktree's own tracked files do not
// count as that nested repository's.
func (l Local) askNearest(path string) (safety.State, string, bool) {
	// git and EvalSymlinks do not follow a Windows junction, so a path
	// through one fails closed. The directory it names is the one to ask.
	if resolved, followed, ok := withoutJunctions(path); !ok {
		return safety.Unknown, "", false
	} else if followed {
		path = resolved
	}
	out, err := l.git(path, "ls-files", "-z")
	if err != nil {
		return notRepository(err, path), "", true
	}
	top, skipped, ok := l.workTree(path)
	if !ok || skipped {
		return safety.Unknown, "", false
	}
	listed := len(bytes.Trim(out, "\x00")) != 0
	// A nonempty listing on Linux is the answer: the names on disk and in
	// the index are the same. An empty listing is not. A bind mount can be
	// the name in the index, and the listing from inside the directory
	// misses it. On macOS and Windows the case-folded question is asked
	// even when the listing already showed a file, and a failure of that
	// question is Unknown.
	if foldCase() || !listed {
		hit, ok := l.tracks(path, top, path)
		if !ok {
			return safety.Unknown, top, false
		}
		if hit || listed {
			return safety.Tracked, top, true
		}
		return safety.Untracked, top, true
	}
	return safety.Tracked, top, true
}

// beyondNearest asks the questions the nearest listing left open: a case
// difference on macOS and Windows, and every repository above the one that
// answered. A failed question is Unknown.
func (l Local) beyondNearest(from, top, path string) safety.State {
	folded, ok := l.caseTracked(from, top, path)
	if !ok {
		return safety.Unknown
	}
	if folded {
		return safety.Tracked
	}
	above, ok := l.reposAbove(top, path)
	if !ok {
		return safety.Unknown
	}
	if above {
		return safety.Tracked
	}
	return safety.Untracked
}

// caseTracked reports whether the index tracks path under a name that
// differs only in case. git ls-files run inside the directory uses the
// name on disk as a prefix and can miss that entry. Linux keeps case
// apart, so this question is only for macOS and Windows. Another name of
// the same directory, such as a bind mount, is asked from tracks on every
// system.
func (l Local) caseTracked(from, top, path string) (bool, bool) {
	if !foldCase() {
		return false, true
	}
	return l.tracks(from, top, path)
}

// reposAbove reports whether a repository above top, or above the caller's
// spelling of path, tracks a file beneath path. top is the work tree git
// already answered from. The directory that holds .git is not always that
// repository's work tree: core.worktree can name another one, and a junction
// or a bind mount means the caller's spelling is not inside the directory
// git opened. The pathspec is relative to the work tree.
func (l Local) reposAbove(top, path string) (bool, bool) {
	seen := map[string]bool{}
	if top != "" {
		id, ok := l.gitDir(path)
		if !ok {
			return false, false
		}
		seen[id] = true
		hit, ok := l.reposFrom(filepath.Dir(filepath.Clean(top)), path, seen)
		if !ok || hit {
			return hit, ok
		}
	}
	return l.reposOnSpelling(path, seen)
}

// reposOnSpelling walks the parents of path as the caller spelled it.
// filepath.Dir does not follow a junction or a bind mount, so a repository
// above that link is asked. A symlink stops the walk: a repository above
// the link does not contain the directory the link points at.
func (l Local) reposOnSpelling(path string, seen map[string]bool) (bool, bool) {
	if path == "" {
		return false, true
	}
	dir := filepath.Clean(path)
	for {
		info, err := os.Lstat(dir)
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return false, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false, true
		}
		holds, unreadable := gitEntry(parent)
		if unreadable {
			return false, false
		}
		if holds {
			id, ok := l.answeredFrom(parent)
			if !ok {
				return false, false
			}
			if !seen[id] {
				seen[id] = true
				root, ok := l.toplevel(parent)
				if !ok {
					return false, false
				}
				tracked, ok := l.tracks(parent, root, path)
				if !ok {
					return false, false
				}
				if tracked {
					return true, true
				}
			}
		}
		dir = parent
	}
}

// reposFrom walks dir and its parents for a repository other than the ones
// in seen. filepath.Dir does not follow a junction or a bind mount, so a
// repository above the link is still found.
func (l Local) reposFrom(dir, path string, seen map[string]bool) (bool, bool) {
	for {
		holds, unreadable := gitEntry(dir)
		if unreadable {
			return false, false
		}
		if holds {
			id, ok := l.answeredFrom(dir)
			if !ok {
				return false, false
			}
			if !seen[id] {
				seen[id] = true
				root, ok := l.toplevel(dir)
				if !ok {
					return false, false
				}
				tracked, ok := l.tracks(dir, root, path)
				if !ok {
					return false, false
				}
				if tracked {
					return true, true
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false, true
		}
		dir = parent
	}
}

// toplevel is the work tree of the repository at dir. dir holds the .git
// entry. A failed rev-parse is not an answer.
func (l Local) toplevel(dir string) (string, bool) {
	out, err := l.git(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(out))
	if line == "" || strings.Contains(line, "\n") {
		return "", false
	}
	top, err := evalOpened(line)
	if err != nil {
		return "", false
	}
	return filepath.Clean(top), true
}

// answeredFrom is the git directory git used for dir. Git skips a .git it
// cannot read and answers from a repository above it. That skip is not an
// answer: a containing repository whose .git git did not use leaves the
// question unanswered, even when a readable repository sits higher up.
func (l Local) answeredFrom(dir string) (string, bool) {
	id, ok := l.gitDir(dir)
	if !ok {
		return "", false
	}
	here, err := gitEntryDir(dir)
	if err != nil || (here != id && !samePath(here, id)) {
		return "", false
	}
	return id, true
}

// gitDir is the git directory of the repository at dir. Two repositories
// can share one work tree, so the work tree is not the identity. A failed
// rev-parse is not an answer.
func (l Local) gitDir(dir string) (string, bool) {
	if regularFile(dir) {
		dir = filepath.Dir(dir)
	}
	out, err := l.git(dir, "rev-parse", "--path-format=absolute", "--git-dir")
	if err != nil {
		return "", false
	}
	line := strings.TrimSpace(string(out))
	if line == "" || strings.Contains(line, "\n") {
		return "", false
	}
	id, err := evalOpened(line)
	if err != nil {
		return "", false
	}
	return filepath.Clean(id), true
}

// tracks reports whether the repository git finds from `from` tracks a file
// beneath path. top is that repository's work tree. from is a directory git
// answers from for this repository: two repositories can share one work
// tree, and git -C of that work tree would read the other index.
func (l Local) tracks(from, top, path string) (bool, bool) {
	rels, inside, ok := relUnder(top, path)
	if !ok {
		return false, false
	}
	// A work tree that does not contain the path cannot track it. The
	// directory decides that, not a spelling of its path. A spelling that
	// does not match is not an answer that the path is untracked.
	if !inside {
		return false, true
	}
	// One directory can have several names. The index may use any of them.
	hit, ok := l.anyListed(from, top, rels)
	if !ok || hit {
		return hit, ok
	}
	more, in, ok := l.indexNames(from, top, path, rels)
	if !ok {
		return false, false
	}
	if !in {
		return false, true
	}
	return l.anyListed(from, top, more)
}

func (l Local) anyListed(from, top string, rels []string) (bool, bool) {
	seen := map[string]bool{}
	for _, rel := range rels {
		if seen[rel] {
			continue
		}
		seen[rel] = true
		hit, ok := l.listed(from, top, rel)
		if !ok {
			return false, false
		}
		if hit {
			return true, true
		}
	}
	return false, true
}

func (l Local) listed(from, top, rel string) (bool, bool) {
	idx, ok := l.repoIndex(from, top)
	if !ok {
		return false, false
	}
	return idx.lists(rel), true
}

// lists reports whether the cached index names rel, or a file beneath it.
// The listing is the one ls-files printed. On macOS and Windows a name that
// differs only in case is the same name.
func (idx *indexedRepo) lists(rel string) bool {
	if rel == "." {
		return len(idx.files) != 0
	}
	return idx.names[indexKey(rel)]
}

func indexKey(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if foldCase() {
		return strings.ToLower(name)
	}
	return name
}

func relUnder(top, path string) (rels []string, inside, ok bool) {
	// The caller's spelling is the name on the way through a junction or a
	// bind mount. Resolving that link first would ask a different name.
	if rel, found := relWithin(filepath.Clean(top), filepath.Clean(path), foldCase()); found {
		rels = append(rels, rel)
	}
	topReal, topErr := evalOpened(top)
	pathReal, pathErr := evalOpened(path)
	if topErr != nil || pathErr != nil {
		if len(rels) > 0 {
			return rels, true, true
		}
		root, target := top, path
		if topErr == nil {
			root = topReal
		}
		if pathErr == nil {
			target = pathReal
		}
		return sameTree(root, target)
	}
	topReal = filepath.Clean(topReal)
	pathReal = filepath.Clean(pathReal)
	if rel, ok := relWithin(topReal, pathReal, foldCase()); ok {
		if len(rels) == 0 || rels[0] != rel {
			rels = append(rels, rel)
		}
		return rels, true, true
	}
	if len(rels) > 0 {
		return rels, true, true
	}
	// EvalSymlinks does not give every name of one directory the same
	// spelling. The directory itself still decides.
	return sameTree(topReal, pathReal)
}

// sameTree reports whether path is the work tree root or a directory inside
// it, by the directory rather than its spelling. The relative path uses the
// names on the way from the root to path. An alias of a subdirectory is
// inside too, even when the work tree root is not one of its parents.
func sameTree(root, path string) ([]string, bool, bool) {
	rootInfo, err := os.Stat(root)
	if err != nil {
		return nil, false, false
	}
	var up []string
	dir := path
	for {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, false, false
		}
		if os.SameFile(info, rootInfo) {
			return []string{fromRoot(up)}, true, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			// The work tree root is not a parent. A subst drive, or another
			// alias of a subdirectory, is still that directory.
			return aliasInside(root, path)
		}
		up = append(up, filepath.Base(dir))
		dir = parent
	}
}

func fromRoot(up []string) string {
	if len(up) == 0 {
		return "."
	}
	for i, j := 0, len(up)-1; i < j; i, j = i+1, j-1 {
		up[i], up[j] = up[j], up[i]
	}
	return strings.Join(up, "/")
}

// aliasInside reports every name of path inside the work tree, when the
// root is not a parent of path. The same directory can be reached by more
// than one name, and the index may use any of them. A search that cannot
// be finished is not an answer.
func aliasInside(root, path string) ([]string, bool, bool) {
	type ancestor struct {
		info   os.FileInfo
		suffix string
	}
	var ancs []ancestor
	dir := path
	var down []string
	for {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, false, false
		}
		suffix := "."
		if len(down) > 0 {
			suffix = strings.Join(down, "/")
		}
		ancs = append(ancs, ancestor{info, suffix})
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		down = append([]string{filepath.Base(dir)}, down...)
		dir = parent
	}
	var found []string
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != root && d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		// A symlink is a file git can track, even when it points at a
		// directory, so it is not another name of that directory. A
		// broken symlink is not that directory either. A Windows junction
		// is another name, the way a bind mount is.
		info, ok, err := followedDir(p, d)
		if err != nil {
			return err
		}
		if !ok {
			// A junction is not descended into. Its target may be outside
			// the work tree, or the junction may be a cycle.
			if junctionDir(d) {
				return fs.SkipDir
			}
			return nil
		}
		for _, a := range ancs {
			if !os.SameFile(info, a.info) {
				continue
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			switch {
			case rel == ".":
				rel = a.suffix
			case a.suffix != ".":
				rel = rel + "/" + a.suffix
			}
			if !seen[rel] {
				seen[rel] = true
				found = append(found, rel)
			}
		}
		if junctionDir(d) {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, false, false
	}
	if len(found) == 0 {
		return nil, false, true
	}
	return found, true, true
}

// indexedDir is one directory named in a repository's index. info is the
// directory Stat reached, so a chain of junctions is the directory at the
// end of the chain. rel is the index spelling, which is what git tracks.
type indexedDir struct {
	info os.FileInfo
	rel  string
}

// indexedRepo is one repository's index listing. files are the names
// ls-files printed. names holds those files and every directory above
// them, so a later question does not run git again. dirs are those
// directories with the identity Stat reached. err is set when the listing
// could not be read. The work tree is not walked: untracked dependency
// directories are not in the index. fresh is the index file this listing
// was read from. A later read with a different file is a new listing, so a
// Clean does not reuse the names a Scan already read.
type indexedRepo struct {
	dirs  []indexedDir
	files []string
	names map[string]bool
	err   error
	fresh indexFreshness
}

// indexFreshness is enough to tell one index file from the next one.
type indexFreshness struct {
	path   string
	mod    time.Time
	size   int64
	exists bool
}

func (a indexFreshness) same(b indexFreshness) bool {
	return a.path == b.path && a.exists == b.exists && a.size == b.size && a.mod.Equal(b.mod)
}

// indexedRepos remembers each repository's directories until its index
// file changes. A Scan asks many paths in one repository; the index is
// read once for that file. A Clean in the same process reads it again
// when the file has changed.
var indexedRepos sync.Map

// indexNames reports index spellings of path, or of a parent of path, that
// were not already asked. Names come from the index. A symlink is not one
// of them, and a broken symlink does not fail the read. A failed listing is
// not an answer.
func (l Local) indexNames(from, top, path string, asked []string) ([]string, bool, bool) {
	idx, ok := l.repoIndex(from, top)
	if !ok {
		return nil, false, false
	}
	type ancestor struct {
		info   os.FileInfo
		suffix string
	}
	var ancs []ancestor
	dir := path
	var down []string
	for {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, false, false
		}
		suffix := "."
		if len(down) > 0 {
			suffix = strings.Join(down, "/")
		}
		ancs = append(ancs, ancestor{info, suffix})
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		down = append([]string{filepath.Base(dir)}, down...)
		dir = parent
	}
	skip := map[string]bool{}
	for _, rel := range asked {
		skip[rel] = true
	}
	var found []string
	seen := map[string]bool{}
	for _, d := range idx.dirs {
		for _, a := range ancs {
			if !os.SameFile(d.info, a.info) {
				continue
			}
			rel := d.rel
			switch {
			case rel == ".":
				rel = a.suffix
			case a.suffix != ".":
				rel = rel + "/" + a.suffix
			}
			if skip[rel] || seen[rel] {
				continue
			}
			seen[rel] = true
			found = append(found, rel)
		}
	}
	if len(found) == 0 {
		return nil, false, true
	}
	return found, true, true
}

func (l Local) repoIndex(from, top string) (*indexedRepo, bool) {
	id, ok := l.gitDir(from)
	if !ok {
		return nil, false
	}
	key := l.Bin + "\x00" + id
	var remembered string
	if v, ok := indexedRepos.Load(key); ok {
		remembered = v.(*indexedRepo).fresh.path
	}
	fresh, ok := l.indexFreshness(from, remembered)
	if !ok {
		return nil, false
	}
	if v, ok := indexedRepos.Load(key); ok {
		got := v.(*indexedRepo)
		if got.err == nil && got.fresh.same(fresh) {
			return got, true
		}
	}
	built := l.readRepoIndex(id, top)
	if built.err != nil {
		return nil, false
	}
	built.fresh = fresh
	indexedRepos.Store(key, built)
	return built, true
}

// indexFreshness is the index file of the repository git finds from from.
// remembered is a path already known for it. A missing remembered path is
// resolved again. A failure to learn which file it is is not an answer.
func (l Local) indexFreshness(from, remembered string) (indexFreshness, bool) {
	path := remembered
	if path == "" {
		out, err := l.git(from, "rev-parse", "--path-format=absolute", "--git-path", "index")
		if err != nil {
			return indexFreshness{}, false
		}
		path = strings.TrimSpace(string(out))
		if path == "" || strings.Contains(path, "\n") {
			return indexFreshness{}, false
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		if remembered != "" && errors.Is(err, os.ErrNotExist) {
			return l.indexFreshness(from, "")
		}
		if errors.Is(err, os.ErrNotExist) {
			return indexFreshness{path: path}, true
		}
		return indexFreshness{}, false
	}
	return indexFreshness{path: path, mod: info.ModTime(), size: info.Size(), exists: true}, true
}

func (l Local) readRepoIndex(id, top string) *indexedRepo {
	// -C of the work tree alone would open another repository that shares
	// that directory. --git-dir keeps this repository, and the listing is
	// the whole work tree: ls-files from the directory that holds .git
	// reports only paths under that directory.
	out, err := l.git(top, "--git-dir", id, "ls-files", "-z", "--full-name")
	if err != nil {
		return &indexedRepo{err: err}
	}
	var dirs []indexedDir
	var files []string
	names := map[string]bool{}
	seen := map[string]bool{}
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		name := string(rec)
		files = append(files, name)
		names[indexKey(name)] = true
		prefixes, err := dirPrefixes(top, name)
		if err != nil {
			return &indexedRepo{err: err}
		}
		for _, d := range prefixes {
			names[indexKey(d.rel)] = true
			if seen[d.rel] {
				continue
			}
			seen[d.rel] = true
			dirs = append(dirs, d)
		}
	}
	return &indexedRepo{dirs: dirs, files: files, names: names}
}

// dirPrefixes is each directory along an index path. Stat follows a junction,
// including one junction inside another, and the index spelling is kept. A
// symlink stops the path: it is not a directory name, and neither is anything
// under it. A missing component or a broken symlink stops the path and is
// not a failed read. A permission or I/O error is a failed read: the names
// found so far are not an answer that the rest is absent.
func dirPrefixes(repo, relFile string) ([]indexedDir, error) {
	parts := strings.FieldsFunc(relFile, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) < 2 {
		return nil, nil
	}
	var out []indexedDir
	cur := repo
	rel := ""
	for _, part := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, part)
		if rel == "" {
			rel = part
		} else {
			rel += "/" + part
		}
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return out, nil
			}
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return out, nil
		}
		var id os.FileInfo
		switch {
		case info.Mode()&fs.ModeIrregular != 0:
			st, err := os.Stat(cur)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return out, nil
				}
				return nil, err
			}
			if !st.IsDir() {
				return out, nil
			}
			id = st
		case info.IsDir():
			id = info
		default:
			return out, nil
		}
		out = append(out, indexedDir{info: id, rel: rel})
	}
	return out, nil
}

// followedDir is the directory p names. A symlink is not one, including a
// broken symlink and a symlink whose target is a directory. A Windows
// junction is the directory it reaches. Anything else that is not a
// directory is not one, and that is not a failed search.
func followedDir(p string, d fs.DirEntry) (os.FileInfo, bool, error) {
	if d.Type()&fs.ModeSymlink != 0 {
		return nil, false, nil
	}
	info, err := d.Info()
	if err != nil {
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, false, nil
	}
	// A junction can also be reported as a directory. Follow it before
	// treating it as an ordinary directory, so the walk can refuse to
	// enter it and still know the directory it names.
	if info.Mode()&fs.ModeIrregular != 0 {
		target, err := os.Readlink(p)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, false, nil
			}
			return nil, false, err
		}
		target = ntToDOS(target)
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(p), target)
		}
		followed, err := os.Stat(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, false, nil
			}
			return nil, false, err
		}
		if !followed.IsDir() {
			return nil, false, nil
		}
		return followed, true, nil
	}
	if info.IsDir() {
		return info, true, nil
	}
	return nil, false, nil
}

func junctionDir(d fs.DirEntry) bool {
	return d.IsDir() && d.Type()&fs.ModeIrregular != 0
}

// withoutJunctions follows Windows junctions in path so the result is a
// directory Stat and git can open. Symlinks stay as the caller spelled
// them. A target Stat cannot open is left in place. ok is false when the
// walk cannot be finished.
func withoutJunctions(path string) (resolved string, followed, ok bool) {
	if runtime.GOOS != "windows" {
		return path, false, true
	}
	current := path
	for hops := 0; hops < 255; hops++ {
		next, did, err := followJunction(current)
		if err != nil {
			return "", false, false
		}
		if !did {
			return current, followed, true
		}
		current = next
		followed = true
	}
	return "", false, false
}

// followJunction returns path with its first junction replaced by the
// directory that junction names. did is false when path has none.
func followJunction(path string) (string, bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false, err
	}
	vol := filepath.VolumeName(abs)
	rest := strings.Trim(abs[len(vol):], `/\`)
	var parts []string
	if rest != "" {
		parts = strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' })
	}
	cur := vol
	if vol != "" && !strings.HasSuffix(vol, `\`) && !strings.HasSuffix(vol, `/`) {
		cur += `\`
	}
	for i, part := range parts {
		next := filepath.Join(cur, part)
		info, err := os.Lstat(next)
		if err != nil {
			return "", false, nil
		}
		mode := info.Mode()
		if mode&os.ModeSymlink != 0 || mode&fs.ModeIrregular == 0 {
			cur = next
			continue
		}
		target, err := os.Readlink(next)
		if err != nil {
			cur = next
			continue
		}
		target = ntToDOS(target)
		if !filepath.IsAbs(target) {
			target = filepath.Join(cur, target)
		}
		st, err := os.Stat(target)
		if err != nil || !st.IsDir() {
			cur = next
			continue
		}
		resolved := target
		for _, restPart := range parts[i+1:] {
			resolved = filepath.Join(resolved, restPart)
		}
		return resolved, true, nil
	}
	return "", false, nil
}

// evalOpened is path with junctions followed and symlinks evaluated. A
// junction target stays a path Stat can open.
func evalOpened(path string) (string, error) {
	opened, followed, ok := withoutJunctions(path)
	if !ok {
		return "", errors.New("git: path")
	}
	if followed {
		path = opened
	}
	return filepath.EvalSymlinks(path)
}

// ntToDOS turns a junction target from the NT namespace into a path Stat
// can open. A UNC target and a volume target stay absolute. A drive path
// drops the prefix. A relative target is left for the caller to join.
func ntToDOS(target string) string {
	switch {
	case strings.HasPrefix(target, `\??\UNC\`):
		return `\\` + target[len(`\??\UNC\`):]
	case strings.HasPrefix(target, `\??\Volume{`):
		return `\\?\` + target[len(`\??\`):]
	case strings.HasPrefix(target, `\??\`):
		return target[len(`\??\`):]
	case strings.HasPrefix(target, `\\?\UNC\`):
		return `\\` + target[len(`\\?\UNC\`):]
	case strings.HasPrefix(target, `\\?\Volume{`):
		return target
	case strings.HasPrefix(target, `\\?\`):
		rest := target[len(`\\?\`):]
		if len(rest) >= 2 && rest[1] == ':' {
			return rest
		}
		return target
	default:
		return target
	}
}

// relWithin is path relative to top, using slashes. On macOS and Windows a
// component that differs only in case is the same component. A path that is
// not under top is not a relative path.
func relWithin(top, path string, fold bool) (string, bool) {
	topVol, topParts := splitAbs(top)
	pathVol, pathParts := splitAbs(path)
	if !sameComponent(topVol, pathVol, fold) {
		return "", false
	}
	if len(pathParts) < len(topParts) {
		return "", false
	}
	for i := range topParts {
		if !sameComponent(topParts[i], pathParts[i], fold) {
			return "", false
		}
	}
	rest := pathParts[len(topParts):]
	if len(rest) == 0 {
		return ".", true
	}
	return strings.Join(rest, "/"), true
}

func splitAbs(p string) (vol string, parts []string) {
	vol = filepath.VolumeName(p)
	rest := strings.Trim(p[len(vol):], `/\`)
	if rest == "" {
		return vol, nil
	}
	return vol, strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' })
}

func sameComponent(a, b string, fold bool) bool {
	if a == b {
		return true
	}
	return fold && strings.EqualFold(a, b)
}

func foldCase() bool {
	return runtime.GOOS == "darwin" || runtime.GOOS == "ios" || runtime.GOOS == "windows"
}

func notRepository(err error, path string) safety.State {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 128 && bytes.Contains(exit.Stderr, []byte("not a git repository")) {
		if present, unchecked := gitAbove(path); present || unchecked {
			return safety.Unknown
		}
		return safety.Outside
	}
	return safety.Unknown
}

func (l Local) git(dir string, args ...string) ([]byte, error) {
	bin := l.Bin
	if bin == "" {
		bin = "git"
	}
	argv := append(readArgs(dir), args...)
	cmd := exec.Command(bin, argv...)
	cmd.Env = isolatedEnv()
	return cmd.Output()
}

// workTree is the work tree git answered from, and whether a .git entry
// below that work tree is one git did not use. Git skips a .git it cannot
// read and answers from a repository above it. The .git git answered from
// is not skipped, even when core.worktree names another directory. A failed
// rev-parse is not an answer: ok is false, and the caller reports Unknown.
func (l Local) workTree(path string) (top string, skipped, ok bool) {
	out, err := l.git(path, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", false, false
	}
	top, err = evalOpened(strings.TrimSpace(string(out)))
	if err != nil {
		return "", true, true
	}
	used, ok := l.gitDir(path)
	if !ok {
		return "", false, false
	}
	dir, err := evalOpened(path)
	if err != nil {
		return "", true, true
	}
	dir = filepath.Clean(dir)
	top = filepath.Clean(top)
	for {
		if samePath(dir, top) {
			return top, false, true
		}
		holds, unreadable := gitEntry(dir)
		if unreadable {
			return top, true, true
		}
		if holds {
			here, err := gitEntryDir(dir)
			if err != nil || (here != used && !samePath(here, used)) {
				return top, true, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return top, false, true
		}
		dir = parent
	}
}

func samePath(a, b string) bool {
	if a == b {
		return true
	}
	ai, err := os.Lstat(a)
	if err != nil {
		return false
	}
	bi, err := os.Lstat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}

func gitAbove(path string) (present, unchecked bool) {
	dir, err := evalOpened(path)
	if err != nil {
		return false, true
	}
	for {
		holds, unreadable := gitEntry(dir)
		if unreadable {
			return false, true
		}
		if holds {
			return true, false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false, false
		}
		dir = parent
	}
}

// diff-files compares the work tree, including end-of-line conversion.
// A clean or process command from the repository config is turned off
// for that read: it can be any program.
func (l Local) Reclaimable(path string) bool {
	if !l.linked(path) {
		return false
	}
	if l.locked(path) {
		return false
	}
	nested, err := l.nested(path)
	if err != nil || nested == safety.Tracked || nested == safety.Unknown {
		return false
	}
	if !l.cleanTree(path) || !l.published(path) {
		return false
	}
	// The worktree's own tracked files do not keep it. A repository above
	// it can still track a file inside it, and a Clean of the worktree
	// would take that file.
	top, skipped, ok := l.workTree(path)
	if !ok || skipped {
		return false
	}
	above, ok := l.reposAbove(top, path)
	return ok && !above
}

// Linked reports a linked worktree root. The main worktree shares its git
// directory with the common one.
func (l Local) Linked(path string) bool { return l.linked(path) }

func (l Local) locked(path string) bool {
	// Join the name onto the git directory. rev-parse --git-path follows a
	// link in the last component, so a lock whose target is missing would
	// look absent. Lstat does not follow that link.
	dir, ok := l.one(path, "rev-parse", "--path-format=absolute", "--git-dir")
	if !ok {
		return true
	}
	_, err := os.Lstat(filepath.Join(dir, "locked"))
	return !errors.Is(err, os.ErrNotExist)
}

func (l Local) linked(path string) bool {
	top, ok := l.one(path, "rev-parse", "--path-format=absolute", "--show-toplevel")
	if !ok || !sameFile(path, top) {
		return false
	}
	gitDir, ok := l.one(path, "rev-parse", "--path-format=absolute", "--git-dir")
	if !ok {
		return false
	}
	common, ok := l.one(path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return ok && linkedGitDir(gitDir, common)
}

func linkedGitDir(gitDir, common string) bool {
	return !sameFile(gitDir, common)
}

func (l Local) cleanTree(path string) bool {
	_, _, code, err := l.run(path, "diff-index", "--cached", "--quiet", "HEAD")
	if err != nil || code != 0 {
		return false
	}
	if !l.worktreeClean(path) {
		return false
	}
	out, errb, code, err := l.run(path, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil || code != 0 || len(bytes.Trim(out, "\x00")) != 0 {
		return false
	}
	// git warns and still exits 0 when it cannot open a directory, so an
	// untracked file inside that directory is missing from the listing.
	if bytes.Contains(errb, []byte("could not open directory")) {
		return false
	}
	return l.plainIndex(path)
}

// worktreeClean compares the work tree to the index with diff-files.
// End-of-line conversion and working-tree encoding still apply. Each
// filter's clean and process command is turned off for this read, and
// the filter is not required, so a command from the repository config
// does not run. An empty stat cache is not by itself a change.
func (l Local) worktreeClean(dir string) bool {
	off, ok := l.filtersOff(dir)
	if !ok {
		return false
	}
	out, _, code, err := l.run(dir, append(off, "diff-files", "--numstat")...)
	return err == nil && code == 0 && len(bytes.TrimSpace(out)) == 0
}

func (l Local) filtersOff(dir string) ([]string, bool) {
	out, _, code, err := l.run(dir, "config", "--name-only", "--get-regexp", "^filter\\.")
	if err != nil || (code != 0 && code != 1) {
		return nil, false
	}
	if code == 1 {
		return nil, true
	}
	seen := map[string]bool{}
	var names []string
	for _, line := range bytes.Split(out, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		parts := bytes.Split(line, []byte{'.'})
		if len(parts) < 3 || string(parts[0]) != "filter" {
			return nil, false
		}
		name := string(bytes.Join(parts[1:len(parts)-1], []byte{'.'}))
		if name == "" || strings.ContainsAny(name, "\n\r=") {
			return nil, false
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	var args []string
	for _, name := range names {
		args = append(args,
			"-c", "filter."+name+".required=false",
			"-c", "filter."+name+".process=",
			"-c", "filter."+name+".clean=",
		)
	}
	return args, true
}

// plainIndex is false when an index flag hides the work tree from
// diff-files. ls-files -v marks a skip-worktree entry with S and an
// assume-unchanged entry with a lowercase letter. A plain cached entry
// is H. The read does not change the index.
func (l Local) plainIndex(path string) bool {
	out, _, code, err := l.run(path, "ls-files", "-v", "-z")
	if err != nil || code != 0 {
		return false
	}
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		if len(rec) < 2 || rec[0] != 'H' || rec[1] != ' ' {
			return false
		}
	}
	return true
}

func (l Local) published(path string) bool {
	_, _, code, err := l.run(path, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return false
	}
	if code == 0 {
		return true
	}
	if code != 1 {
		return false
	}
	out, _, code, err := l.run(path, "for-each-ref", "--format=%(objectname)", "--contains", "HEAD", "refs/heads", "refs/remotes")
	if err != nil || code != 0 {
		return false
	}
	return len(bytes.TrimSpace(out)) > 0
}

func (l Local) one(dir string, args ...string) (string, bool) {
	out, _, code, err := l.run(dir, args...)
	if err != nil || code != 0 {
		return "", false
	}
	line := strings.TrimSpace(string(out))
	if line == "" || strings.Contains(line, "\n") {
		return "", false
	}
	return line, true
}

func (l Local) run(dir string, args ...string) (stdout, stderr []byte, code int, err error) {
	bin := l.Bin
	if bin == "" {
		bin = "git"
	}
	cmd := exec.Command(bin, append(readArgs(dir), args...)...)
	cmd.Env = isolatedEnv()
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err = cmd.Run()
	if err == nil {
		return out.Bytes(), errb.Bytes(), 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out.Bytes(), errb.Bytes(), exit.ExitCode(), nil
	}
	return nil, nil, 0, err
}

func sameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}

// nested reports Tracked when a repository inside path, and not path
// itself, holds a file that repository tracks. A repository above that
// one is not asked: its files are not this repository's. It reports
// Unknown when that question fails. An empty State means no nested
// repository tracks a file.
func (l Local) nested(root string) (safety.State, error) {
	var state safety.State
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if d.Name() == ".git" {
			return fs.SkipDir
		}
		if p == root {
			return nil
		}
		present, unreadable := gitEntry(p)
		if unreadable {
			return fs.SkipDir
		}
		if !present {
			return nil
		}
		switch nearest, _, _ := l.askNearest(p); nearest {
		case safety.Tracked:
			state = safety.Tracked
			return errStop
		case safety.Untracked:
			return nil
		default:
			state = safety.Unknown
			return errStop
		}
	})
	if errors.Is(err, errStop) {
		return state, nil
	}
	if err != nil {
		return safety.Unknown, err
	}
	return state, nil
}

var errStop = errors.New("git: stop walk")

func gitEntry(dir string) (present, unreadable bool) {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	if err == nil {
		return true, false
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, false
	}
	return false, true
}

// gitEntryDir is the git directory the .git entry in dir names. It does not
// ask git: git skips a .git it cannot read and would answer from a
// repository above. A .git symlink is followed: a directory target is the
// git directory, and a file target is a worktree pointer. A failed read is
// not an answer.
func gitEntryDir(dir string) (string, error) {
	p := filepath.Join(dir, ".git")
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		info, err = os.Stat(p)
		if err != nil {
			return "", err
		}
	}
	if info.IsDir() {
		opened, err := evalOpened(p)
		if err != nil {
			return "", err
		}
		return filepath.Clean(opened), nil
	}
	body, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(body))
	const prefix = "gitdir:"
	if !strings.HasPrefix(line, prefix) {
		return "", errors.New("git: gitdir")
	}
	target := strings.TrimSpace(line[len(prefix):])
	if target == "" {
		return "", errors.New("git: gitdir")
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(dir, target)
	}
	opened, err := evalOpened(target)
	if err != nil {
		return "", err
	}
	return filepath.Clean(opened), nil
}

// readArgs is the git configuration for a read. Automatic maintenance
// and packing take a lock under objects and then remove it, which changes
// that directory. A read does not start them. Optional locks are off, so
// a read does not refresh the index and uses the repository's own.
func readArgs(dir string) []string {
	return []string{
		"-c", "core.fsmonitor=",
		"-c", "core.untrackedCache=false",
		"-c", "maintenance.auto=false",
		"-c", "gc.auto=0",
		"--no-optional-locks",
		"-C", dir,
	}
}

// isolatedEnv drops every GIT_ variable and the caller's locale, then sets
// the ones this read needs. A GIT_DIR from the environment would answer
// about some other repository, and a config that turns on a file-system
// monitor can make a read rewrite the index. GIT_OPTIONAL_LOCKS is 0, the
// same switch as --no-optional-locks.
func isolatedEnv() []string {
	overrides := []string{
		"LC_ALL=C",
		"LANGUAGE=C",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_OPTIONAL_LOCKS=0",
	}
	skip := map[string]bool{}
	for _, v := range overrides {
		key, _, _ := strings.Cut(v, "=")
		skip[key] = true
	}
	env := append([]string{}, overrides...)
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if skip[key] || strings.HasPrefix(key, "GIT_") {
			continue
		}
		env = append(env, v)
	}
	return env
}
