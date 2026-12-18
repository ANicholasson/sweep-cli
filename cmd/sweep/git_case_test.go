//go:build darwin || windows

package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestADifferentCaseIsNotACandidate(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	app := filepath.Join(top, "app")
	modules := filepath.Join(app, "Node_Modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, app, "init", "-q", "-b", "main")
	gitCmd(t, app, "add", "--", "Node_Modules/a.js", "package.json")
	gitCmd(t, app, "commit", "-q", "-m", "Track")
	tmp := filepath.Join(app, "modules-tmp")
	movePath(t, modules, tmp)
	movePath(t, tmp, filepath.Join(app, "node_modules"))
	entries, err := os.ReadDir(app)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), "node_modules") {
			name = e.Name()
		}
	}
	if !strings.EqualFold(name, "node_modules") || name == "Node_Modules" {
		t.Fatalf("the directory on disk is %q, want node_modules", name)
	}
	got := b.run(t, top, "scan", "--json", "--no-shared-caches", app)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("scan exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	out := decode(t, got)
	want := filepath.Join(app, name)
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, want) {
			t.Errorf("the Scan listed %s", want)
		}
	}
	if len(out.Unanswered) != 0 {
		t.Errorf("unanswered = %+v, want none", out.Unanswered)
	}
}

// movePath changes a directory's name on disk and leaves the git index
// alone. Two steps are what makes a case-only change stick.
func movePath(t *testing.T, from, to string) {
	t.Helper()
	name, args := "mv", []string{from, to}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "move", from, to}
	}
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("move %s to %s: %v\n%s", from, to, err, out)
	}
}
