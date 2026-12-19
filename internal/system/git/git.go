// Package git asks the git program whether a path holds a file it tracks.
// It only reads. It never runs a git command that writes, and the index of
// a repository it asks about stays byte for byte as it was.
package git

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

// answerWait is how long one git command may run. A normal answer returns
// well inside it. Past it, the process is ended and the path is one git
// could not answer about, so the Scan finishes.
const answerWait = 5 * time.Second

// answerPipeWait is how long to wait, after that deadline, for the output
// pipes to close. A child the program left behind can hold them open, as
// a script that runs sleep does, and without this the Scan would wait for
// that child.
const answerPipeWait = 100 * time.Millisecond

// errNoAnswer is a git command that did not finish within answerWait.
var errNoAnswer = errors.New("git could not answer")

// Local is the git program on this machine.
type Local struct {
	// Bin is the program to run. Empty runs git from PATH.
	Bin string
	// Wait is how long one git command may run. Zero uses answerWait.
	Wait time.Duration
	// quiet remembers repositories whose git did not answer. Nil remembers
	// nothing, so each command waits on its own. Copies of one Local share it.
	quiet *quietRepos
}

// Open is the git program on this machine. A repository whose git did not
// answer is remembered, so a later question about it does not wait again.
func Open() Local {
	return Local{quiet: &quietRepos{roots: map[string]struct{}{}}}
}

// quietRepos is the set of repositories one Local has given up on.
type quietRepos struct {
	mu    sync.Mutex
	roots map[string]struct{}
}

// blocks reports whether dir's repository has already failed to answer, or
// its .git entry cannot be read. A read that does not finish within wait,
// and a .git that is not a directory, a symlink to one, or a regular file,
// are unanswered. The Scan does not wait on them forever.
func (q *quietRepos) blocks(dir string, wait time.Duration) bool {
	key, unread := repoKey(dir, wait)
	if q == nil {
		return unread
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if unread {
		q.roots[key] = struct{}{}
		return true
	}
	_, ok := q.roots[key]
	return ok
}

func (q *quietRepos) add(dir string, wait time.Duration) {
	if q == nil {
		return
	}
	key, _ := repoKey(dir, wait)
	q.mu.Lock()
	q.roots[key] = struct{}{}
	q.mu.Unlock()
}

// repoKey is the repository that holds dir. The nearest .git entry at or
// above dir is the start. A directory's .git, or a symlink to a directory,
// is that repository. A file's gitdir and commondir name the same repository
// for the main work tree and every linked worktree. unread is set when that
// entry cannot be read, so the path is one git could not answer about.
// A directory in no repository is its own key.
func repoKey(dir string, wait time.Duration) (string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return filepath.Clean(dir), false
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	abs = filepath.Clean(abs)
	current := abs
	for {
		gitPath := filepath.Join(current, ".git")
		info, err := os.Lstat(gitPath)
		if err == nil {
			return commonGit(current, gitPath, info, wait)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return abs, false
		}
		current = parent
	}
}

// commonGit is the git directory shared by a work tree and its linked
// worktrees. A .git directory, or a symlink to one, is already that
// directory. A regular file names a git directory, and commondir there
// names the shared one. Anything else, or a read that does not finish,
// is unread.
func commonGit(worktree, gitPath string, info os.FileInfo, wait time.Duration) (string, bool) {
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(gitPath)
		if err != nil {
			return cleanKey(worktree), true
		}
		st, err := os.Lstat(target)
		if err != nil {
			return cleanKey(worktree), true
		}
		if st.IsDir() {
			return cleanKey(target), false
		}
		info = st
		gitPath = target
	}
	if info.IsDir() {
		return cleanKey(gitPath), false
	}
	// A fifo or other special file blocks in ReadFile. It is not a git
	// directory and not a gitdir file, so it is not read.
	if !info.Mode().IsRegular() {
		return cleanKey(worktree), true
	}
	data, err := readFileWithin(gitPath, wait)
	if err != nil {
		return cleanKey(worktree), true
	}
	gitDir, ok := gitdirOf(worktree, data)
	if !ok {
		return cleanKey(worktree), true
	}
	return commonDir(worktree, gitDir, wait)
}

// commonDir reads gitDir's commondir. A missing commondir means gitDir is
// the repository. A commondir that is not a regular file, or that does not
// finish being read, is unread.
func commonDir(worktree, gitDir string, wait time.Duration) (string, bool) {
	info, err := os.Lstat(gitDir)
	if err != nil {
		return cleanKey(worktree), true
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := filepath.EvalSymlinks(gitDir)
		if err != nil {
			return cleanKey(worktree), true
		}
		info, err = os.Lstat(target)
		if err != nil {
			return cleanKey(worktree), true
		}
		gitDir = target
	}
	if !info.IsDir() {
		return cleanKey(worktree), true
	}
	commonPath := filepath.Join(gitDir, "commondir")
	cst, err := os.Lstat(commonPath)
	if err != nil {
		return cleanKey(gitDir), false
	}
	if !cst.Mode().IsRegular() {
		return cleanKey(worktree), true
	}
	common, err := readFileWithin(commonPath, wait)
	if err != nil {
		return cleanKey(worktree), true
	}
	return cleanKey(resolveGitPath(gitDir, string(common))), false
}

