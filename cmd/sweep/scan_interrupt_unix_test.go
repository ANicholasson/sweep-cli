//go:build unix

package main_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAScanDropsItsIndexCopy(t *testing.T) {
	b := build(t)
	dir, _ := b.buildFixture(t)
	repo := filepath.Join(dir, "projects", "work-app")

	t.Run("a finished Scan leaves none", func(t *testing.T) {
		tmp := t.TempDir()
		before := listing(t, dir)
		env := append(without(b.commandEnv(t), "TMPDIR"), "TMPDIR="+tmp)
		got := b.runWith(t, dir, env, "scan", "--no-shared-caches", repo)
		if got.status != 0 || got.stderr != "" {
			t.Fatalf("exit %d, stderr %q", got.status, got.stderr)
		}
		if copies := indexCopies(t, tmp); len(copies) != 0 {
			t.Fatalf("a finished Scan left %v", copies)
		}
		if diff := differences(before, listing(t, dir)); len(diff) != 0 {
			t.Fatalf("the Fixture changed:\n%s", strings.Join(diff, "\n"))
		}
	})

	t.Run("an interrupted Scan leaves none", func(t *testing.T) {
		interruptScan(t, b, dir, repo, slowGit, true)
	})

	t.Run("an interrupt while git rewrites the copy leaves none", func(t *testing.T) {
		interruptScan(t, b, dir, repo, rewritingGit, false)
	})
}

// interruptScan sends SIGINT to a Scan whose git is gitBin. group reports
// whether the signal goes to the Scan's process group. False sends it only
// to the Scan, which is the case where git still holds the copy.
func interruptScan(t *testing.T, b binaries, dir, repo string, gitBin func(*testing.T, string) string, group bool) {
	t.Helper()
	tmp := t.TempDir()
	before := listing(t, dir)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	env := without(b.commandEnv(t), "TMPDIR", "PATH")
	env = append(env, "TMPDIR="+tmp, "PATH="+gitBin(t, real)+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd := exec.Command(b.sweep, "scan", "--no-shared-caches", repo)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	})
	if !waitForIndexCopy(t, tmp, cmd.Process.Pid) {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		t.Fatalf("no index copy appeared\nstdout %s\nstderr %s", stdout.String(), stderr.String())
	}
	sig := cmd.Process.Pid
	if group {
		sig = -sig
	}
	if err := syscall.Kill(sig, syscall.SIGINT); err != nil && !errors.Is(err, syscall.ESRCH) {
		t.Fatal(err)
	}
	err = waitExit(cmd)
	if err == nil {
		t.Fatal("the Scan exited 0 after SIGINT")
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatal(err)
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGINT {
		t.Fatalf("status %v, want death by SIGINT, which a shell reports as 130\nstderr %s", exit, stderr.String())
	}
	if copies := indexCopies(t, tmp); len(copies) != 0 {
		t.Fatalf("an interrupted Scan left %v", copies)
	}
	time.Sleep(300 * time.Millisecond)
	if copies := indexCopies(t, tmp); len(copies) != 0 {
		t.Fatalf("a copy reappeared after the Scan exited: %v", copies)
	}
	if diff := differences(before, listing(t, dir)); len(diff) != 0 {
		t.Fatalf("the Fixture changed:\n%s", strings.Join(diff, "\n"))
	}
}

// slowGit is a git that sleeps while the index copy is in use, so the
// interrupt lands in that window. The real git does the read.
func slowGit(t *testing.T, real string) string {
	t.Helper()
	return writeGit(t, fmt.Sprintf("#!/bin/sh\nif [ -n \"$GIT_INDEX_FILE\" ]; then\n\tsleep 5\nfi\nexec %q \"$@\"\n", real))
}

// rewritingGit keeps writing the index copy and ignores SIGINT, so the
// copy stays in use until the Scan itself stops that process.
func rewritingGit(t *testing.T, real string) string {
	t.Helper()
	return writeGit(t, fmt.Sprintf("#!/bin/sh\nif [ -n \"$GIT_INDEX_FILE\" ]; then\n\ttrap '' INT\n\twhile true; do\n\t\tprintf 'x\\n' >> \"$GIT_INDEX_FILE\"\n\t\tsleep 0.05\n\tdone\nfi\nexec %q \"$@\"\n", real))
}

func writeGit(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func waitForIndexCopy(t *testing.T, dir string, pid int) bool {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if len(indexCopies(t, dir)) > 0 {
			return true
		}
		if err := syscall.Kill(pid, 0); err != nil {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func waitExit(cmd *exec.Cmd) error {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		return errors.New("the Scan did not exit after SIGINT")
	}
}

func indexCopies(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sweep-index-") {
			names = append(names, e.Name())
		}
	}
	return names
}
