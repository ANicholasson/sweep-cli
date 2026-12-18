//go:build linux

package trash

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTheTrashInfoNamesTheOriginalPath(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "keep me.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "Trash")
	if err := In(home).Move(dir, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("the file is still at %s: %v", src, err)
	}
	text := onlyInfo(t, filepath.Join(home, "info"))
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "[Trash Info]\n") || !strings.Contains(text, "Path="+escape(abs)+"\n") {
		t.Fatalf("trash info is %q, want the original path", text)
	}
	if !strings.Contains(text, "Path="+escape(abs)) || !strings.Contains(escape(abs), "%20") {
		t.Fatalf("Path = %q, want the space percent-encoded", escape(abs))
	}
	landed := filepath.Join(home, "files", "keep me.txt")
	if _, err := os.Lstat(landed); err != nil {
		t.Fatalf("the file is not in the trash: %v", err)
	}
	if err := In(home).Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Errorf("restored %q, want the original bytes", got)
	}
}

func TestARelativeDataHomeIsIgnored(t *testing.T) {
	home := t.TempDir()
	work := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "relative/data")
	t.Chdir(work)
	src := filepath.Join(home, "keep me.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Move(home, src); err != nil {
		t.Fatal(err)
	}
	landed := filepath.Join(home, ".local", "share", "Trash", "files", "keep me.txt")
	got, err := os.ReadFile(landed)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Fatalf("trashed %q", got)
	}
	if _, err := os.Lstat(filepath.Join(work, "relative")); !os.IsNotExist(err) {
		t.Fatalf("a relative XDG_DATA_HOME was used: %v", err)
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	text := onlyInfo(t, filepath.Join(home, ".local", "share", "Trash", "info"))
	if !strings.Contains(text, "Path="+escape(abs)+"\n") {
		t.Fatalf("info is %q, want the absolute path", text)
	}
}

func TestAnAbsoluteDataHomeIsTheHomeTrash(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	data := filepath.Join(root, "data")
	if err := os.Mkdir(data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_DATA_HOME", data)
	src := filepath.Join(root, "keep me.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Move(root, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(data, "Trash", "files", "keep me.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Fatalf("trashed %q", got)
	}
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	text := onlyInfo(t, filepath.Join(data, "Trash", "info"))
	if !strings.Contains(text, "Path="+escape(abs)+"\n") {
		t.Fatalf("info is %q, want the absolute path", text)
	}
}

func TestASymlinkInsideACandidateStillMoves(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("keep.txt", filepath.Join(src, "alias")); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "Trash")
	if err := In(home).Move(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(home, "files", "node_modules", "keep.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Fatalf("trashed %q", got)
	}
	target, err := os.Readlink(filepath.Join(home, "files", "node_modules", "alias"))
	if err != nil {
		t.Fatal(err)
	}
	if target != "keep.txt" {
		t.Fatalf("link target %q", target)
	}
}