// readFileWithin reads path. Past wait, the read is unread and the Scan
// goes on. The read itself is left to finish.
func readFileWithin(path string, wait time.Duration) ([]byte, error) {
	if wait <= 0 {
		wait = answerWait
	}
	type got struct {
		data []byte
		err  error
	}
	ch := make(chan got, 1)
	go func() {
		data, err := os.ReadFile(path)
		ch <- got{data, err}
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case g := <-ch:
		return g.data, g.err
	case <-timer.C:
		return nil, errNoAnswer
	}
}

func gitdirOf(worktree string, data []byte) (string, bool) {
	line := strings.TrimSpace(string(data))
	const prefix = "gitdir:"
	if !strings.HasPrefix(line, prefix) {
		return "", false
	}
	raw := strings.TrimSpace(line[len(prefix):])
	if raw == "" {
		return "", false
	}
	return resolveGitPath(worktree, raw), true
}

func resolveGitPath(base, raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, `\`, "/")
	raw = filepath.FromSlash(raw)
	if raw == "" {
		return base
	}
	if filepath.IsAbs(raw) {
		return raw
	}
	return filepath.Join(base, raw)
}

func cleanKey(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return filepath.Clean(path)
	}
	return filepath.Clean(abs)
}

var _ safety.Git = Local{}

// State runs git ls-files in path. An empty listing inside a work tree is
// Untracked, except a file named .git, which is Unknown. A non-empty
// listing is Tracked, and "not a git repository" is Outside when no
// directory from path upward holds a .git entry. A symlink on the way is
// followed first, because that is the path git searches. A .git entry git
// cannot read, including one git skipped to answer from a repository above
// it, a missing program, a command that does not answer in time, and any
// other failure are Unknown.
//
// A repository nested inside path is a separate work tree. ls-files in path
// does not list its tracked files, so State asks each nested repository
// before it reports Outside or Untracked. A git failure there is Unknown.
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
	if err == nil {
		if l.unanswered(dir) {
			return safety.Unknown
		}
		if len(bytes.Trim(out, "\x00")) == 0 {
			if name == ".git" {
				return safety.Unknown
			}
			return safety.Untracked
		}
		return safety.Tracked
	}
	return notRepository(err, dir)
}

func (l Local) ask(path string) safety.State {
	out, err := l.git(path, "ls-files", "-z")
	if err == nil {
		if l.unanswered(path) {
			return safety.Unknown
		}
		if len(bytes.Trim(out, "\x00")) == 0 {
			return safety.Untracked
		}
		return safety.Tracked
	}
	return notRepository(err, path)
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
	if l.quiet.blocks(dir, l.waitLimit()) {
		return nil, errNoAnswer
	}
	// Stay in sweep's process group, unlike the reads that copy an index.
	// An interrupt then ends this process with sweep. The time limit kills
	// it, and answerPipeWait closes pipes a child still holds.
	cmd, ctx, cancel := l.prepare(dir, isolatedEnv(), args...)
	defer cancel()
	out, err := cmd.Output()
	return out, l.settle(dir, ctx, err)
}

// prepare builds a git command that ends at the time limit. The caller
// starts it. A zero Wait uses answerWait.
func (l Local) prepare(dir string, env []string, args ...string) (*exec.Cmd, context.Context, context.CancelFunc) {
	wait := l.Wait
	if wait <= 0 {
		wait = answerWait
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	bin := l.Bin
	if bin == "" {
		bin = "git"
	}
	cmd := exec.CommandContext(ctx, bin, append(readArgs(dir), args...)...)
	cmd.Env = env
	cmd.WaitDelay = answerPipeWait
	return cmd, ctx, cancel
}

// settle turns a command the time limit ended into errNoAnswer and
// remembers the repository. Any other result is returned as it is.
func (l Local) settle(dir string, ctx context.Context, err error) error {
	if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return err
	}
	l.quiet.add(dir, l.waitLimit())
	return errNoAnswer
}

func (l Local) waitLimit() time.Duration {
	if l.Wait > 0 {
		return l.Wait
	}
	return answerWait
}

// unanswered reports whether path must not be a Candidate. A .git entry
// below the work tree git answered from is one git did not use: git skips
// a .git it cannot read and answers from a repository above it. A command
// that does not answer in time is the same, so the listing is not trusted.
func (l Local) unanswered(path string) bool {
	out, err := l.git(path, "rev-parse", "--show-toplevel")
	if errors.Is(err, errNoAnswer) {
		return true
	}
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
	return l.cleanTree(path) && l.published(path)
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
	return l.exec(dir, isolatedEnv(), args...)
}

func (l Local) exec(dir string, env []string, args ...string) (stdout, stderr []byte, code int, err error) {
	if l.quiet.blocks(dir, l.waitLimit()) {
		return nil, nil, 0, errNoAnswer
	}
	cmd, ctx, cancel := l.prepare(dir, env, args...)
	defer cancel()
	// Own process group so the time limit ends a child that inherited the
	// pipes. The index is the repository's own: this read does not copy it.
	ownGroup(cmd)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err = cmd.Run()
	err = l.settle(dir, ctx, err)
	if errors.Is(err, errNoAnswer) {
		return nil, nil, 0, err
	}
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
