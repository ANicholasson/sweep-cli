package main_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestASymlinkedGitDirectoryKeepsThePath(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	store := filepath.Join(top, "store", "outer.git")
	outer := filepath.Join(top, "outer")
	app := filepath.Join(outer, "app")
	modules := filepath.Join(app, "node_modules")
	kept := filepath.Join(modules, "x", "a.js")
	if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, outer, "--git-dir", store, "--work-tree", outer, "init", "-q", "-b", "main")
	if err := os.Symlink(store, filepath.Join(outer, ".git")); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	gitCmd(t, outer, "add", "-f", "app")
	gitCmd(t, outer, "commit", "-q", "-m", "Track")
	gitCmd(t, app, "init", "-q", "-b", "main")
	listed := gitOutput(t, outer, "ls-files")
	if !strings.Contains(listed, "app/node_modules/x/a.js") {
		t.Fatalf("the outer repository lists %q, want the tracked file", listed)
	}

	scanned := b.run(t, top, "scan", "--json", "--no-shared-caches", app)
	if scanned.status != 0 || scanned.stderr != "" {
		t.Fatalf("scan exit %d, stderr %q\n%s", scanned.status, scanned.stderr, scanned.stdout)
	}
	out := decode(t, scanned)
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, modules) {
			t.Errorf("the Scan listed %s", modules)
		}
	}
	for _, u := range out.Unanswered {
		if sameDir(t, u.Path, modules) {
			t.Errorf("the Scan could not answer about %s", modules)
		}
	}
}
