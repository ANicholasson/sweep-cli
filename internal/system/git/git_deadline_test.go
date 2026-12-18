package git

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

func TestACommandThatNeverAnswersIsUnknown(t *testing.T) {
	bin, log := hangGit(t)
	repo := workTree(t)
	modules := filepath.Join(repo, "node_modules")
	other := filepath.Join(repo, "other")
	local := Open()
	local.Bin = bin
	local.Wait = 200 * time.Millisecond

	started := time.Now()
	if got := stateWithin(t, local, modules, 5*time.Second); got != safety.Unknown {
		t.Fatalf("State = %v, want Unknown", got)
	}
	if got := stateWithin(t, local, other, time.Second); got != safety.Unknown {
		t.Fatalf("State of a second path = %v, want Unknown", got)
	}
	elapsed := time.Since(started)
	if elapsed > 2*time.Second {
		t.Fatalf("two paths in one repository waited %s, want one time limit", elapsed)
	}
	if got := startedCount(t, log); got != 1 {
		t.Fatalf("git was started %d times, want 1", got)
	}
}

func TestLinkedWorktreesAreOneRepository(t *testing.T) {
	repo := t.TempDir()
	gitDir := filepath.Join(repo, ".git")
	kept := filepath.Join(repo, "kept")
	spare := filepath.Join(repo, "spare")
	linkWorktree(t, gitDir, kept, "kept")
	linkWorktree(t, gitDir, spare, "spare")
	other := workTree(t)

	mainKey := keyOf(t, filepath.Join(repo, "note.txt"))
	keptKey := keyOf(t, filepath.Join(kept, "src.txt"))
	spareKey := keyOf(t, filepath.Join(spare, "src.txt"))
	if mainKey != keptKey || mainKey != spareKey {
		t.Fatalf("keys = %s, %s, %s, want one repository", mainKey, keptKey, spareKey)
	}
	if keyOf(t, other) == mainKey {
		t.Fatal("a second repository shares the key")
	}

	bin, log := hangGit(t)
	local := Open()
	local.Bin = bin
	local.Wait = 200 * time.Millisecond
	started := time.Now()
	if got := stateWithin(t, local, kept, 5*time.Second); got != safety.Unknown {
		t.Fatalf("State of a linked worktree = %v, want Unknown", got)
	}
	if got := stateWithin(t, local, spare, time.Second); got != safety.Unknown {
		t.Fatalf("State of a second linked worktree = %v, want Unknown", got)
	}
	if got := stateWithin(t, local, repo, time.Second); got != safety.Unknown {
		t.Fatalf("State of the main work tree = %v, want Unknown", got)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("a repository and its linked worktrees waited %s, want one time limit", elapsed)
	}
	if got := startedCount(t, log); got != 1 {
		t.Fatalf("git was started %d times, want 1", got)
	}
}

func keyOf(t *testing.T, dir string) string {
	t.Helper()
	key, unread := repoKey(dir, time.Second)
	if unread {
		t.Fatalf("repoKey(%s) could not be read", dir)
	}
	return key
}

