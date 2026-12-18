//go:build linux

package trash

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

func TestALinkOnTheWayIsNotListed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions, so a mode of 0 cannot show that the outside tree was listed")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	outside := filepath.Join(dir, "outside", "node_modules")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "precious.txt")
	if err := os.WriteFile(secret, []byte("precious\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outside, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o755) })
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "app")); err != nil {
		t.Fatal(err)
	}
	err := In(filepath.Join(dir, "Trash")).Move(root, filepath.Join(root, "app", "node_modules"))
	if errors.Is(err, syscall.EACCES) || errors.Is(err, errHoldsMount) {
		t.Fatalf("Move = %v, the walk listed a tree outside the Root", err)
	}
	// O_NOFOLLOW|O_DIRECTORY on a Link is ENOTDIR or ELOOP. Either one
	// stopped on the Link. Following it would list the outside tree.
	if !errors.Is(err, syscall.ELOOP) && !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("Move = %v, want the Link refused", err)
	}
	if err := os.Chmod(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(secret)
	if err != nil || string(got) != "precious\n" {
		t.Fatalf("outside bytes %q, %v", got, err)
	}
}

func TestRootSlashDoesNotFollowALinkOnTheWay(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions, so a mode of 0 cannot show that the outside tree was listed")
	}
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside", "node_modules")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "precious.txt")
	if err := os.WriteFile(secret, []byte("precious\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(outside, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(outside, 0o755) })
	projects := filepath.Join(dir, "projects")
	if err := os.Mkdir(projects, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(projects, "app")); err != nil {
		t.Fatal(err)
	}
	err := In(filepath.Join(dir, "Trash")).Move(string(filepath.Separator), filepath.Join(projects, "app", "node_modules"))
	if errors.Is(err, syscall.EACCES) || errors.Is(err, errHoldsMount) {
		t.Fatalf("Move = %v, the walk listed a tree outside the Root", err)
	}
	if !errors.Is(err, syscall.ELOOP) && !errors.Is(err, syscall.ENOTDIR) {
		t.Fatalf("Move = %v, want the Link refused", err)
	}
	if err := os.Chmod(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(secret)
	if err != nil || string(got) != "precious\n" {
		t.Fatalf("outside bytes %q, %v", got, err)
	}
}

func TestAFileDataHomeLeavesASameFileSystemCandidate(t *testing.T) {
	root := t.TempDir()
	data := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(data, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("XDG_DATA_HOME", data)
	src := filepath.Join(root, "keep.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Move(root, src); err == nil {
		t.Fatal("Move used another trash")
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("candidate bytes %q, %v", got, err)
	}
}
