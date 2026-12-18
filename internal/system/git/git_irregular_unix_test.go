//go:build !windows

package git

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func TestAnIrregularFileDoesNotFailTheSearch(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "pipe"), 0o644); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(t.TempDir(), "via")
	if err := os.Symlink(app, via); err != nil {
		t.Fatal(err)
	}
	rels, inside, ok := sameTree(root, via)
	if !ok || !inside || !slices.Contains(rels, "app") {
		t.Fatalf("rels = %q, inside = %v, ok = %v, want app despite the pipe", rels, inside, ok)
	}
}
