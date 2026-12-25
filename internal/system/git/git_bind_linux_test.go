//go:build linux

package git

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
	"golang.org/x/sys/unix"
)

func TestASharedWorkTreeReadsTheNearestIndex(t *testing.T) {
	if os.Getenv("SWEEP_GIT_MOUNT") != "1" {
		reexecInMountNamespace(t)
		return
	}
	top := t.TempDir()
	outer := filepath.Join(top, "outer")
	app := filepath.Join(outer, "app")
	real := filepath.Join(app, "real")
	alias := filepath.Join(outer, "alias")
	modules := filepath.Join(real, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(alias, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount(real, alias, "", unix.MS_BIND, ""); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = unix.Unmount(alias, unix.MNT_DETACH) })

	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "commit", "-q", "--allow-empty", "-m", "Empty")
	git(t, app, "init", "-q", "-b", "main")
	git(t, app, "config", "core.worktree", outer)
	gitDir := filepath.Join(app, ".git")
	git(t, outer, "--git-dir", gitDir, "add", "-f", "alias/node_modules/a.js")
	git(t, outer, "--git-dir", gitDir, "commit", "-q", "-m", "Track")

	home := exec.Command("git", "ls-files", "--full-name")
	home.Dir = app
	listed, err := home.Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatalf("ls-files from the directory that holds .git is %q, want empty so the index name is outside that directory", listed)
	}

	cmd := exec.Command("git", "ls-files")
	cmd.Dir = modules
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Fatalf("the listing from inside the directory is %q, want empty so the index name is the bind mount", out)
	}
	if got := (Local{}).State(modules); got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
}

func reexecInMountNamespace(t *testing.T) {
	t.Helper()
	bin, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	testArgs := []string{bin, "-test.run=^" + t.Name() + "$", "-test.count=1"}
	cmd := exec.Command("unshare", append([]string{"--user", "--map-root-user", "--mount"}, testArgs...)...)
	cmd.Env = append(os.Environ(), "SWEEP_GIT_MOUNT=1")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return
	}
	if !bytes.Contains(out, []byte("uid_map")) {
		t.Fatalf("mount namespace: %v\n%s", err, out)
	}
	cmd = exec.Command("sudo", append([]string{"-n", "env", "SWEEP_GIT_MOUNT=1", "unshare", "--mount"}, testArgs...)...)
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("mount namespace: %v\n%s", err, out)
	}
}
