//go:build linux || darwin || windows

package trash

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRenameAsideOfTheRootKeepsTheDirectoryMode(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cache, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := directoryMode(t, cache)

	held, err := In(filepath.Join(dir, "Trash")).RenameAside(cache, cache)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(held, cache+string(filepath.Separator)) {
		t.Fatalf("renamed to %s, which is outside %s", held, cache)
	}
	if got := directoryMode(t, held); got != before {
		t.Errorf("renamed directory mode is %#o, stat reported %#o", got, before)
	}
	if got := directoryMode(t, cache); got != before {
		t.Errorf("shell mode is %#o, stat reported %#o", got, before)
	}
	got, err := os.ReadFile(filepath.Join(held, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("the renamed tree is %q, %v", got, err)
	}
}

func directoryMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
}

func TestRenameAsideOfAReadOnlyRootKeepsThatAttribute(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("owner write is cleared by the read-only attribute, which this operating system does not use")
	}
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cache, 0o555); err != nil {
		t.Fatal(err)
	}
	before := directoryMode(t, cache)
	if before&0o200 != 0 {
		t.Fatal("stat still reports owner write")
	}

	held, err := In(filepath.Join(dir, "Trash")).RenameAside(cache, cache)
	if err != nil {
		t.Fatal(err)
	}
	if got := directoryMode(t, held); got != before {
		t.Errorf("renamed directory mode is %#o, stat reported %#o", got, before)
	}
	got, err := os.ReadFile(filepath.Join(held, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("the renamed tree is %q, %v", got, err)
	}
}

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

func TestRenameAsideOfALinkedRootDoesNotCreateInTheTarget(t *testing.T) {
	// The binary cannot show this. The Root has to become a Link during
	// the Git check, after it was reached and before the rename, inside
	// one run.
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(dir, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(cache, filepath.Join(dir, "cache.real")); err != nil {
		t.Fatal(err)
	}
	linkDir(t, outside, cache)

	if _, err := In(filepath.Join(dir, "Trash")).RenameAside(cache, cache); err == nil {
		t.Fatal("renamed through a Link")
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("the Link target holds %s", entries[0].Name())
	}
}

func TestReleaseLeavesAnEmptyDirectoryCreatedAtTheOriginalPath(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id := fileID(t, src)
	bin := In(filepath.Join(dir, "Trash"))
	held, err := bin.RenameAside(dir, src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := bin.Release(dir, src, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); err != nil {
		t.Fatalf("the directory created at the original path is gone: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(held, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("the renamed tree is %q, %v", got, err)
	}
}

func TestReleaseDoesNotRemoveThroughALink(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "node_modules")
	linkDir(t, outside, link)
	id := fileID(t, outside)

	if err := In(filepath.Join(dir, "Trash")).Release(dir, link, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(outside); err != nil {
		t.Fatalf("the Link target is gone: %v", err)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("the Link is gone: %v", err)
	}
}

func TestReleaseRemovesTheEmptyShellOfTheSameDirectory(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id := fileID(t, cache)
	bin := In(filepath.Join(dir, "Trash"))
	held, err := bin.RenameAside(cache, cache)
	if err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(dir, "kept")
	if err := bin.MoveBack(cache, held, kept); err != nil {
		t.Fatal(err)
	}
	if err := bin.Release(cache, cache, id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(cache); !os.IsNotExist(err) {
		t.Fatalf("the empty shell stayed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(kept, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Errorf("the tree is %q, %v", got, err)
	}
}

func TestRestoreInsidePutsAMovedChildBackWhenALaterMoveFails(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(cache, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := In(filepath.Join(dir, "Trash"))
	held, err := bin.RenameAside(cache, cache)
	if err != nil {
		t.Fatal(err)
	}
	listed, err := os.ReadDir(held)
	if err != nil || len(listed) < 2 {
		t.Fatalf("the renamed tree is %v, %v", listed, err)
	}
	blocked := listed[len(listed)-1].Name()
	if err := os.WriteFile(filepath.Join(cache, blocked), []byte("block"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := bin.MoveBack(cache, held, cache); err == nil {
		t.Fatal("MoveBack replaced a name")
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		got, err := os.ReadFile(filepath.Join(held, name))
		if err != nil || string(got) != name {
			t.Errorf("the renamed tree holds %s as %q, %v", name, got, err)
		}
	}
	got, err := os.ReadFile(filepath.Join(cache, blocked))
	if err != nil || string(got) != "block" {
		t.Errorf("the blocking name is %q, %v", got, err)
	}
}

func linkDir(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err == nil {
		return
	}
	if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	out, jerr := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if jerr != nil {
		t.Fatalf("mklink /J: %v: %s", jerr, out)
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
