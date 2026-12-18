//go:build windows

package git

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// fileTimes is the modification time and the creation time git records for
// path. Git for Windows stores LastWriteTime as mtime and CreationTime as
// ctime. A same-size edit is racy only when the index entry holds these.
func fileTimes(t *testing.T, path string) (mtime, ctime time.Time) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok || data == nil {
		t.Fatal("windows file times are missing")
	}
	return time.Unix(0, data.LastWriteTime.Nanoseconds()), time.Unix(0, data.CreationTime.Nanoseconds())
}
