//go:build linux

package git

import (
	"crypto/sha1"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestARacySameSizeEditIsNotReclaimable(t *testing.T) {
	repo, kept := oneWorktree(t)
	src := filepath.Join(kept, "src.txt")
	if err := os.WriteFile(src, []byte("SRC\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	st := info.Sys().(*syscall.Stat_t)
	mtime := time.Unix(st.Mtim.Sec, st.Mtim.Nsec)
	ctime := time.Unix(st.Ctim.Sec, st.Ctim.Nsec)
	index := gitPath(t, kept, "index")
	if err := matchCachedStat(index, "src.txt", mtime, ctime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(index, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	// The copy is written when the read runs. Waiting moves that write
	// past the cached time, which is when a fresh copy would hide the edit.
	time.Sleep(2 * time.Second)
	before := stamp(t, repo)
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a same-size edit that matches the cached stat is reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

// matchCachedStat records the file's times in the index entry and leaves
// the blob id alone, so the stat matches and the content does not.
func matchCachedStat(index, name string, mtime, ctime time.Time) error {
	data, err := os.ReadFile(index)
	if err != nil {
		return err
	}
	if len(data) < 12 || string(data[:4]) != "DIRC" {
		return os.ErrInvalid
	}
	n := binary.BigEndian.Uint32(data[8:12])
	off := 12
	for range n {
		if off+62 > len(data) {
			return os.ErrInvalid
		}
		flags := binary.BigEndian.Uint16(data[off+60 : off+62])
		nameAt := off + 62
		if flags&0x4000 != 0 {
			nameAt += 2
		}
		namelen := int(flags & 0x0fff)
		if nameAt+namelen > len(data) {
			return os.ErrInvalid
		}
		if string(data[nameAt:nameAt+namelen]) == name {
			putTime(data[off:], ctime)
			putTime(data[off+8:], mtime)
			sum := sha1.Sum(data[:len(data)-20])
			copy(data[len(data)-20:], sum[:])
			return os.WriteFile(index, data, 0o644)
		}
		raw := (nameAt - off) + namelen + 1
		off += raw + (8-raw%8)%8
	}
	return os.ErrNotExist
}

func gitPath(t *testing.T, dir, name string) string {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-path", name)
	cmd.Env = append([]string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
	}, withoutGit(os.Environ())...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func putTime(b []byte, when time.Time) {
	binary.BigEndian.PutUint32(b, uint32(when.Unix()))
	nsec := when.Nanosecond()
	if nsec < 0 {
		nsec = 0
	}
	binary.BigEndian.PutUint32(b[4:], uint32(nsec))
}
