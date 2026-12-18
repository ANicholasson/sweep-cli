//go:build unix

package git

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

func TestAChildLeftByGitDoesNotHoldTheRead(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("SWEEP_GIT_PID", pidFile)
	script := filepath.Join(t.TempDir(), "git")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30 &\necho $! > \"$SWEEP_GIT_PID\"\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killRecorded(pidFile) })

	started := time.Now()
	got := (Local{Bin: script, Wait: 200 * time.Millisecond}).State(t.TempDir())
	elapsed := time.Since(started)
	if got != safety.Unknown {
		t.Fatalf("State = %v, want Unknown", got)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("State waited %s, want the deadline to end it while sleep is still running", elapsed)
	}
	pid := recordedPID(t, pidFile)
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("sleep %d is already gone (%v); the read waited for the child or killed it", pid, err)
	}
}

func TestReclaimableEndsAChildThatHoldsTheOutput(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("SWEEP_GIT_PID", pidFile)
	script := filepath.Join(t.TempDir(), "git")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30 &\necho $! > \"$SWEEP_GIT_PID\"\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { killRecorded(pidFile) })
	dir := t.TempDir()
	local := Open()
	local.Bin = script
	local.Wait = 200 * time.Millisecond

	started := time.Now()
	if stateWithinBool(t, local.Reclaimable, dir, 5*time.Second) {
		t.Fatal("Reclaimable = true, want false")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("Reclaimable waited %s, want the deadline to end it", elapsed)
	}
	pid := recordedPID(t, pidFile)
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("sleep %d is still running; the time limit ended the shell and left its child", pid)
}

func recordedPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSpace(string(data))
	pid, err := strconv.Atoi(line)
	if err != nil {
		t.Fatalf("pid file is %q", data)
	}
	return pid
}
