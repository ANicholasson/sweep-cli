package main_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// The Fixture's git answers, so these tests put a stand-in that never
// returns on PATH. Sweep does not report how many git processes it started.
// The stand-in's log is that count. The two Candidates under
// projects/tracked-app are one repository. --no-shared-caches leaves the
// Fixture's other roots out, so one start is that repository.
func TestAScanEndsWhenGitNeverAnswers(t *testing.T) {
	b, dir, root, paths := trackedPair(t)
	before := listing(t, dir)
	t.Cleanup(func() {
		for _, d := range differences(before, listing(t, dir)) {
			t.Errorf("the Fixture changed during a Scan: %s", d)
		}
	})
	binDir, log, pids := stallGit(t)
	env := append(without(b.commandEnv(t), "PATH", "Path", "path"), "PATH="+binDir, "SWEEP_GIT_LOG="+log, "SWEEP_GIT_PID="+pids)

	started := time.Now()
	got := b.runWithin(t, 20*time.Second, dir, env, "scan", "--json", "--no-shared-caches", root)
	elapsed := time.Since(started)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("sweep scan --json: exit status %d, stderr %q, want 1\n%s", got.status, got.stderr, got.stdout)
	}
	out := decode(t, got)
	if len(out.Candidates) != 0 {
		t.Errorf("candidates = %+v, want none", out.Candidates)
	}
	if len(out.Unreadable) != 0 {
		t.Errorf("unreadable = %+v, want none", out.Unreadable)
	}
	for _, path := range paths {
		if !unansweredPath(t, out, path) {
			t.Errorf("unanswered = %+v, want %s", out.Unanswered, path)
		}
	}
	for _, u := range out.Unanswered {
		if u.Error != "git could not answer" {
			t.Errorf("unanswered %s error = %q, want git could not answer", u.Path, u.Error)
		}
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("git was started %d times, want 1 for the two Candidates", n)
	}
	if elapsed > 15*time.Second {
		t.Errorf("the Scan waited %s, want one time limit", elapsed)
	}
	tracked := exec.Command("git", "-C", root, "--no-optional-locks", "ls-files")
	listed, err := tracked.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	if !bytes.Contains(listed, []byte("node_modules/")) {
		t.Fatalf("git ls-files printed %q, want the tracked files", listed)
	}

	if err := os.WriteFile(log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	table := b.runWithin(t, 20*time.Second, dir, env, "scan", "--no-shared-caches", root)
	if table.status != 1 || table.stderr != "" {
		t.Fatalf("sweep scan: exit status %d, stderr %q, want 1\n%s", table.status, table.stderr, table.stdout)
	}
	if !strings.Contains(table.stdout, "No Candidates.\n") {
		t.Errorf("the table is\n%s\nwant No Candidates.", table.stdout)
	}
	if !strings.Contains(table.stdout, "Git could not answer, so a path it might track is not a Candidate\n") {
		t.Errorf("the table is\n%s\nwant the git section", table.stdout)
	}
	for _, path := range paths {
		if !strings.Contains(table.stdout, "\n  "+path+"\n") {
			t.Errorf("the table does not name %s\n%s", path, table.stdout)
		}
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("the table scan started git %d times, want 1", n)
	}
}

