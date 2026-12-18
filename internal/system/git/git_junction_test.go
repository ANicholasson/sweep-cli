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