func TestASymlinkedGitDirectoryIsOneRepository(t *testing.T) {
	repo := t.TempDir()
	gitDir := filepath.Join(repo, "gitdir")
	if err := os.MkdirAll(gitDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(gitDir, filepath.Join(repo, ".git")); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	kept := filepath.Join(repo, "kept")
	linkWorktree(t, gitDir, kept, "kept")

	mainKey := keyOf(t, filepath.Join(repo, "note.txt"))
	keptKey := keyOf(t, filepath.Join(kept, "src.txt"))
	if mainKey != keptKey {
		t.Fatalf("keys = %s and %s, want the symlink and the linked worktree to be one repository", mainKey, keptKey)
	}

	bin, log := hangGit(t)
	local := Open()
	local.Bin = bin
	local.Wait = 200 * time.Millisecond
	started := time.Now()
	if got := stateWithin(t, local, repo, 5*time.Second); got != safety.Unknown {
		t.Fatalf("State of the main work tree = %v, want Unknown", got)
	}
	if got := stateWithin(t, local, kept, time.Second); got != safety.Unknown {
		t.Fatalf("State of the linked worktree = %v, want Unknown", got)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("a symlinked git directory and its worktree waited %s, want one time limit", elapsed)
	}
	if got := startedCount(t, log); got != 1 {
		t.Fatalf("git was started %d times, want 1", got)
	}
}

func linkWorktree(t *testing.T, gitDir, wt, name string) {
	t.Helper()
	gd := filepath.Join(gitDir, "worktrees", name)
	if err := os.MkdirAll(gd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(wt, gd)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.ToSlash(rel)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gd, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestATimeoutDoesNotSilenceASecondRepository(t *testing.T) {
	bin, log := hangGit(t)
	first := workTree(t)
	second := workTree(t)
	local := Open()
	local.Bin = bin
	local.Wait = 200 * time.Millisecond

	started := time.Now()
	if got := stateWithin(t, local, filepath.Join(first, "a"), 5*time.Second); got != safety.Unknown {
		t.Fatalf("State = %v, want Unknown", got)
	}
	if got := stateWithin(t, local, filepath.Join(second, "b"), 5*time.Second); got != safety.Unknown {
		t.Fatalf("State of a second repository = %v, want Unknown", got)
	}
	if got := stateWithin(t, local, filepath.Join(first, "c"), time.Second); got != safety.Unknown {
		t.Fatalf("State of a path already given up = %v, want Unknown", got)
	}
	elapsed := time.Since(started)
	if elapsed > 2*time.Second {
		t.Fatalf("two repositories waited %s, want two time limits and then an immediate answer", elapsed)
	}
	if got := startedCount(t, log); got != 2 {
		t.Fatalf("git was started %d times, want 2", got)
	}
}

func TestReclaimableAsksASilentRepositoryOnce(t *testing.T) {
	bin, log := hangGit(t)
	repo := workTree(t)
	local := Open()
	local.Bin = bin
	local.Wait = 200 * time.Millisecond

	started := time.Now()
	if stateWithinBool(t, local.Reclaimable, repo, 5*time.Second) {
		t.Fatal("Reclaimable = true, want false")
	}
	if stateWithinBool(t, local.Reclaimable, repo, time.Second) {
		t.Fatal("Reclaimable again = true, want false")
	}
	if got := stateWithin(t, local, repo, time.Second); got != safety.Unknown {
		t.Fatalf("State after Reclaimable = %v, want Unknown", got)
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("Reclaimable waited %s, want one time limit", elapsed)
	}
	if got := startedCount(t, log); got != 1 {
		t.Fatalf("git was started %d times, want 1", got)
	}
}

func stateWithin(t *testing.T, local Local, path string, limit time.Duration) safety.State {
	t.Helper()
	got := make(chan safety.State, 1)
	go func() { got <- local.State(path) }()
	select {
	case state := <-got:
		return state
	case <-time.After(limit):
		t.Fatalf("State did not return within %s", limit)
	}
	return 0
}

func stateWithinBool(t *testing.T, ask func(string) bool, path string, limit time.Duration) bool {
	t.Helper()
	got := make(chan bool, 1)
	go func() { got <- ask(path) }()
	select {
	case v := <-got:
		return v
	case <-time.After(limit):
		t.Fatalf("the question did not return within %s", limit)
	}
	return false
}

func workTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func hangGit(t *testing.T) (bin, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "starts")
	pids := filepath.Join(dir, "pids")
	t.Setenv("SWEEP_GIT_LOG", log)
	t.Setenv("SWEEP_GIT_PID", pids)
	t.Cleanup(func() { killRecorded(pids) })
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(hangSource), 0o644); err != nil {
		t.Fatal(err)
	}
	mod := "module hanggit\n\ngo " + goLine() + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	name := "git"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin = filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", bin, ".")
	cmd.Dir = dir
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build git: %v\n%s", err, msg)
	}
	return bin, log
}

func startedCount(t *testing.T, log string) int {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return bytes.Count(data, []byte("\n"))
}

func killRecorded(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pid, err := strconv.Atoi(line)
		if err != nil {
			continue
		}
		proc, err := os.FindProcess(pid)
		if err != nil {
			continue
		}
		_ = proc.Kill()
	}
}

func goLine() string {
	v := strings.TrimPrefix(runtime.Version(), "go")
	i := 0
	for i < len(v) && (v[i] == '.' || (v[i] >= '0' && v[i] <= '9')) {
		i++
	}
	return v[:i]
}

const hangSource = `package main

import (
	"os"
	"strconv"
	"time"
)

func main() {
	if path := os.Getenv("SWEEP_GIT_PID"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.Write([]byte(strconv.Itoa(os.Getpid()) + "\n"))
			_ = f.Close()
		}
	}
	if log := os.Getenv("SWEEP_GIT_LOG"); log != "" {
		f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			_, _ = f.Write([]byte("1\n"))
			_ = f.Close()
		}
	}
	time.Sleep(time.Hour)
}
`
