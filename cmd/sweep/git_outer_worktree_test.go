package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAnOuterRepositoryKeepsTheWorktree(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	top := t.TempDir()
	b.data = filepath.Join(top, "trash-home")
	main := filepath.Join(top, "main")
	outer := filepath.Join(top, "outer")
	wt := filepath.Join(outer, "wt")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, "README"), []byte("m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, main, "init", "-q", "-b", "main")
	gitCmd(t, main, "add", "--", "README")
	gitCmd(t, main, "commit", "-q", "-m", "main")
	gitCmd(t, main, "branch", "side")
	if err := os.WriteFile(filepath.Join(wt, "README"), []byte("m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, outer, "init", "-q", "-b", "main")
	gitCmd(t, outer, "add", "--", "wt/README")
	gitCmd(t, outer, "commit", "-q", "-m", "outer")
	removeTree(t, wt)
	gitCmd(t, main, "worktree", "add", "-q", wt, "side")
	kept := filepath.Join(wt, "README")

	listed := gitOutput(t, outer, "ls-files")
	if !strings.Contains(listed, "wt/README") {
		t.Fatalf("the outer repository lists %q, want wt/README", listed)
	}

	scanned := b.run(t, top, "scan", "--json", "--no-shared-caches", outer)
	if scanned.status != 0 || scanned.stderr != "" {
		t.Fatalf("scan exit %d, stderr %q\n%s", scanned.status, scanned.stderr, scanned.stdout)
	}
	out := decode(t, scanned)
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, wt) {
			t.Errorf("the Scan listed %s", wt)
		}
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	plan := fmt.Sprintf("{\n  \"version\": 1,\n  \"roots\": [%q],\n  \"candidates\": [\n    {\n      \"path\": %q,\n      \"fingerprint\": {\n        \"identity\": {\"volume\": 1, \"file\": 1},\n        \"entries\": 1,\n        \"size\": 1,\n        \"newest\": \"2026-01-01T00:00:00Z\"\n      }\n    }\n  ]\n}\n", outer, wt)
	if err := os.WriteFile(planPath, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	before := gitOutput(t, outer, "status", "--short")
	got := b.run(t, top, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Git rule") || !strings.Contains(got.stdout, wt) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Git rule", got.stdout, wt)
	}
	body, err := os.ReadFile(kept)
	if err != nil || string(body) != "m\n" {
		t.Errorf("the tracked file: %q, %v", body, err)
	}
	after := gitOutput(t, outer, "status", "--short")
	if after != before {
		t.Errorf("git status changed from %q to %q", before, after)
	}
	if strings.TrimSpace(after) != "" {
		t.Errorf("git status is %q, want clean", after)
	}
}

func removeTree(t *testing.T, path string) {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "rmdir", "/s", "/q", path)
	} else {
		cmd = exec.Command("rm", "-rf", path)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("remove %s: %v\n%s", path, err, out)
	}
}
