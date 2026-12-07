//go:build linux || darwin || windows

package trash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRenameAsideOfTheRootStaysInside(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "_cacache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	held, err := In(filepath.Join(dir, "Trash")).RenameAside(cache, cache)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(held, cache+string(filepath.Separator)) {
		t.Fatalf("renamed to %s, which is outside %s", held, cache)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".aside.") {
			t.Errorf("aside name %s is outside the Root", e.Name())
		}
	}
	got, err := os.ReadFile(filepath.Join(held, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("the renamed tree is %q, %v", got, err)
	}
	if err := In(filepath.Join(dir, "Trash")).MoveBack(cache, held, cache); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(cache, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("moved back is %q, %v", got, err)
	}
	if _, err := os.Lstat(held); !os.IsNotExist(err) {
		t.Fatalf("the inside name is still there: %v", err)
	}
}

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
