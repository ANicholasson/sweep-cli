//go:build windows

package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

func TestAJunctionIsAnotherNameOfTheDirectory(t *testing.T) {
	root := t.TempDir()
	modules := filepath.Join(root, "real", "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	junction := filepath.Join(root, "junc")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, filepath.Join(root, "real")).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}
	git(t, root, "init", "-q", "-b", "main")
	git(t, root, "add", "--", "junc/node_modules/a.js")
	git(t, root, "commit", "-q", "-m", "Track")
	via := filepath.Join(t.TempDir(), "via")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", via, filepath.Join(root, "real")).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}

	rels, inside, ok := sameTree(root, via)
	if !ok || !inside || !slices.Contains(rels, "junc") {
		t.Fatalf("rels = %q, inside = %v, ok = %v, want the junction name", rels, inside, ok)
	}
	if got := (Local{}).State(filepath.Join(via, "node_modules")); got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
}

func TestAChainOfJunctionsIsStillTracked(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real")
	modules := filepath.Join(real, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mid := filepath.Join(root, "mid")
	if err := os.MkdirAll(mid, 0o755); err != nil {
		t.Fatal(err)
	}
	junc2 := filepath.Join(mid, "junc2")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junc2, real).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}
	junc1 := filepath.Join(root, "junc1")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junc1, mid).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}
	git(t, root, "init", "-q", "-b", "main")
	git(t, root, "add", "--", "junc1/junc2/node_modules/a.js")
	git(t, root, "commit", "-q", "-m", "Track")

	if got := (Local{}).State(modules); got != safety.Tracked {
		t.Errorf("State of the directory = %v, want Tracked", got)
	}
}

func TestAnOuterRepositoryReachedThroughAJunctionStaysTracked(t *testing.T) {
	top := t.TempDir()
	outer := filepath.Join(top, "outer")
	target := filepath.Join(top, "target", "node_modules")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outer, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(outer, "link")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, filepath.Dir(target)).CombinedOutput(); err != nil {
		t.Fatalf("mklink /J: %v\n%s", err, out)
	}
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "add", "--", "link/node_modules/a.js")
	git(t, outer, "commit", "-q", "-m", "Track")
	git(t, filepath.Dir(target), "init", "-q", "-b", "main")

	if got := (Local{}).State(filepath.Join(link, "node_modules")); got != safety.Tracked {
		t.Errorf("State through the junction = %v, want Tracked", got)
	}
}
