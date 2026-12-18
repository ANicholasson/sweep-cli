//go:build darwin || windows

package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

func TestADifferentCaseIsTracked(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, "Target")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "--", "Target/a")
	git(t, repo, "commit", "-q", "-m", "Track")
	git(t, repo, "read-tree", "HEAD")
	tmp := filepath.Join(repo, "target-tmp")
	movePath(t, dir, tmp)
	renamed := filepath.Join(repo, "target")
	movePath(t, tmp, renamed)
	entries, err := os.ReadDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	var name string
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), "target") && e.Name() != "target-tmp" {
			name = e.Name()
		}
	}
	if name == "" || name == "Target" {
		t.Fatalf("the directory on disk is %q, want a name that differs in case from Target", name)
	}
	indexed := gitText(t, repo, "ls-files")
	if !strings.Contains(indexed, "Target/a") {
		t.Fatalf("the index lists %q, want Target/a", indexed)
	}
	onDisk := filepath.Join(repo, name)
	before := stamp(t, repo)
	if got := (Local{}).State(onDisk); got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

// movePath changes a directory's name on disk and leaves the git index
// alone. Two steps are what makes a case-only change stick.
func movePath(t *testing.T, from, to string) {
	t.Helper()
	name, args := "mv", []string{from, to}
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/c", "move", from, to}
	}
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("move %s to %s: %v\n%s", from, to, err, out)
	}
}

func gitText(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %s: %v", strings.Join(args, " "), err)
	}
	return string(out)
}
