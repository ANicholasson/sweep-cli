//go:build linux || darwin

package trash

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"golang.org/x/sys/unix"
)

func fileID(t *testing.T, path string) scan.FileID {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Lstat(path, &st); err != nil {
		t.Fatal(err)
	}
	return scan.FileID{Volume: uint64(st.Dev), File: uint64(st.Ino)}
}

func TestReleaseRemovesTheShellWhenALinkIsAboveTheParent(t *testing.T) {
	base := t.TempDir()
	hidden := filepath.Join(base, "hidden")
	if err := os.MkdirAll(filepath.Join(hidden, "nest", "cache"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(hidden, filepath.Join(base, "via")); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(base, "via", "nest", "cache")
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id := fileID(t, cache)
	bin := In(filepath.Join(base, "Trash"))
	held, err := bin.RenameAside(cache, cache)
	if err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(base, "via", "nest", "kept")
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
