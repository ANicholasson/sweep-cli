//go:build darwin || windows

package main_test

import (
	"os"
	"path/filepath"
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
	if err := os.Rename(modules, tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(app, "node_modules")); err != nil {
		t.Fatal(err)
	}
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
