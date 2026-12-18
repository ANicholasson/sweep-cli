//go:build linux

package trash

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// TestASecondFileSystemHasItsOwnTrash is skipped, with the reason, when this
// process cannot mount a second file system. It does not ask for more rights.
func TestASecondFileSystemHasItsOwnTrash(t *testing.T) {
	if !secondFileSystem(t) {
		return
	}
	home := t.TempDir()
	data := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)

	t.Run("sticky directory", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		shared := filepath.Join(top, ".Trash")
		if err := os.Mkdir(shared, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(shared, os.ModeSticky|0o777); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(shared)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode()&os.ModeSticky == 0 {
			t.Fatalf("shared trash mode %v", info.Mode())
		}
		uidDir := filepath.Join(shared, strconv.Itoa(os.Getuid()))
		if _, err := os.Lstat(uidDir); !os.IsNotExist(err) {
			t.Fatalf("user trash already exists: %v", err)
		}
		m := openMover(t)
		held, err := m.RenameAside(root, candidate)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.MoveAs(root, held, candidate); err != nil {
			t.Fatal(err)
		}
		assertMoved(t, candidate, uidDir)
		assertRelativeInfo(t, uidDir, "my proj/node_modules")
		assertNotInDataTrash(t, data)
		if err := m.Restore(root, candidate); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(candidate, "pkg", "keep.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "keep\n" {
			t.Fatalf("restored %q", got)
		}
	})

	t.Run("missing shared trash", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		if _, err := os.Lstat(fallback); !os.IsNotExist(err) {
			t.Fatalf("fallback already exists: %v", err)
		}
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(top, ".Trash")); !os.IsNotExist(err) {
			t.Fatalf("the shared trash was created: %v", err)
		}
		assertMoved(t, candidate, fallback)
		assertRelativeInfo(t, fallback, "my proj/node_modules")
		assertNotInDataTrash(t, data)
	})

	t.Run("shared trash is a link", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		elsewhere := filepath.Join(t.TempDir(), "elsewhere")
		if err := os.Mkdir(elsewhere, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(elsewhere, os.ModeSticky|0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(elsewhere, filepath.Join(top, ".Trash")); err != nil {
			t.Fatal(err)
		}
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, fallback)
		assertRelativeInfo(t, fallback, "my proj/node_modules")
		if _, err := os.Lstat(filepath.Join(elsewhere, strconv.Itoa(os.Getuid()))); !os.IsNotExist(err) {
			t.Fatalf("the Link was used as the trash: %v", err)
		}
	})

	t.Run("shared trash without the sticky bit", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		shared := filepath.Join(top, ".Trash")
		if err := os.Mkdir(shared, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(shared, strconv.Itoa(os.Getuid()))); !os.IsNotExist(err) {
			t.Fatalf("a directory without the sticky bit was used: %v", err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, fallback)
		assertRelativeInfo(t, fallback, "my proj/node_modules")
	})

	t.Run("user directory is occupied", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		prepareSticky(t, top)
		uidPath := filepath.Join(top, ".Trash", strconv.Itoa(os.Getuid()))
		if err := os.WriteFile(uidPath, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(uidPath)
		if err != nil || string(got) != "x" {
			t.Fatalf("the occupied name was replaced: %q, %v", got, err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, fallback)
	})

	t.Run("neither directory", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		if err := unix.Mount("", top, "", unix.MS_REMOUNT|unix.MS_RDONLY, ""); err != nil {
			t.Fatal(err)
		}
		err := openMover(t).Move(root, candidate)
		if err == nil || !strings.Contains(err.Error(), "this file system has no trash") || !strings.Contains(err.Error(), "--delete") {
			t.Fatalf("Move = %v", err)
		}
		got, rerr := os.ReadFile(filepath.Join(candidate, "pkg", "keep.txt"))
		if rerr != nil || string(got) != "keep\n" {
			t.Fatalf("candidate bytes %q, %v", got, rerr)
		}
		assertNotInDataTrash(t, data)
		if _, statErr := os.Lstat(filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))); !os.IsNotExist(statErr) {
			t.Fatalf("a trash directory was created: %v", statErr)
		}
	})

	t.Run("mount point inside", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		mountPoint := filepath.Join(candidate, "mnt")
		if err := os.Mkdir(mountPoint, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside")
		if err := os.Mkdir(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(outside, "precious.txt")
		if err := os.WriteFile(secret, []byte("precious\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount(outside, mountPoint, "", unix.MS_BIND, ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Unmount(mountPoint, unix.MNT_DETACH) })
		prepareSticky(t, top)
		err := openMover(t).Move(root, candidate)
		if err == nil || !strings.Contains(err.Error(), "mount point") {
			t.Fatalf("Move = %v", err)
		}
		got, rerr := os.ReadFile(secret)
		if rerr != nil || string(got) != "precious\n" {
			t.Fatalf("mounted bytes %q, %v", got, rerr)
		}
		got, rerr = os.ReadFile(filepath.Join(candidate, "pkg", "keep.txt"))
		if rerr != nil || string(got) != "keep\n" {
			t.Fatalf("candidate bytes %q, %v", got, rerr)
		}
		if _, statErr := os.Lstat(mountPoint); statErr != nil {
			t.Fatal(statErr)
		}
		assertNotInDataTrash(t, data)
		uidDir := filepath.Join(top, ".Trash", strconv.Itoa(os.Getuid()), "files", "node_modules")
		if _, statErr := os.Lstat(uidDir); !os.IsNotExist(statErr) {
			t.Fatalf("the mount went to the trash: %v", statErr)
		}
	})

	t.Run("bind mount on the same file system", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		outside := filepath.Join(top, "elsewhere")
		if err := os.Mkdir(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(outside, "precious.txt")
		if err := os.WriteFile(secret, []byte("precious\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		var parent, source unix.Stat_t
		if err := unix.Stat(candidate, &parent); err != nil {
			t.Fatal(err)
		}
		if err := unix.Stat(outside, &source); err != nil {
			t.Fatal(err)
		}
		if parent.Dev != source.Dev {
			t.Fatalf("source device %d, candidate device %d", source.Dev, parent.Dev)
		}
		mountPoint := filepath.Join(candidate, "mnt")
		if err := os.Mkdir(mountPoint, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount(outside, mountPoint, "", unix.MS_BIND, ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Unmount(mountPoint, unix.MNT_DETACH) })
		prepareSticky(t, top)
		err := openMover(t).Move(root, candidate)
		if err == nil || !strings.Contains(err.Error(), "mount point") {
			t.Fatalf("Move = %v", err)
		}
		got, rerr := os.ReadFile(secret)
		if rerr != nil || string(got) != "precious\n" {
			t.Fatalf("mounted bytes %q, %v", got, rerr)
		}
		if _, statErr := os.Lstat(candidate); statErr != nil {
			t.Fatal(statErr)
		}
	})

	t.Run("link above the root", func(t *testing.T) {
		base := t.TempDir()
		real := mountTmpfsAt(t, filepath.Join(base, "real"))
		requireOtherDevice(t, data, real)
		_, candidate := makeCandidate(t, real)
		if err := os.Symlink(real, filepath.Join(base, "link")); err != nil {
			t.Fatal(err)
		}
		prepareSticky(t, real)
		spelledRoot := filepath.Join(base, "link", "my proj")
		spelled := filepath.Join(spelledRoot, "node_modules")
		if err := openMover(t).Move(spelledRoot, spelled); err != nil {
			t.Fatal(err)
		}
		uidDir := filepath.Join(real, ".Trash", strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, uidDir)
		assertRelativeInfo(t, uidDir, "my proj/node_modules")
		if _, err := os.Lstat(filepath.Join(real, "my proj", ".Trash-"+strconv.Itoa(os.Getuid()))); !os.IsNotExist(err) {
			t.Fatalf("the trash is under the Link: %v", err)
		}
	})

	t.Run("link on the way is not listed", func(t *testing.T) {
		top := mountTmpfs(t)
		root := filepath.Join(t.TempDir(), "root")
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(top, "outside")
		mountPoint := filepath.Join(outside, "node_modules", "mnt")
		if err := os.MkdirAll(mountPoint, 0o755); err != nil {
			t.Fatal(err)
		}
		secretDir := filepath.Join(t.TempDir(), "secret")
		if err := os.Mkdir(secretDir, 0o755); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(secretDir, "precious.txt")
		if err := os.WriteFile(secret, []byte("precious\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount(secretDir, mountPoint, "", unix.MS_BIND, ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Unmount(mountPoint, unix.MNT_DETACH) })
		if err := os.Symlink(outside, filepath.Join(root, "app")); err != nil {
			t.Fatal(err)
		}
		err := openMover(t).Move(root, filepath.Join(root, "app", "node_modules"))
		if err == nil || errors.Is(err, errHoldsMount) {
			t.Fatalf("Move = %v, the walk listed a tree outside the Root", err)
		}
		if !errors.Is(err, syscall.ELOOP) && !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("Move = %v, want the Link refused", err)
		}
		got, rerr := os.ReadFile(secret)
		if rerr != nil || string(got) != "precious\n" {
			t.Fatalf("mounted bytes %q, %v", got, rerr)
		}
		if _, statErr := os.Lstat(mountPoint); statErr != nil {
			t.Fatal(statErr)
		}
	})

	t.Run("symlink data home", func(t *testing.T) {
		top := mountTmpfs(t)
		real := filepath.Join(top, "real-data")
		if err := os.Mkdir(real, 0o755); err != nil {
			t.Fatal(err)
		}
		linkHome := filepath.Join(t.TempDir(), "data-link")
		if err := os.Symlink(real, linkHome); err != nil {
			t.Fatal(err)
		}
		var linkInfo, realInfo unix.Stat_t
		if err := unix.Lstat(linkHome, &linkInfo); err != nil {
			t.Fatal(err)
		}
		if err := unix.Stat(real, &realInfo); err != nil {
			t.Fatal(err)
		}
		if linkInfo.Dev == realInfo.Dev {
			t.Fatal("the Link and its target share a device")
		}
		t.Setenv("HOME", t.TempDir())
		t.Setenv("XDG_DATA_HOME", linkHome)
		root, candidate := makeCandidate(t, top)
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		assertMoved(t, candidate, filepath.Join(real, "Trash"))
		abs, err := filepath.Abs(candidate)
		if err != nil {
			t.Fatal(err)
		}
		text := onlyInfo(t, filepath.Join(real, "Trash", "info"))
		if !strings.Contains(text, "Path="+escape(abs)+"\n") {
			t.Fatalf("info is %q, want the absolute path", text)
		}
		if _, statErr := os.Lstat(filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))); !os.IsNotExist(statErr) {
			t.Fatalf("the file system trash was used: %v", statErr)
		}
	})

	t.Run("candidate link stays on its own device", func(t *testing.T) {
		top := mountTmpfs(t)
		target := filepath.Join(top, "keep.txt")
		if err := os.WriteFile(target, []byte("keep\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		proj := filepath.Join(t.TempDir(), "proj")
		if err := os.Mkdir(proj, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(proj, "keep.txt")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		var linkInfo, targetInfo unix.Stat_t
		if err := unix.Lstat(link, &linkInfo); err != nil {
			t.Fatal(err)
		}
		if err := unix.Stat(target, &targetInfo); err != nil {
			t.Fatal(err)
		}
		if linkInfo.Dev == targetInfo.Dev {
			t.Fatal("the Link and its target share a device")
		}
		if err := openMover(t).Move(proj, link); err != nil {
			t.Fatal(err)
		}
		got, err := os.Readlink(filepath.Join(data, "Trash", "files", "keep.txt"))
		if err != nil {
			t.Fatal(err)
		}
		if got != target {
			t.Fatalf("trashed link target %s, want %s", got, target)
		}
		body, err := os.ReadFile(target)
		if err != nil || string(body) != "keep\n" {
			t.Fatalf("target bytes %q, %v", body, err)
		}
		if _, statErr := os.Lstat(link); !os.IsNotExist(statErr) {
			t.Fatalf("the Link is still at %s: %v", link, statErr)
		}
	})

	t.Run("unresolvable home trash", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		blocked := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(blocked, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_DATA_HOME", blocked)
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		trash := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, trash)
		assertRelativeInfo(t, trash, "my proj/node_modules")
	})

	t.Run("home trash is a symlink loop", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		loop := filepath.Join(t.TempDir(), "loop")
		if err := os.Symlink(loop, loop); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_DATA_HOME", loop)
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		trash := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, trash)
		assertRelativeInfo(t, trash, "my proj/node_modules")
	})

	t.Run("root slash does not follow a link", func(t *testing.T) {
		top := mountTmpfs(t)
		root := filepath.Join(t.TempDir(), "projects")
		if err := os.MkdirAll(root, 0o755); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(top, "outside")
		mountPoint := filepath.Join(outside, "node_modules", "mnt")
		if err := os.MkdirAll(mountPoint, 0o755); err != nil {
			t.Fatal(err)
		}
		secretDir := filepath.Join(t.TempDir(), "secret")
		if err := os.Mkdir(secretDir, 0o755); err != nil {
			t.Fatal(err)
		}
		secret := filepath.Join(secretDir, "precious.txt")
		if err := os.WriteFile(secret, []byte("precious\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount(secretDir, mountPoint, "", unix.MS_BIND, ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Unmount(mountPoint, unix.MNT_DETACH) })
		if err := os.Symlink(outside, filepath.Join(root, "app")); err != nil {
			t.Fatal(err)
		}
		err := openMover(t).Move(string(filepath.Separator), filepath.Join(root, "app", "node_modules"))
		if err == nil || errors.Is(err, errHoldsMount) {
			t.Fatalf("Move = %v, the walk listed a tree outside the Root", err)
		}
		if !errors.Is(err, syscall.ELOOP) && !errors.Is(err, syscall.ENOTDIR) {
			t.Fatalf("Move = %v, want the Link refused", err)
		}
		got, rerr := os.ReadFile(secret)
		if rerr != nil || string(got) != "precious\n" {
			t.Fatalf("mounted bytes %q, %v", got, rerr)
		}
	})

	t.Run("user directory is a link", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		prepareSticky(t, top)
		outside := filepath.Join(t.TempDir(), "outside")
		if err := os.Mkdir(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		uidPath := filepath.Join(top, ".Trash", strconv.Itoa(os.Getuid()))
		if err := os.Symlink(outside, uidPath); err != nil {
			t.Fatal(err)
		}
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, fallback)
		if _, err := os.Lstat(filepath.Join(outside, "node_modules")); !os.IsNotExist(err) {
			t.Fatalf("the Link was written through: %v", err)
		}
		if target, err := os.Readlink(uidPath); err != nil || target != outside {
			t.Fatalf("uid link = %s, %v", target, err)
		}
	})

	t.Run("user directory cannot be created", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		shared := filepath.Join(top, ".Trash")
		if err := os.Mkdir(shared, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount("tmpfs", shared, "tmpfs", 0, ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Unmount(shared, unix.MNT_DETACH) })
		if err := os.Chmod(shared, os.ModeSticky|0o777); err != nil {
			t.Fatal(err)
		}
		info, err := os.Lstat(shared)
		if err != nil || info.Mode()&os.ModeSticky == 0 {
			t.Fatalf("shared trash mode %v, %v", info.Mode(), err)
		}
		if err := unix.Mount("", shared, "", unix.MS_REMOUNT|unix.MS_RDONLY, ""); err != nil {
			t.Fatal(err)
		}
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, fallback)
	})

	t.Run("root through a link is the top directory", func(t *testing.T) {
		base := t.TempDir()
		real := mountTmpfsAt(t, filepath.Join(base, "real"))
		requireOtherDevice(t, data, real)
		if err := os.Symlink(filepath.Dir(real), filepath.Join(base, "alias")); err != nil {
			t.Fatal(err)
		}
		top := filepath.Join(base, "alias", filepath.Base(real))
		keep := filepath.Join(top, "keep.txt")
		if err := os.WriteFile(keep, []byte("keep\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m := openMover(t)
		held, err := m.RenameAside(top, top)
		if err != nil {
			t.Fatal(err)
		}
		err = m.MoveAs(top, held, top)
		if err == nil || !strings.Contains(err.Error(), "this file system has no trash") || !strings.Contains(err.Error(), "--delete") {
			t.Fatalf("MoveAs = %v", err)
		}
		uid := strconv.Itoa(os.Getuid())
		if _, statErr := os.Lstat(filepath.Join(real, ".Trash-"+uid)); !os.IsNotExist(statErr) {
			t.Fatalf("a trash was created inside the Candidate: %v", statErr)
		}
		if err := m.MoveBack(top, held, top); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(keep)
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("restored bytes %q, %v", got, err)
		}
	})

	t.Run("a link is not the directory it points at", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		keep := filepath.Join(top, "keep.txt")
		if err := os.WriteFile(keep, []byte("keep\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(top, "link")
		if err := os.Symlink(top, link); err != nil {
			t.Fatal(err)
		}
		m := openMover(t)
		if err := m.Move(string(filepath.Separator), link); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(keep)
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("the directory the Link points at changed: %q, %v", got, err)
		}
		if _, err := os.Lstat(link); !os.IsNotExist(err) {
			t.Fatalf("the Link is still in place: %v", err)
		}
		trashed := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()), "files", "link")
		target, err := os.Readlink(trashed)
		if err != nil || target != top {
			t.Fatalf("trashed link target %s, %v", target, err)
		}
	})

	t.Run("restore does not create a trash", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		if err := openMover(t).Restore(root, candidate); err == nil {
			t.Fatal("Restore found a file that was not moved")
		}
		uid := strconv.Itoa(os.Getuid())
		if _, err := os.Lstat(filepath.Join(top, ".Trash-"+uid)); !os.IsNotExist(err) {
			t.Fatalf("restore created a trash: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(top, ".Trash")); !os.IsNotExist(err) {
			t.Fatalf("restore created a shared trash: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(candidate, "pkg", "keep.txt"))
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("candidate bytes %q, %v", got, err)
		}
	})

	t.Run("restore uses the fallback when the shared directory cannot be created", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		shared := filepath.Join(top, ".Trash")
		if err := os.Mkdir(shared, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount("tmpfs", shared, "tmpfs", 0, ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = unix.Unmount(shared, unix.MNT_DETACH) })
		if err := os.Chmod(shared, os.ModeSticky|0o777); err != nil {
			t.Fatal(err)
		}
		if err := unix.Mount("", shared, "", unix.MS_REMOUNT|unix.MS_RDONLY, ""); err != nil {
			t.Fatal(err)
		}
		m := openMover(t)
		if err := m.Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		got, err := os.ReadFile(filepath.Join(fallback, "files", "node_modules", "pkg", "keep.txt"))
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("move did not use the fallback: %q, %v", got, err)
		}
		if _, err := os.Lstat(filepath.Join(shared, strconv.Itoa(os.Getuid()))); !os.IsNotExist(err) {
			t.Fatalf("the shared user directory was created: %v", err)
		}
		if err := m.Restore(root, candidate); err != nil {
			t.Fatal(err)
		}
		got, err = os.ReadFile(filepath.Join(candidate, "pkg", "keep.txt"))
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("restored bytes %q, %v", got, err)
		}
	})

	t.Run("restore does not revive an older fallback", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		prepareSticky(t, top)
		m := openMover(t)
		if err := m.Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		plantTrash(t, fallback, "my proj/node_modules", []byte("old\n"))
		uidDir := filepath.Join(top, ".Trash", strconv.Itoa(os.Getuid()))
		if err := os.RemoveAll(uidDir); err != nil {
			t.Fatal(err)
		}
		if err := m.Restore(root, candidate); err == nil {
			t.Fatal("Restore put back an older fallback entry")
		}
		got, err := os.ReadFile(filepath.Join(fallback, "files", "node_modules", "pkg", "keep.txt"))
		if err != nil || string(got) != "old\n" {
			t.Fatalf("fallback bytes %q, %v", got, err)
		}
		if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
			t.Fatalf("the Candidate came back: %v", err)
		}
	})

	t.Run("restore does not follow a fallback link", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		if err := os.RemoveAll(candidate); err != nil {
			t.Fatal(err)
		}
		outside := filepath.Join(t.TempDir(), "outside")
		plantTrash(t, outside, "my proj/node_modules", []byte("other\n"))
		link := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		if err := openMover(t).Restore(root, candidate); err == nil {
			t.Fatal("Restore followed the fallback Link")
		}
		got, err := os.ReadFile(filepath.Join(outside, "files", "node_modules", "pkg", "keep.txt"))
		if err != nil || string(got) != "other\n" {
			t.Fatalf("the other tree changed: %q, %v", got, err)
		}
		if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
			t.Fatalf("the Candidate came back: %v", err)
		}
	})

	t.Run("restore uses the fallback a move used", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		root, candidate := makeCandidate(t, top)
		prepareSticky(t, top)
		uidDir := filepath.Join(top, ".Trash", strconv.Itoa(os.Getuid()))
		if err := os.Mkdir(uidDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(t.TempDir(), filepath.Join(uidDir, "files")); err != nil {
			t.Fatal(err)
		}
		m := openMover(t)
		if err := m.Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		fallback := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
		got, err := os.ReadFile(filepath.Join(fallback, "files", "node_modules", "pkg", "keep.txt"))
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("move did not use the fallback: %q, %v", got, err)
		}
		if err := m.Restore(root, candidate); err != nil {
			t.Fatal(err)
		}
		got, err = os.ReadFile(filepath.Join(candidate, "pkg", "keep.txt"))
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("restored bytes %q, %v", got, err)
		}
	})

	t.Run("root is the top directory", func(t *testing.T) {
		top := mountTmpfs(t)
		requireOtherDevice(t, data, top)
		keep := filepath.Join(top, "keep.txt")
		if err := os.WriteFile(keep, []byte("keep\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		m := openMover(t)
		held, err := m.RenameAside(top, top)
		if err != nil {
			t.Fatal(err)
		}
		err = m.MoveAs(top, held, top)
		if err == nil || !strings.Contains(err.Error(), "this file system has no trash") || !strings.Contains(err.Error(), "--delete") {
			t.Fatalf("MoveAs = %v", err)
		}
		uid := strconv.Itoa(os.Getuid())
		if _, statErr := os.Lstat(filepath.Join(top, ".Trash-"+uid)); !os.IsNotExist(statErr) {
			t.Fatalf("a trash was created inside the Candidate: %v", statErr)
		}
		if _, statErr := os.Lstat(filepath.Join(top, ".Trash")); !os.IsNotExist(statErr) {
			t.Fatalf("a shared trash was created inside the Candidate: %v", statErr)
		}
		if err := m.MoveBack(top, held, top); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(keep)
		if err != nil || string(got) != "keep\n" {
			t.Fatalf("restored bytes %q, %v", got, err)
		}
	})

	t.Run("relative data home", func(t *testing.T) {
		work := t.TempDir()
		t.Chdir(work)
		t.Setenv("XDG_DATA_HOME", "relative/data")
		top := mountTmpfs(t)
		root, candidate := makeCandidate(t, top)
		prepareSticky(t, top)
		if err := openMover(t).Move(root, candidate); err != nil {
			t.Fatal(err)
		}
		uidDir := filepath.Join(top, ".Trash", strconv.Itoa(os.Getuid()))
		assertMoved(t, candidate, uidDir)
		if _, err := os.Lstat(filepath.Join(work, "relative")); !os.IsNotExist(err) {
			t.Fatalf("a relative XDG_DATA_HOME was used: %v", err)
		}
	})
}

func secondFileSystem(t *testing.T) bool {
	t.Helper()
	if os.Getenv("SWEEP_TRASH_MOUNT") == "1" {
		return true
	}
	bin, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("unshare", "--user", "--map-root-user", "--mount", bin, "-test.run=^"+t.Name()+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), "SWEEP_TRASH_MOUNT=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if bytes.Contains(out, []byte("--- FAIL:")) {
			t.Fatalf("second file system: %v\n%s", err, out)
		}
		reason := strings.TrimSpace(string(out))
		if reason == "" {
			reason = err.Error()
		}
		t.Skipf("cannot make a second file system: %s", reason)
	}
	return false
}

