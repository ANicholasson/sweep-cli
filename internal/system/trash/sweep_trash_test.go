//go:build linux || darwin || windows

package trash

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSweepTrashIsTheDirectoryOnEverySystem(t *testing.T) {
	trashDir := filepath.Join(t.TempDir(), "trash")
	xdg := t.TempDir()
	t.Setenv("SWEEP_TRASH", trashDir)
	t.Setenv("XDG_DATA_HOME", xdg)
	mover, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if mover.Where() != trashDir {
		t.Fatalf("where = %q, want %s", mover.Where(), trashDir)
	}
	dir := t.TempDir()
	src := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := mover.Move(dir, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(trashDir, "files", "keep.txt")); err != nil {
		t.Fatalf("the file is not in $SWEEP_TRASH: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(trashDir, ".info")); !os.IsNotExist(err) {
		t.Fatalf("$SWEEP_TRASH used the macOS info directory: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(xdg, "Trash")); !os.IsNotExist(err) {
		t.Fatalf("XDG_DATA_HOME was used: %v", err)
	}
	if err := mover.Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("restored %q, %v", got, err)
	}
}