// The Answer key lists five paths under projects/work-app: two Worktree
// Candidates and three Worktree Traps. Each is a linked Worktree of that
// one repository. The stand-in never returns. Sweep does not report how
// many git processes it started; the stand-in's log is that count.
// --no-shared-caches leaves every other Root out.
func TestAScanOfLinkedWorktreesCostsOneTimeLimit(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.config = filepath.Join(dir, "config")
	b.home = filepath.Join(dir, "home")
	if err := os.MkdirAll(b.config, 0o755); err != nil {
		t.Fatal(err)
	}
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	var paths []string
	for _, c := range key.Candidates {
		if strings.HasPrefix(c.Path, "projects/work-app/") {
			paths = append(paths, at(c.Path))
		}
	}
	for _, trap := range key.Traps {
		if strings.HasPrefix(trap.Path, "projects/work-app/") {
			paths = append(paths, at(trap.Path))
		}
	}
	if len(paths) != 5 {
		t.Fatalf("the Answer key has %d paths under projects/work-app, want the five linked Worktrees", len(paths))
	}
	before := listing(t, dir)
	t.Cleanup(func() {
		for _, d := range differences(before, listing(t, dir)) {
			t.Errorf("the Fixture changed during a Scan: %s", d)
		}
	})
	binDir, log, pids := stallGit(t)
	env := append(without(b.commandEnv(t), "PATH", "Path", "path"), "PATH="+binDir, "SWEEP_GIT_LOG="+log, "SWEEP_GIT_PID="+pids)
	root := at("projects/work-app")

	started := time.Now()
	got := b.runWithin(t, 20*time.Second, dir, env, "scan", "--json", "--no-shared-caches", root)
	elapsed := time.Since(started)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("sweep scan --json: exit status %d, stderr %q, want 1\n%s", got.status, got.stderr, got.stdout)
	}
	out := decode(t, got)
	for _, c := range out.Candidates {
		for _, path := range paths {
			if sameDir(t, c.Path, path) {
				t.Errorf("listed %s, which git could not answer about", c.Path)
			}
		}
	}
	for _, path := range paths {
		if !unansweredPath(t, out, path) {
			t.Errorf("unanswered = %+v, want %s", out.Unanswered, path)
		}
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("git was started %d times, want 1 for the repository and its linked Worktrees", n)
	}
	if elapsed > 15*time.Second {
		t.Errorf("the Scan waited %s, want one time limit", elapsed)
	}
	body, err := os.ReadFile(filepath.Join(root, "kept", "src.txt"))
	if err != nil || string(body) != "fn main() {}\n" {
		t.Errorf("kept/src.txt is %q, %v", body, err)
	}
}

