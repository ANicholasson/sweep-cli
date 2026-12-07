//go:build linux || darwin

package trash

import (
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
