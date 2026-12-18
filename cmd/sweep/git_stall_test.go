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

func TestAScanEndsWhenGitNeverAnswers(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	app := filepath.Join(top, "app")
	modules := filepath.Join(app, "node_modules")
	other := filepath.Join(app, "other", "node_modules")
	for _, dir := range []string{modules, other} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(app, "package.json"), "{}\n")
	writeFile(t, filepath.Join(modules, "a.js"), "x\n")
	writeFile(t, filepath.Join(app, "other", "package.json"), "{}\n")
	writeFile(t, filepath.Join(other, "b.js"), "x\n")
	command(t, "git", "-C", app, "init", "-q", "-b", "main")

	binDir, log, pids := stallGit(t)
	env := append(without(b.commandEnv(t), "PATH", "Path", "path"), "PATH="+binDir, "SWEEP_GIT_LOG="+log, "SWEEP_GIT_PID="+pids)
	started := time.Now()
	got := b.runWithin(t, 20*time.Second, top, env, "scan", "--json", "--no-shared-caches", app)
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
	named := map[string]bool{}
	for _, u := range out.Unanswered {
		if u.Error != "git could not answer" {
			t.Errorf("unanswered %s error = %q, want git could not answer", u.Path, u.Error)
		}
		for _, path := range []string{modules, other} {
			if sameDir(t, u.Path, path) {
				named[path] = true
			}
		}
	}
	for _, path := range []string{modules, other} {
		if !named[path] {
			t.Errorf("unanswered = %+v, want %s", out.Unanswered, path)
		}
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("git was started %d times, want 1", n)
	}
	if elapsed > 15*time.Second {
		t.Errorf("the Scan waited %s, want one time limit", elapsed)
	}

	if err := os.WriteFile(log, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	table := b.runWithin(t, 20*time.Second, top, env, "scan", "--no-shared-caches", app)
	if table.status != 1 || table.stderr != "" {
		t.Fatalf("sweep scan: exit status %d, stderr %q, want 1\n%s", table.status, table.stderr, table.stdout)
	}
	if !strings.Contains(table.stdout, "Git could not answer, so a path it might track is not a Candidate\n") {
		t.Errorf("the table is\n%s\nwant the git section", table.stdout)
	}
	for _, path := range []string{modules, other} {
		if !strings.Contains(table.stdout, "\n  "+path+"\n") {
			t.Errorf("the table does not name %s\n%s", path, table.stdout)
		}
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("the table scan started git %d times, want 1", n)
	}
}

func TestCleanSkipsWhenGitNeverAnswers(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	app := filepath.Join(top, "app")
	modules := filepath.Join(app, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(app, "package.json"), "{}\n")
	writeFile(t, filepath.Join(modules, "a.js"), "x\n")
	command(t, "git", "-C", app, "init", "-q", "-b", "main")
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, top, "clean", "--dry-run", "--plan", planPath, "--all", "--no-shared-caches", app)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	if !planHolds(t, decodePlan(t, planPath), modules) {
		t.Fatalf("the Plan does not hold %s\n%s", modules, dry.stdout)
	}

	binDir, log, pids := stallGit(t)
	env := append(without(b.commandEnv(t), "PATH", "Path", "path"), "PATH="+binDir, "SWEEP_GIT_LOG="+log, "SWEEP_GIT_PID="+pids)
	started := time.Now()
	got := b.runWithin(t, 20*time.Second, top, env, "clean", "--delete", "--plan", planPath)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q, want 1\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Git rule") || !strings.Contains(got.stdout, modules) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Git rule", got.stdout, modules)
	}
	if strings.Contains(got.stdout, "Fingerprint rule") {
		t.Errorf("stdout is\n%s\nwant the Git rule", got.stdout)
	}
	body, err := os.ReadFile(filepath.Join(modules, "a.js"))
	if err != nil || string(body) != "x\n" {
		t.Errorf("the Candidate is %q, %v", body, err)
	}
	if n := lineCount(t, log); n != 1 {
		t.Errorf("git was started %d times, want 1", n)
	}
	if elapsed := time.Since(started); elapsed > 15*time.Second {
		t.Errorf("the Clean waited %s, want one time limit", elapsed)
	}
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

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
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