func mountTmpfs(t *testing.T) string {
	t.Helper()
	return mountTmpfsAt(t, filepath.Join(t.TempDir(), "vol"))
}

func mountTmpfsAt(t *testing.T, path string) string {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount("tmpfs", path, "tmpfs", 0, ""); err != nil {
		t.Fatalf("tmpfs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(path, unix.MNT_DETACH) })
	return path
}

func requireOtherDevice(t *testing.T, a, b string) {
	t.Helper()
	var sa, sb unix.Stat_t
	if err := unix.Stat(a, &sa); err != nil {
		t.Fatal(err)
	}
	if err := unix.Stat(b, &sb); err != nil {
		t.Fatal(err)
	}
	if sa.Dev == sb.Dev {
		t.Fatalf("device %d is shared by %s and %s", sa.Dev, a, b)
	}
}

func makeCandidate(t *testing.T, top string) (root, candidate string) {
	t.Helper()
	root = filepath.Join(top, "my proj")
	candidate = filepath.Join(root, "node_modules")
	if err := os.MkdirAll(filepath.Join(candidate, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(candidate, "pkg", "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, candidate
}

func prepareSticky(t *testing.T, top string) {
	t.Helper()
	shared := filepath.Join(top, ".Trash")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, os.ModeSticky|0o777); err != nil {
		t.Fatal(err)
	}
}

func openMover(t *testing.T) Mover {
	t.Helper()
	m, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func plantTrash(t *testing.T, trash, rel string, body []byte) {
	t.Helper()
	files := filepath.Join(trash, "files", "node_modules", "pkg")
	if err := os.MkdirAll(files, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(files, "keep.txt"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	info := filepath.Join(trash, "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		t.Fatal(err)
	}
	text := "[Trash Info]\nPath=" + escape(rel) + "\nDeletionDate=2000-01-01T00:00:00\n"
	if err := os.WriteFile(filepath.Join(info, "node_modules.trashinfo"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertMoved(t *testing.T, candidate, trash string) {
	t.Helper()
	if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
		t.Fatalf("the candidate is still at %s: %v", candidate, err)
	}
	got, err := os.ReadFile(filepath.Join(trash, "files", "node_modules", "pkg", "keep.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Fatalf("trashed bytes %q", got)
	}
}

func assertRelativeInfo(t *testing.T, trash, rel string) {
	t.Helper()
	text := onlyInfo(t, filepath.Join(trash, "info"))
	want := "Path=" + escape(rel) + "\n"
	if !strings.Contains(text, "[Trash Info]\n") || !strings.Contains(text, want) {
		t.Fatalf("info is %q, want %s", text, want)
	}
	if strings.Contains(text, "Path=/") {
		t.Fatalf("info records an absolute path: %q", text)
	}
}

func assertNotInDataTrash(t *testing.T, data string) {
	t.Helper()
	landed := filepath.Join(data, "Trash", "files", "node_modules")
	if _, err := os.Lstat(landed); !os.IsNotExist(err) {
		t.Fatalf("the home trash has the candidate: %v", err)
	}
}
