//go:build unix

package main_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// The Fixture's .git entries are a directory or a gitdir file. A fifo is
// neither, so this tree is built here. Reading the fifo would block, and
// the Scan must still end.
func TestAFifoGitEntryDoesNotHoldTheScan(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	app := filepath.Join(top, "app")
	modules := filepath.Join(app, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(app, ".git"), 0o644); err != nil {
		t.Fatal(err)
	}
	b.config = filepath.Join(top, "config")
	b.home = filepath.Join(top, "home")
	if err := os.MkdirAll(b.config, 0o755); err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	got := b.runWithin(t, 3*time.Second, top, b.commandEnv(t), "scan", "--json", "--no-shared-caches", app)
	elapsed := time.Since(started)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("sweep scan --json: exit status %d, stderr %q, want 1\n%s", got.status, got.stderr, got.stdout)
	}
	out := decode(t, got)
	if !unansweredPath(t, out, modules) {
		t.Errorf("unanswered = %+v, want %s", out.Unanswered, modules)
	}
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, modules) {
			t.Errorf("listed %s", c.Path)
		}
	}
	if elapsed > 2*time.Second {
		t.Fatalf("the Scan waited %s, want an unread .git to be unanswered at once", elapsed)
	}
}
