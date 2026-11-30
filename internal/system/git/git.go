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
	"strings"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

// Local is the git program on this machine.
type Local struct {
	// Bin is the program to run. Empty runs git from PATH.
	Bin string
}

var _ safety.Git = Local{}

// State runs git ls-files in path. An empty listing inside a work tree is
// Untracked, a listing is Tracked, and "not a git repository" is Outside
// when no directory from path upward holds a .git entry. A symlink on the
// way is followed first, because that is the path git searches. A .git
// entry git cannot read, including one git skipped to answer from a
// repository above it, a missing program, and any other failure are Unknown.
//
// A repository nested inside path is a separate work tree. ls-files in path
// does not list its tracked files, so State asks each nested repository
// before it reports Outside or Untracked. A git failure there is Unknown.
func (l Local) State(path string) safety.State {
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

func (l Local) ask(path string) safety.State {
	out, err := l.git(path, "ls-files", "-z")
	if err == nil {
		if l.skippedGit(path) {
			return safety.Unknown
		}
		if len(bytes.Trim(out, "\x00")) == 0 {
			return safety.Untracked
		}
		return safety.Tracked
	}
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
	argv := append([]string{
		"-c", "core.fsmonitor=",
		"-c", "core.untrackedCache=false",
		"-C", dir,
	}, args...)
	cmd := exec.Command(bin, argv...)
	cmd.Env = isolatedEnv()
	return cmd.Output()
}

// skippedGit reports whether a .git entry below the work tree git answered
// from is one git did not use. Git skips a .git it cannot read and answers
// from a repository above it.
func (l Local) skippedGit(path string) bool {
	out, err := l.git(path, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	top, err := filepath.EvalSymlinks(strings.TrimSpace(string(out)))
	if err != nil {
		return true
	}
	dir, err := filepath.EvalSymlinks(path)
	if err != nil {
		return true
	}
	dir = filepath.Clean(dir)
	top = filepath.Clean(top)
	for {
		if samePath(dir, top) {
			return false
		}
		holds, unreadable := gitEntry(dir)
		if unreadable || holds {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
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
	dir, err := filepath.EvalSymlinks(path)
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

// The work tree is compared by hashing its bytes with filters off.
// diff-files --numstat hashes through the clean command named in the
// repository's own config, and that command can be any program.
func (l Local) Reclaimable(path string) bool {
	if !l.linked(path) {
		return false
	}
	nested, err := l.nested(path)
	if err != nil || nested == safety.Tracked || nested == safety.Unknown {
		return false
	}
	return l.cleanTree(path) && l.published(path)
}

// Linked reports a linked worktree root. The main worktree shares its git
// directory with the common one.
func (l Local) Linked(path string) bool { return l.linked(path) }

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
	if !l.worktreeMatches(path) {
		return false
	}
	out, _, code, err := l.run(path, "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil || code != 0 || len(bytes.Trim(out, "\x00")) != 0 {
		return false
	}
	return l.plainIndex(path)
}

// worktreeMatches reports whether every file in the index is the same file
// on disk. The bytes are hashed with --no-filters, so a clean command from
// the repository config does not run. An empty stat cache is not a change:
// read-tree leaves it empty and the bytes can still match. A mode change is
// a change when the repository tracks file modes.
func (l Local) worktreeMatches(dir string) bool {
	out, _, code, err := l.run(dir, "ls-files", "-s", "-z")
	if err != nil || code != 0 {
		return false
	}
	modes, ok := l.tracksModes(dir)
	if !ok {
		return false
	}
	var names, oids []string
	for _, rec := range bytes.Split(out, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		tab := bytes.IndexByte(rec, '\t')
		if tab < 0 {
			return false
		}
		meta := bytes.Fields(rec[:tab])
		name := string(rec[tab+1:])
		if len(meta) != 3 || string(meta[2]) != "0" || strings.ContainsAny(name, "\n\r") {
			return false
		}
		mode, oid := string(meta[0]), string(meta[1])
		switch mode {
		case "120000":
			if !l.linkMatches(dir, name, oid) {
				return false
			}
		case "100644", "100755":
			if !regularFile(dir, name, mode, modes) {
				return false
			}
			names = append(names, name)
			oids = append(oids, oid)
		default:
			return false
		}
	}
	return l.sameObjects(dir, names, oids)
}

func (l Local) tracksModes(dir string) (bool, bool) {
	out, _, code, err := l.run(dir, "config", "--bool", "core.filemode")
	if err != nil {
		return false, false
	}
	if code == 1 {
		return true, true
	}
	if code != 0 {
		return false, false
	}
	switch strings.TrimSpace(string(out)) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func regularFile(dir, name, mode string, modes bool) bool {
	info, err := os.Lstat(filepath.Join(dir, name))
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if !modes {
		return true
	}
	exec := info.Mode()&0o111 != 0
	return exec == (mode == "100755")
}

func (l Local) linkMatches(dir, name, oid string) bool {
	target, err := os.Readlink(filepath.Join(dir, name))
	if err != nil {
		return false
	}
	out, _, code, err := l.runInput(dir, []byte(target), "hash-object", "--stdin", "--no-filters")
	if err != nil || code != 0 {
		return false
	}
	return strings.TrimSpace(string(out)) == oid
}

func (l Local) sameObjects(dir string, names, oids []string) bool {
	if len(names) != len(oids) {
		return false
	}
	if len(names) == 0 {
		return true
	}
	var in bytes.Buffer
	for _, name := range names {
		in.WriteString(name)
		in.WriteByte('\n')
	}
	out, _, code, err := l.runInput(dir, in.Bytes(), "hash-object", "--no-filters", "--stdin-paths")
	if err != nil || code != 0 {
		return false
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	if len(got) != len(oids) {
		return false
	}
	for i := range oids {
		if got[i] != oids[i] {
			return false
		}
	}
	return true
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
	return l.runInput(dir, nil, args...)
}

func (l Local) runInput(dir string, in []byte, args ...string) (stdout, stderr []byte, code int, err error) {
	bin := l.Bin
	if bin == "" {
		bin = "git"
	}
	cmd := exec.Command(bin, append([]string{"-c", "core.fsmonitor=", "-c", "core.untrackedCache=false", "-C", dir}, args...)...)
	cmd.Env = isolatedEnv()
	if in != nil {
		cmd.Stdin = bytes.NewReader(in)
	}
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
// itself, holds a file git tracks. It reports Unknown when that question
// fails. An empty State means no nested repository tracks a file.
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
		switch l.ask(p) {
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

// isolatedEnv drops every GIT_ variable and the caller's locale, then sets
// the ones this read needs. A GIT_DIR from the environment would answer
// about some other repository, and a config that turns on a file-system
// monitor can make a read rewrite the index.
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
