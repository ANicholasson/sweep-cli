//go:build linux || darwin || windows

package trash

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRenameAsideDoesNotReplaceAnExistingName(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(dir, ".node_modules.aside.1")
	if err := os.Mkdir(blocker, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(blocker, "precious.txt"), []byte("precious\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	held, err := In(filepath.Join(dir, "Trash")).RenameAside(dir, src)
	if err != nil {
		t.Fatal(err)
	}
	if held == blocker {
		t.Fatal("the rename replaced an existing name")
	}
	got, err := os.ReadFile(filepath.Join(blocker, "precious.txt"))
	if err != nil || string(got) != "precious\n" {
		t.Errorf("the existing name is %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(held, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("the renamed tree is %q, %v", got, err)
	}
}

func TestMoveBackLeavesBothTreesWhenThePathIsTaken(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := In(filepath.Join(dir, "Trash"))
	held, err := bin.RenameAside(dir, src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := bin.MoveBack(dir, held, src); err == nil {
		t.Fatal("MoveBack replaced the path")
	}
	got, err := os.ReadFile(filepath.Join(held, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("the renamed tree is %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(src, "new.txt"))
	if err != nil || string(got) != "new\n" {
		t.Errorf("the path taken after the rename is %q, %v", got, err)
	}
}
