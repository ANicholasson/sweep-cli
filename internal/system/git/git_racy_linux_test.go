//go:build linux

package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestARacySameSizeEditIsNotReclaimable(t *testing.T) {
	repo, kept := oneWorktree(t)
	src := filepath.Join(kept, "src.txt")
	if err := os.WriteFile(src, []byte("SRC\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mtime, ctime := fileTimes(t, src)
	index := gitPath(t, kept, "index")
	if err := matchCachedStat(index, "src.txt", mtime, ctime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(index, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	before := stamp(t, repo)
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a same-size edit that matches the cached stat is reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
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
