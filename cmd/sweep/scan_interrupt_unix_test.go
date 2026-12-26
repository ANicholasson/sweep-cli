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

	"github.com/ANicholasson/sweep-cli/internal/sweeptest"
)

func TestAnInterruptedScanLeavesNoIndexCopy(t *testing.T) {
	b := build(t)
	dir, _ := b.buildFixture(t)
	repo := filepath.Join(dir, "projects", "work-app")
	tmp := t.TempDir()
	before := listing(t, dir)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// The stand-in sleeps before it runs git, so the signal arrives while
	// the Scan is still reading and cannot finish first. docker is the
	// stand-in, ahead of the machine PATH.
	slow := writeGit(t, fmt.Sprintf("#!/bin/sh\nsleep 30\nexec %q \"$@\"\n", real))
	env := prependPath(without(tempEnv(t, b, tmp), "PATH", "Path", "path"), sweeptest.DockerStandIn(t), slow, os.Getenv("PATH"))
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
	time.Sleep(200 * time.Millisecond)
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil && !errors.Is(err, syscall.ESRCH) {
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
		t.Fatalf("status %v, want death by SIGINT, which a shell reports as 130\nstdout %s\nstderr %s", exit, stdout.String(), stderr.String())
	}
	if copies := indexCopies(t, tmp); len(copies) != 0 {
		t.Fatalf("an interrupted Scan left %v", copies)
	}
	if diff := differences(before, listing(t, dir)); len(diff) != 0 {
		t.Fatalf("the Fixture changed:\n%s", strings.Join(diff, "\n"))
	}
}

func writeGit(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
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
