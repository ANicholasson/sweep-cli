//go:build unix

package git

import (
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fileTimes is the modification time and the change time git records for
// path. A same-size edit is racy only when the index entry holds these.
func fileTimes(t *testing.T, path string) (mtime, ctime time.Time) {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		t.Fatal(err)
	}
	return time.Unix(st.Mtim.Sec, st.Mtim.Nsec), time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
}