// The Fixture's .git is a directory, and each linked Worktree's .git is a
// gitdir file. A symlink in place of the directory is not in the Fixture,
// so this tree is built here. The stand-in's log is the start count.
func TestASymlinkedGitDirectoryCostsOneTimeLimit(t *testing.T) {
	top := t.TempDir()
	repo := filepath.Join(top, "app")
	gitDir := filepath.Join(repo, "gitdir")
	kept := filepath.Join(repo, "kept")
	modules := filepath.Join(repo, "node_modules")
	if err := os.MkdirAll(filepath.Join(gitDir, "worktrees", "kept"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(kept, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(gitDir, filepath.Join(repo, ".git")); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	rel, err := filepath.Rel(kept, filepath.Join(gitDir, "worktrees", "kept"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, ".git"), []byte("gitdir: "+filepath.ToSlash(rel)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "worktrees", "kept", "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	b := build(t)
	b.config = filepath.Join(top, "config")
	b.home = filepath.Join(top, "home")
	if err := os.MkdirAll(b.config, 0o755); err != nil {
		t.Fatal(err)
	}
	binDir, log, pids := stallGit(t)
	env := append(without(b.commandEnv(t), "PATH", "Path", "path"), "PATH="+binDir, "SWEEP_GIT_LOG="+log, "SWEEP_GIT_PID="+pids)
	started := time.Now()
	got := b.runWithin(t, 20*time.Second, top, env, "scan", "--json", "--no-shared-caches", repo)
	elapsed := time.Since(started)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("sweep scan --json: exit status %d, stderr %q, want 1\n%s", got.status, got.stderr, got.stdout)
	}
	out := decode(t, got)
	if !unansweredPath(t, out, modules) || !unansweredPath(t, out, kept) {
		t.Errorf("unanswered = %+v, want %s and %s", out.Unanswered, modules, kept)
	}
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, modules) || sameDir(t, c.Path, kept) {
			t.Errorf("listed %s", c.Path)
		}
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("git was started %d times, want 1", n)
	}
	if elapsed > 15*time.Second {
		t.Errorf("the Scan waited %s, want one time limit", elapsed)
	}
}

func TestCleanSkipsWhenGitNeverAnswers(t *testing.T) {
	b, dir, root, paths := trackedPair(t)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--all", "--no-shared-caches", root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) != len(paths) {
		t.Fatalf("Plan paths = %v, want %v", planPaths(t, planned), paths)
	}
	for _, path := range paths {
		if !planHolds(t, planned, path) {
			t.Errorf("the Plan does not hold %s", path)
		}
	}
	before := map[string][]byte{}
	kept := map[string]string{}
	for _, path := range paths {
		// The bytes are whatever the Fixture wrote, read before the Clean.
		file := firstFile(t, path)
		body, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		kept[path] = file
		before[path] = body
	}
	snap := listing(t, dir)

	binDir, log, pids := stallGit(t)
	env := append(without(b.commandEnv(t), "PATH", "Path", "path"), "PATH="+binDir, "SWEEP_GIT_LOG="+log, "SWEEP_GIT_PID="+pids)
	started := time.Now()
	got := b.runWithin(t, 20*time.Second, dir, env, "clean", "--delete", "--plan", planPath)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q, want 1\n%s", got.status, got.stderr, got.stdout)
	}
	if strings.Contains(got.stdout, "Fingerprint rule") {
		t.Errorf("stdout is\n%s\nwant the Git rule", got.stdout)
	}
	for _, path := range paths {
		if !strings.Contains(got.stdout, "Git rule") || !strings.Contains(got.stdout, path) {
			t.Errorf("stdout is\n%s\nwant a Skip of %s under the Git rule", got.stdout, path)
		}
		body, err := os.ReadFile(kept[path])
		if err != nil || !bytes.Equal(body, before[path]) {
			t.Errorf("%s is %q, %v, want the bytes from before the Clean", kept[path], body, err)
		}
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("git was started %d times, want 1 for the two Candidates", n)
	}
	if elapsed := time.Since(started); elapsed > 15*time.Second {
		t.Errorf("the Clean waited %s, want one time limit", elapsed)
	}
	for _, d := range differences(snap, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

// trackedPair is the Fixture and the two Candidates in its one repository,
// projects/tracked-app.
func trackedPair(t *testing.T) (binaries, string, string, []string) {
	t.Helper()
	b := build(t)
	dir, key := b.buildFixture(t)
	b.config = filepath.Join(dir, "config")
	b.home = filepath.Join(dir, "home")
	if err := os.MkdirAll(b.config, 0o755); err != nil {
		t.Fatal(err)
	}
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	var paths []string
	for _, c := range key.Candidates {
		if strings.HasPrefix(c.Path, "projects/tracked-app/") {
			paths = append(paths, at(c.Path))
		}
	}
	if len(paths) != 2 {
		t.Fatalf("the Answer key has %d Candidates in projects/tracked-app, want 2", len(paths))
	}
	return b, dir, at("projects/tracked-app"), paths
}

func unansweredPath(t *testing.T, out scanJSON, path string) bool {
	t.Helper()
	for _, u := range out.Unanswered {
		if sameDir(t, u.Path, path) && u.Error == "git could not answer" {
			return true
		}
	}
	return false
}

// firstFile is one file the Fixture wrote inside path. The Clean must leave
// those bytes in place. Sweep's report is not the source of the bytes.
func firstFile(t *testing.T, root string) string {
	t.Helper()
	var found string
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if found != "" || d.IsDir() {
			return nil
		}
		found = p
		return filepath.SkipAll
	})
	if err != nil || found == "" {
		t.Fatalf("no file inside %s: %v", root, err)
	}
	return found
}

func (b binaries) runWithin(t *testing.T, limit time.Duration, dir string, env []string, args ...string) ran {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, b.sweep, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = 200 * time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("sweep did not finish within %s\n%s%s", limit, stdout.String(), stderr.String())
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return ran{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

func stallGit(t *testing.T) (binDir, log, pids string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "starts")
	pids = filepath.Join(dir, "pids")
	t.Cleanup(func() { killStall(pids) })
	src := filepath.Join(dir, "src")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "main.go"), []byte(stallSource), 0o644); err != nil {
		t.Fatal(err)
	}
	mod := "module stallgit\n\ngo " + stallGoLine() + "\n"
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte(mod), 0o644); err != nil {
		t.Fatal(err)
	}
	name := "git"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binDir = filepath.Join(dir, "bin")
	if err := os.Mkdir(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", filepath.Join(binDir, name), ".")
	cmd.Dir = src
	if msg, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build git: %v\n%s", err, msg)
	}
	return binDir, log, pids
}

func lineCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	return bytes.Count(data, []byte("\n"))
}

func killStall(path string) {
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

func stallGoLine() string {
	v := strings.TrimPrefix(runtime.Version(), "go")
	i := 0
	for i < len(v) && (v[i] == '.' || (v[i] >= '0' && v[i] <= '9')) {
		i++
	}
	return v[:i]
}

const stallSource = `package main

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
