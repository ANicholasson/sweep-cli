package git

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
	"github.com/ANicholasson/sweep-cli/internal/sweeptest"
)

func TestLocalPassesTheGitContract(t *testing.T) {
	sweeptest.GitContract(t, func(t *testing.T, work sweeptest.Work) (safety.Git, string) {
		top := t.TempDir()
		for _, file := range work.Files {
			target := filepath.Join(top, filepath.FromSlash(file))
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(target, []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		var repos []string
		if work.Repo != "" {
			repos = append(repos, work.Repo)
		}
		repos = append(repos, work.Nested...)
		if work.Unreadable {
			for _, relRepo := range repos {
				repo := filepath.Join(top, filepath.FromSlash(relRepo))
				git(t, repo, "init", "-q", "-b", "main")
				if err := os.WriteFile(filepath.Join(repo, ".git", "HEAD"), []byte("garbage\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			return Local{}, top
		}
		for _, relRepo := range repos {
			repo := filepath.Join(top, filepath.FromSlash(relRepo))
			git(t, repo, "init", "-q", "-b", "main")
			added := false
			for _, file := range work.Tracked {
				if innermost(file, repos) != relRepo {
					continue
				}
				rel, err := filepath.Rel(repo, filepath.Join(top, filepath.FromSlash(file)))
				if err != nil {
					t.Fatal(err)
				}
				git(t, repo, "add", "--", rel)
				added = true
			}
			args := []string{"commit", "-q", "-m", "Track"}
			if !added {
				args = append(args, "--allow-empty")
			}
			git(t, repo, args...)
		}
		local := Local{}
		if work.Broken {
			local.Bin = filepath.Join(t.TempDir(), "missing-git")
		}
		return local, top
	})
}

func TestLsFilesLeavesTheRepositoryUntouched(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "--", "keep.txt")
	git(t, repo, "commit", "-q", "-m", "Track")
	// read-tree drops the stat cache commit wrote, which is the index shape
	// a later read is most tempted to refresh.
	git(t, repo, "read-tree", "HEAD")
	before := stamp(t, repo)

	if got := (Local{}).State(repo); got != safety.Tracked {
		t.Fatalf("State = %v, want Tracked", got)
	}

	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func TestANestedRepositoryKeepsTheDirectory(t *testing.T) {
	top := t.TempDir()
	pkg := filepath.Join(top, "app", "node_modules", "pkg")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "keep.js"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, pkg, "init", "-q", "-b", "main")
	git(t, pkg, "add", "--", "keep.js")
	git(t, pkg, "commit", "-q", "-m", "Track")
	git(t, pkg, "read-tree", "HEAD")
	before := stamp(t, pkg)

	got := (Local{}).State(filepath.Join(top, "app", "node_modules"))

	if got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
	if diff := mutation(before, stamp(t, pkg)); diff != "" {
		t.Errorf("the nested repository changed:\n%s", diff)
	}
}

func TestAnOuterRepositoryKeepsTheDirectory(t *testing.T) {
	top := t.TempDir()
	tracked := filepath.Join(top, "outer", "app", "node_modules", "x")
	loose := filepath.Join(top, "outer", "loose", "node_modules")
	if err := os.MkdirAll(tracked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "outer", "app", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(tracked, "a.js")
	if err := os.WriteFile(kept, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outer := filepath.Join(top, "outer")
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "add", "-f", "app")
	git(t, outer, "commit", "-q", "-m", "Track")
	git(t, outer, "read-tree", "HEAD")
	if err := os.WriteFile(filepath.Join(loose, "b.js"), []byte("y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(outer, "app")
	git(t, app, "init", "-q", "-b", "main")
	git(t, filepath.Join(outer, "loose"), "init", "-q", "-b", "main")
	before := stamp(t, outer)

	modules := filepath.Join(app, "node_modules")
	if got := (Local{}).State(modules); got != safety.Tracked {
		t.Errorf("State of the tracked directory = %v, want Tracked", got)
	}
	if got := (Local{}).State(kept); got != safety.Tracked {
		t.Errorf("State of the tracked file = %v, want Tracked", got)
	}
	if got := (Local{}).State(loose); got != safety.Untracked {
		t.Errorf("State of the untracked directory = %v, want Untracked", got)
	}
	if diff := mutation(before, stamp(t, outer)); diff != "" {
		t.Errorf("the outer repository changed:\n%s", diff)
	}
}

func TestASharedWorkTreeDoesNotHideTheOuterRepository(t *testing.T) {
	top := t.TempDir()
	outer := filepath.Join(top, "outer")
	modules := filepath.Join(outer, "app", "node_modules")
	kept := filepath.Join(modules, "x", "a.js")
	if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outer, "app", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "add", "-f", "app")
	git(t, outer, "commit", "-q", "-m", "Track")
	app := filepath.Join(outer, "app")
	git(t, app, "init", "-q", "-b", "main")
	git(t, app, "config", "core.worktree", outer)

	if got := (Local{}).State(modules); got != safety.Tracked {
		t.Errorf("State of the directory = %v, want Tracked", got)
	}
	if got := (Local{}).State(kept); got != safety.Tracked {
		t.Errorf("State of the file = %v, want Tracked", got)
	}
}

func TestAWorkTreeRootDifferentFromTheGitDirectoryIsTracked(t *testing.T) {
	top := t.TempDir()
	place := filepath.Join(top, "gitplace")
	wt := filepath.Join(place, "wt")
	modules := filepath.Join(wt, "app", "node_modules", "x")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "app", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, place, "init", "-q", "-b", "main")
	git(t, place, "config", "core.worktree", wt)
	gitDir := filepath.Join(place, ".git")
	git(t, wt, "--git-dir", gitDir, "add", "-f", "app")
	git(t, wt, "--git-dir", gitDir, "commit", "-q", "-m", "Track")
	git(t, filepath.Join(wt, "app"), "init", "-q", "-b", "main")

	got := (Local{}).State(filepath.Join(wt, "app", "node_modules"))
	if got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
}

func TestDirPrefixesStopAtASymlink(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(app, filepath.Join(root, "link")); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	got, err := dirPrefixes(root, "link/a.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("prefixes through a symlink = %d, want none", len(got))
	}
	got, err = dirPrefixes(root, "app/a.js")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].rel != "app" {
		t.Fatalf("prefixes = %q, want app", relsOf(got))
	}
}

func TestAnUnreadableTrackedPathIsNotAnAnswer(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("only an account that is not root can be refused a directory by its mode")
	}
	root := t.TempDir()
	hidden := filepath.Join(root, "hidden", "node_modules")
	if err := os.MkdirAll(hidden, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hidden, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	visible := filepath.Join(root, "visible")
	if err := os.MkdirAll(visible, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q", "-b", "main")
	git(t, root, "add", "--", "hidden/node_modules/a.js")
	git(t, root, "commit", "-q", "-m", "Track")
	sealed := filepath.Dir(hidden)
	if err := os.Chmod(sealed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sealed, 0o755) })

	_, _, ok := (Local{}).indexNames(root, root, visible, nil)
	if ok {
		t.Fatal("an unreadable tracked path was an answer")
	}
}

func TestTheIndexIsReadAgainAfterItChanges(t *testing.T) {
	root := t.TempDir()
	modules := filepath.Join(root, "real", "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q", "-b", "main")
	if _, in, ok := (Local{}).indexNames(root, root, modules, nil); !ok || in {
		t.Fatalf("before the file is tracked: in = %v, ok = %v", in, ok)
	}
	git(t, root, "add", "--", "real/node_modules/a.js")
	git(t, root, "commit", "-q", "-m", "Track")
	if _, in, ok := (Local{}).indexNames(root, root, modules, nil); !ok || !in {
		t.Fatalf("after the file is tracked: in = %v, ok = %v, want the new name", in, ok)
	}
}

func relsOf(dirs []indexedDir) []string {
	out := make([]string, len(dirs))
	for i, d := range dirs {
		out[i] = d.rel
	}
	return out
}

func TestJunctionTargetsKeepUNCAndVolumePaths(t *testing.T) {
	vol := `\\?\Volume{11111111-2222-3333-4444-555555555555}\repo`
	got := map[string]string{
		`\??\UNC\server\share\dir`: `\\server\share\dir`,
		`\\?\UNC\server\share\dir`: `\\server\share\dir`,
		`\??\C:\repo`:              `C:\repo`,
		`\\?\C:\repo`:              `C:\repo`,
		`\??\Volume{11111111-2222-3333-4444-555555555555}\repo`: vol,
		vol:      vol,
		`subdir`: `subdir`,
	}
	for in, want := range got {
		if out := ntToDOS(in); out != want {
			t.Errorf("ntToDOS(%q) = %q, want %q", in, out, want)
		}
	}
}

func TestAWorkTreeThatDoesNotContainThePathLeavesItUntracked(t *testing.T) {
	top := t.TempDir()
	outer := filepath.Join(top, "outer")
	elsewhere := filepath.Join(top, "elsewhere")
	modules := filepath.Join(outer, "app", "node_modules", "x")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "config", "core.worktree", elsewhere)
	git(t, filepath.Join(outer, "app"), "init", "-q", "-b", "main")

	got := (Local{}).State(filepath.Join(outer, "app", "node_modules"))
	if got != safety.Untracked {
		t.Errorf("State = %v, want Untracked", got)
	}
}

func TestSameTreeFindsASubdirectoryAlias(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app", "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Join(root, "app"), link); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	rels, inside, ok := sameTree(root, filepath.Join(link, "node_modules"))
	if !ok || !inside || !slices.Contains(rels, "app/node_modules") {
		t.Fatalf("rels = %q, inside = %v, ok = %v, want app/node_modules inside the work tree", rels, inside, ok)
	}
}

func TestASymlinkIsNotAnotherNameOfTheDirectory(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(app, link); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	git(t, root, "init", "-q", "-b", "main")
	git(t, root, "add", "--", "link")
	git(t, root, "commit", "-q", "-m", "Track the symlink")
	via := filepath.Join(t.TempDir(), "via")
	if err := os.Symlink(app, via); err != nil {
		t.Fatal(err)
	}
	rels, inside, ok := sameTree(root, via)
	if !ok || !inside || !slices.Contains(rels, "app") || slices.Contains(rels, "link") {
		t.Fatalf("rels = %q, inside = %v, ok = %v, want app and not the symlink", rels, inside, ok)
	}
	hit, ok := (Local{}).anyListed(root, root, rels)
	if !ok || hit {
		t.Fatalf("listed = %v, ok = %v, want the symlink not to mark the directory tracked", hit, ok)
	}
}

func TestABrokenSymlinkDoesNotFailTheSearch(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("missing", filepath.Join(root, "broken")); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	via := filepath.Join(t.TempDir(), "via")
	if err := os.Symlink(app, via); err != nil {
		t.Fatal(err)
	}
	rels, inside, ok := sameTree(root, via)
	if !ok || !inside || !slices.Contains(rels, "app") {
		t.Fatalf("rels = %q, inside = %v, ok = %v, want app despite the broken symlink", rels, inside, ok)
	}
}

func TestALaterNameStillCountsAsTracked(t *testing.T) {
	repo := t.TempDir()
	modules := filepath.Join(repo, "app", "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "--", "app/node_modules/a.js")
	git(t, repo, "commit", "-q", "-m", "Track")
	hit, ok := (Local{}).anyListed(repo, repo, []string{"link/node_modules", "app/node_modules"})
	if !ok || !hit {
		t.Fatalf("listed = %v, ok = %v, want the indexed name to count", hit, ok)
	}
}

func TestAnAliasOfASubdirectoryStaysTracked(t *testing.T) {
	top := t.TempDir()
	real := filepath.Join(top, "real")
	modules := filepath.Join(real, "app", "node_modules", "x")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "app", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, real, "init", "-q", "-b", "main")
	git(t, real, "add", "-f", "app")
	git(t, real, "commit", "-q", "-m", "Track")
	git(t, filepath.Join(real, "app"), "init", "-q", "-b", "main")
	link := filepath.Join(top, "alias")
	if err := os.Symlink(filepath.Join(real, "app"), link); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	got := (Local{}).State(filepath.Join(link, "node_modules"))
	if got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
}

func TestSameTreeFollowsADifferentName(t *testing.T) {
	real := t.TempDir()
	if err := os.MkdirAll(filepath.Join(real, "app", "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(real, link); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	rels, inside, ok := sameTree(real, filepath.Join(link, "app", "node_modules"))
	if !ok || !inside || !slices.Contains(rels, "app/node_modules") {
		t.Fatalf("rels = %q, inside = %v, ok = %v, want app/node_modules inside the work tree", rels, inside, ok)
	}
}

func TestAnAliasOfTheWorkTreeIsTracked(t *testing.T) {
	top := t.TempDir()
	real := filepath.Join(top, "real")
	modules := filepath.Join(real, "app", "node_modules", "x")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(real, "app", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, real, "init", "-q", "-b", "main")
	git(t, real, "add", "-f", "app")
	git(t, real, "commit", "-q", "-m", "Track")
	git(t, filepath.Join(real, "app"), "init", "-q", "-b", "main")
	link := filepath.Join(top, "alias")
	if err := os.Symlink(real, link); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	got := (Local{}).State(filepath.Join(link, "app", "node_modules"))
	if got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
}

func TestRelWithinFoldsCase(t *testing.T) {
	got, ok := relWithin("/repo/Target", "/repo/target/node_modules", true)
	if !ok || got != "node_modules" {
		t.Fatalf("rel = %q ok = %v, want node_modules", got, ok)
	}
	if _, ok := relWithin("/repo/Target", "/repo/other", true); ok {
		t.Fatal("a different directory was inside the work tree")
	}
	if _, ok := relWithin("/repo/Target", "/repo/target/node_modules", false); ok {
		t.Fatal("a case-sensitive comparison folded case")
	}
	got, ok = relWithin("/repo/Target", "/repo/target", true)
	if !ok || got != "." {
		t.Fatalf("rel = %q ok = %v, want .", got, ok)
	}
}

func TestASymlinkedGitDirectoryIsAsked(t *testing.T) {
	top := t.TempDir()
	store := filepath.Join(top, "store", "outer.git")
	modules := filepath.Join(top, "outer", "app", "node_modules")
	kept := filepath.Join(modules, "x", "a.js")
	if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(store, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kept, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "outer", "app", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outer := filepath.Join(top, "outer")
	git(t, outer, "--git-dir", store, "--work-tree", outer, "init", "-q", "-b", "main")
	if err := os.Symlink(store, filepath.Join(outer, ".git")); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	git(t, outer, "add", "-f", "app")
	git(t, outer, "commit", "-q", "-m", "Track")
	git(t, filepath.Join(outer, "app"), "init", "-q", "-b", "main")
	listed, err := exec.Command("git", "-C", outer, "--no-optional-locks", "ls-files").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(listed), "app/node_modules/x/a.js") {
		t.Fatalf("the outer repository lists %q, want the tracked file", listed)
	}

	if got := (Local{}).State(modules); got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
	if got := (Local{}).State(kept); got != safety.Tracked {
		t.Errorf("State of the file = %v, want Tracked", got)
	}
}

func TestASkippedContainingRepositoryStaysUnknown(t *testing.T) {
	top := t.TempDir()
	modules := filepath.Join(top, "outer", "middle", "inner", "node_modules")
	if err := os.MkdirAll(filepath.Join(modules, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(modules, "x", "a.js")
	if err := os.WriteFile(kept, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "outer", "readme"), []byte("o\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outer := filepath.Join(top, "outer")
	middle := filepath.Join(outer, "middle")
	inner := filepath.Join(middle, "inner")
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "add", "--", "readme")
	git(t, outer, "commit", "-q", "-m", "outer")
	git(t, middle, "init", "-q", "-b", "main")
	git(t, middle, "add", "-f", "inner")
	git(t, middle, "commit", "-q", "-m", "middle")
	git(t, inner, "init", "-q", "-b", "main")
	listed, err := exec.Command("git", "-C", middle, "--no-optional-locks", "ls-files").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(listed), "inner/node_modules/x/a.js") {
		t.Fatalf("the containing repository lists %q, want the tracked file", listed)
	}

	t.Run("HEAD is garbage", func(t *testing.T) {
		head := filepath.Join(middle, ".git", "HEAD")
		saved, err := os.ReadFile(head)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(head, []byte("garbage\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.WriteFile(head, saved, 0o644)
		})
		probe := exec.Command("git", "-C", middle, "rev-parse", "--path-format=absolute", "--git-dir")
		out, err := probe.Output()
		if err != nil {
			t.Fatalf("git rev-parse: %v", err)
		}
		gotDir := strings.TrimSpace(string(out))
		wantDir := filepath.Join(outer, ".git")
		gotInfo, err1 := os.Stat(gotDir)
		wantInfo, err2 := os.Stat(wantDir)
		if err1 != nil || err2 != nil || !os.SameFile(gotInfo, wantInfo) {
			t.Fatalf("git answers from %s, want the repository above", gotDir)
		}
		if got := (Local{}).State(modules); got != safety.Unknown {
			t.Errorf("State = %v, want Unknown", got)
		}
	})

	t.Run("the git directory cannot be read", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("only an account that is not root can be refused a directory by its mode")
		}
		gitDir := filepath.Join(middle, ".git")
		if err := os.Chmod(gitDir, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = os.Chmod(gitDir, 0o755)
		})
		if got := (Local{}).State(modules); got != safety.Unknown {
			t.Errorf("State = %v, want Unknown", got)
		}
	})
}

func TestASkippedRepositoryStaysUnknownWhenAnOuterOneTracksThePath(t *testing.T) {
	top := t.TempDir()
	modules := filepath.Join(top, "outer", "app", "node_modules")
	if err := os.MkdirAll(filepath.Join(modules, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "x", "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	outer := filepath.Join(top, "outer")
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "add", "-f", "app")
	git(t, outer, "commit", "-q", "-m", "Track")
	app := filepath.Join(outer, "app")
	git(t, app, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(app, ".git", "HEAD"), []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := stamp(t, outer)

	if got := (Local{}).State(modules); got != safety.Unknown {
		t.Errorf("State = %v, want Unknown", got)
	}
	if diff := mutation(before, stamp(t, outer)); diff != "" {
		t.Errorf("the outer repository changed:\n%s", diff)
	}
}

func TestAFailedGitQuestionIsUnknown(t *testing.T) {
	stub := gitStub(t)
	top := t.TempDir()
	modules := filepath.Join(top, "repo", "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "a.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	beside := filepath.Join(top, "beside", "node_modules")
	if err := os.MkdirAll(beside, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(top, "repo")
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "--", "node_modules/a.js")
	git(t, repo, "commit", "-q", "-m", "Track")
	local := Local{Bin: stub}

	t.Run("rev-parse fails", func(t *testing.T) {
		t.Setenv("SWEEP_FAIL_ARG", "rev-parse")
		if got := local.State(modules); got != safety.Unknown {
			t.Errorf("State = %v, want Unknown", got)
		}
		if got := local.State(beside); got != safety.Outside {
			t.Errorf("State outside a work tree = %v, want Outside", got)
		}
	})

	t.Run("an outer listing fails", func(t *testing.T) {
		nested := filepath.Join(top, "outer", "app", "node_modules", "x")
		if err := os.MkdirAll(nested, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(nested, "a.js"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		outer := filepath.Join(top, "outer")
		git(t, outer, "init", "-q", "-b", "main")
		git(t, outer, "add", "-f", "app")
		git(t, outer, "commit", "-q", "-m", "Track")
		git(t, filepath.Join(outer, "app"), "init", "-q", "-b", "main")
		// The nearest listing is empty. The outer listing is the question
		// that fails. git may name that work tree by another spelling of
		// the same directory.
		t.Setenv("SWEEP_FAIL_DIR", outer)
		got := local.State(filepath.Join(outer, "app", "node_modules"))
		if got != safety.Unknown {
			t.Errorf("State = %v, want Unknown", got)
		}
	})
}

func gitStub(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "stub.go")
	body := `package main

import (
	"os"
	"os/exec"
	"strings"
)

func main() {
	fail := os.Getenv("SWEEP_FAIL_ARG")
	for _, arg := range os.Args[1:] {
		if fail != "" && strings.HasPrefix(arg, fail) {
			os.Stderr.WriteString("fail\n")
			os.Exit(1)
		}
	}
	failDir := os.Getenv("SWEEP_FAIL_DIR")
	if failDir != "" {
		inDir := false
		listing := false
		args := os.Args[1:]
		for i, arg := range args {
			if arg == "-C" && i+1 < len(args) && sameDir(args[i+1], failDir) {
				inDir = true
			}
			if arg == "ls-files" {
				listing = true
			}
		}
		if inDir && listing {
			os.Stderr.WriteString("fail\n")
			os.Exit(1)
		}
	}
	git, err := exec.LookPath("git")
	if err != nil {
		os.Stderr.WriteString(err.Error())
		os.Exit(1)
	}
	cmd := exec.Command(git, os.Args[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	err = cmd.Run()
	if err == nil {
		return
	}
	if exit, ok := err.(*exec.ExitError); ok {
		os.Exit(exit.ExitCode())
	}
	os.Exit(1)
}

func sameDir(a, b string) bool {
	if a == b {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ai, bi)
}
`
	if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module stub\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "stub")
	if runtime.GOOS == "windows" {
		out += ".exe"
	}
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = dir
	if combined, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build stub: %v\n%s", err, combined)
	}
	return out
}

func TestASymlinkAncestorUsesTheGitAboveTheRealPath(t *testing.T) {
	top := t.TempDir()
	real := filepath.Join(top, "real")
	modules := filepath.Join(real, "proj", "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, real, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(real, ".git", "HEAD"), []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	via := filepath.Join(top, "via")
	if err := os.Symlink(filepath.Join(real, "proj"), via); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}

	got := (Local{}).State(filepath.Join(via, "node_modules"))

	if got != safety.Unknown {
		t.Errorf("State = %v, want Unknown", got)
	}
}

func TestASymlinkDoesNotSeeGitAboveTheLink(t *testing.T) {
	top := t.TempDir()
	app := filepath.Join(top, "else", "app", "node_modules")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	decoy := filepath.Join(top, "decoy")
	if err := os.MkdirAll(decoy, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, decoy, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(decoy, ".git", "HEAD"), []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(top, "else"), filepath.Join(decoy, "jump")); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}

	got := (Local{}).State(filepath.Join(decoy, "jump", "app", "node_modules"))

	if got != safety.Outside {
		t.Errorf("State = %v, want Outside", got)
	}
}

func TestAnUnreadableDirectoryDoesNotHideANestedRepository(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("only an account that is not root can be refused a directory by its mode")
	}
	top := t.TempDir()
	pkg := filepath.Join(top, "app", "node_modules", "pkg")
	sealed := filepath.Join(top, "app", "node_modules", "aaa")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(sealed, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "keep.js"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, pkg, "init", "-q", "-b", "main")
	git(t, pkg, "add", "--", "keep.js")
	git(t, pkg, "commit", "-q", "-m", "Track")
	if err := os.Chmod(sealed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(sealed, 0o755) })

	got := (Local{}).State(filepath.Join(top, "app", "node_modules"))

	if got != safety.Tracked {
		t.Errorf("State = %v, want Tracked", got)
	}
}

func TestReclaimableIsReadOnly(t *testing.T) {
	top := t.TempDir()
	repo := filepath.Join(top, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "note.txt"), []byte("note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "note-again.txt"), []byte("note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "src.txt"), []byte("src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "base")
	git(t, repo, "read-tree", "HEAD")
	git(t, repo, "worktree", "add", "-q", "--no-checkout", "-b", "kept", "kept", "HEAD")
	git(t, repo, "worktree", "add", "-q", "-b", "dirty", "dirty", "HEAD")
	git(t, repo, "worktree", "add", "-q", "-b", "loose", "loose", "HEAD")
	git(t, repo, "worktree", "add", "-q", "--detach", "lost", "HEAD")
	git(t, repo, "worktree", "add", "-q", "--detach", "same", "HEAD")
	kept := filepath.Join(repo, "kept")
	note := filepath.Join(kept, "note.txt")
	if err := os.WriteFile(note, []byte("note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(note, filepath.Join(kept, "note-again.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "dirty", "note.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "loose", "extra.txt"), []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lost := filepath.Join(repo, "lost")
	if err := os.WriteFile(filepath.Join(lost, "only.txt"), []byte("only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, lost, "add", "--", "only.txt")
	git(t, lost, "commit", "-q", "-m", "Only here")
	for _, name := range []string{"kept", "dirty", "loose", "lost", "same"} {
		git(t, filepath.Join(repo, name), "read-tree", "HEAD")
	}
	sub := submodule(t, repo)

	before := stamp(t, repo)
	links := worktreeFiles(t, repo)
	local := Local{}
	if !local.Reclaimable(kept) {
		t.Fatal("kept is not reclaimable")
	}
	if local.Reclaimable(repo) {
		t.Fatal("the main worktree is reclaimable")
	}
	if local.Reclaimable(filepath.Join(repo, "dirty")) {
		t.Fatal("a worktree with an uncommitted change is reclaimable")
	}
	if local.Reclaimable(filepath.Join(repo, "loose")) {
		t.Fatal("a worktree with an untracked file is reclaimable")
	}
	if local.Reclaimable(lost) {
		t.Fatal("a worktree whose commits are on no branch or remote is reclaimable")
	}
	if !local.Reclaimable(filepath.Join(repo, "same")) {
		t.Fatal("a detached worktree whose commit is on a branch is not reclaimable")
	}
	if local.Reclaimable(filepath.Join(kept, "no-such")) {
		t.Fatal("a missing path is reclaimable")
	}
	if local.Reclaimable(sub) {
		t.Fatal("a submodule is reclaimable")
	}
	gone := Local{Bin: filepath.Join(t.TempDir(), "missing-git")}
	if gone.Reclaimable(kept) {
		t.Fatal("a missing git reclaimed a worktree")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
	if got := worktreeFiles(t, repo); got != links {
		t.Errorf("a worktree gitdir changed:\n%s", got)
	}
}

func submodule(t *testing.T, repo string) string {
	t.Helper()
	sub := filepath.Join(repo, "vendor", "lib")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	modules := filepath.Join(repo, ".git", "modules", "lib")
	if err := os.MkdirAll(filepath.Dir(modules), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, sub, "init", "-q", "--separate-git-dir", modules, "-b", "main")
	if err := os.WriteFile(filepath.Join(sub, "lib.txt"), []byte("lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, sub, "add", "--", "lib.txt")
	git(t, sub, "commit", "-q", "-m", "lib")
	return sub
}

func worktreeFiles(t *testing.T, repo string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(repo, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != ".git" {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(repo, p)
		if err != nil {
			return err
		}
		b.WriteString(rel)
		b.WriteByte(' ')
		b.Write(data)
		b.WriteByte('\n')
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestALockedWorktreeIsNotReclaimable(t *testing.T) {
	repo, kept := oneWorktree(t)
	if !(Local{}).Reclaimable(kept) {
		t.Fatal("the worktree is not reclaimable before the lock")
	}
	git(t, repo, "worktree", "lock", "--reason", "leave it", "kept")
	before := stamp(t, repo)
	if !(Local{}).Linked(kept) {
		t.Fatal("a locked worktree is not linked")
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a locked worktree is reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
	git(t, repo, "worktree", "unlock", "kept")
	before = stamp(t, repo)
	if !(Local{}).Reclaimable(kept) {
		t.Fatal("an unlocked worktree is not reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func TestALockThatIsALinkIsNotReclaimable(t *testing.T) {
	repo, kept := oneWorktree(t)
	out, err := exec.Command("git", "-C", kept, "rev-parse", "--path-format=absolute", "--git-dir").Output()
	if err != nil {
		t.Fatal(err)
	}
	lock := filepath.Join(strings.TrimSpace(string(out)), "locked")
	if err := os.Symlink("nowhere", lock); err != nil {
		t.Skip("this account cannot make a symlink")
	}
	before := stamp(t, repo)
	if !(Local{}).Linked(kept) {
		t.Fatal("a worktree whose lock is a link is not linked")
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a worktree whose lock is a link is reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func TestASkipWorktreeEditIsNotReclaimable(t *testing.T) {
	repo, kept := oneWorktree(t)
	git(t, kept, "update-index", "--skip-worktree", "src.txt")
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := stamp(t, repo)
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a skip-worktree edit is reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func TestACleanFilterDoesNotRun(t *testing.T) {
	repo, kept := oneWorktree(t)
	if err := os.WriteFile(filepath.Join(kept, ".gitattributes"), []byte("* filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, kept, "add", "--", ".gitattributes")
	git(t, kept, "commit", "-q", "-m", "attrs")
	marker := filepath.Join(t.TempDir(), "filter-ran")
	git(t, repo, "config", "filter.evil.clean", "sh -c 'touch "+marker+"; cat'")
	git(t, kept, "read-tree", "HEAD")
	past := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(kept, "src.txt"), past, past); err != nil {
		t.Fatal(err)
	}
	before := stamp(t, repo)
	if !(Local{}).Reclaimable(kept) {
		t.Fatal("a worktree whose bytes match is not reclaimable")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("a clean filter ran")
	}
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("an edited worktree is reclaimable")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("a clean filter ran for an edit")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func TestEndOfLineStillMatches(t *testing.T) {
	repo, kept := oneWorktree(t)
	if err := os.WriteFile(filepath.Join(kept, ".gitattributes"), []byte("* text=auto filter=evil\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("src\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, kept, "add", "--", ".gitattributes", "src.txt")
	git(t, kept, "commit", "-q", "-m", "crlf")
	marker := filepath.Join(t.TempDir(), "filter-ran")
	git(t, repo, "config", "filter.evil.clean", "sh -c 'touch "+marker+"; cat'")
	git(t, repo, "config", "filter.evil.process", "sh -c 'touch "+marker+"; cat'")
	git(t, repo, "config", "filter.evil.required", "true")
	git(t, kept, "read-tree", "HEAD")
	if !(Local{}).Reclaimable(kept) {
		t.Fatal("a worktree with converted line endings is not reclaimable")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("a clean filter ran")
	}
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("edited\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("an edited worktree is reclaimable")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("a clean filter ran for an edit")
	}
}

func TestWorkingTreeEncodingStillMatches(t *testing.T) {
	_, kept := oneWorktree(t)
	if err := os.WriteFile(filepath.Join(kept, ".gitattributes"), []byte("src.txt working-tree-encoding=UTF-16\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	encoded := []byte{0xff, 0xfe}
	for _, r := range "src\n" {
		encoded = append(encoded, byte(r), 0)
	}
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, kept, "add", "--", ".gitattributes", "src.txt")
	git(t, kept, "commit", "-q", "-m", "utf16")
	git(t, kept, "read-tree", "HEAD")
	if !(Local{}).Reclaimable(kept) {
		t.Fatal("a worktree with a working-tree encoding is not reclaimable")
	}
	encoded = []byte{0xff, 0xfe}
	for _, r := range "edited\n" {
		encoded = append(encoded, byte(r), 0)
	}
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("an edited encoded worktree is reclaimable")
	}
}

func TestAModeChangeIsNotReclaimable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("this operating system does not track the executable bit")
	}
	_, kept := oneWorktree(t)
	if err := os.Chmod(filepath.Join(kept, "src.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a mode change is reclaimable")
	}
}

func TestASymlinkChangeIsNotReclaimable(t *testing.T) {
	repo, kept := oneWorktree(t)
	if err := os.Symlink("src.txt", filepath.Join(kept, "link")); err != nil {
		t.Skip("this account cannot make a symlink")
	}
	git(t, kept, "add", "--", "link")
	git(t, kept, "commit", "-q", "-m", "link")
	git(t, kept, "read-tree", "HEAD")
	changed := filepath.Join(repo, "changed")
	git(t, kept, "worktree", "add", "-q", "--no-checkout", "-b", "changed", changed, "HEAD")
	git(t, changed, "read-tree", "HEAD")
	if err := os.WriteFile(filepath.Join(changed, "src.txt"), []byte("src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(changed, "note.txt"), []byte("note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("note.txt", filepath.Join(changed, "link")); err != nil {
		t.Fatal(err)
	}
	before := stamp(t, repo)
	if !(Local{}).Reclaimable(kept) {
		t.Fatal("a worktree with a symlink is not reclaimable")
	}
	if (Local{}).Reclaimable(changed) {
		t.Fatal("a retargeted symlink is reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func TestAnAssumeUnchangedEditIsNotReclaimable(t *testing.T) {
	_, kept := oneWorktree(t)
	git(t, kept, "update-index", "--assume-unchanged", "src.txt")
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("an assume-unchanged edit is reclaimable")
	}
}

func TestANestedRepositoryKeepsTheWorktree(t *testing.T) {
	repo, kept := oneWorktree(t)
	vendor := filepath.Join(kept, "vendor")
	if err := os.MkdirAll(vendor, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendor, "lib.txt"), []byte("lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, vendor, "init", "-q", "-b", "main")
	git(t, vendor, "add", "--", "lib.txt")
	git(t, vendor, "commit", "-q", "-m", "lib")
	exclude := filepath.Join(repo, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exclude, []byte("vendor/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", kept, "-c", "core.fsmonitor=", "ls-files", "-z", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("vendor")) {
		t.Fatalf("vendor is untracked, so this does not show the nested repository: %q", out)
	}
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a worktree that holds a nested repository is reclaimable")
	}
}

func TestAnOuterRepositoryKeepsTheWorktree(t *testing.T) {
	top := t.TempDir()
	main := filepath.Join(top, "main")
	outer := filepath.Join(top, "outer")
	wt := filepath.Join(outer, "wt")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, "README"), []byte("m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, main, "init", "-q", "-b", "main")
	git(t, main, "add", "--", "README")
	git(t, main, "commit", "-q", "-m", "main")
	git(t, main, "branch", "side")
	if err := os.WriteFile(filepath.Join(wt, "README"), []byte("m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "add", "--", "wt/README")
	git(t, outer, "commit", "-q", "-m", "outer")
	removeTree(t, wt)
	git(t, main, "worktree", "add", "-q", wt, "side")
	listed, err := exec.Command("git", "-C", outer, "--no-optional-locks", "ls-files").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(listed, []byte("wt/README")) {
		t.Fatalf("the outer repository lists %q, want wt/README", listed)
	}
	before := stamp(t, outer)
	if (Local{}).Reclaimable(wt) {
		t.Fatal("a worktree whose outer repository tracks a file inside it is reclaimable")
	}
	if !(Local{}).Linked(wt) {
		t.Fatal("the path is not a linked worktree")
	}
	if diff := mutation(before, stamp(t, outer)); diff != "" {
		t.Errorf("the outer repository changed:\n%s", diff)
	}
}

func TestAnOuterRepositoryThatTracksNothingLeavesTheWorktreeReclaimable(t *testing.T) {
	top := t.TempDir()
	main := filepath.Join(top, "main")
	outer := filepath.Join(top, "outer")
	wt := filepath.Join(outer, "wt")
	if err := os.MkdirAll(main, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outer, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(main, "README"), []byte("m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, main, "init", "-q", "-b", "main")
	git(t, main, "add", "--", "README")
	git(t, main, "commit", "-q", "-m", "main")
	git(t, main, "branch", "side")
	if err := os.WriteFile(filepath.Join(outer, "note.txt"), []byte("n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, outer, "init", "-q", "-b", "main")
	git(t, outer, "add", "--", "note.txt")
	git(t, outer, "commit", "-q", "-m", "outer")
	git(t, main, "worktree", "add", "-q", wt, "side")
	exclude := filepath.Join(outer, ".git", "info", "exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exclude, []byte("wt/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !(Local{}).Reclaimable(wt) {
		t.Fatal("a worktree whose outer repository tracks nothing inside it is not reclaimable")
	}
}

func TestANestedRepositoryThatTracksNothingLeavesTheWorktreeReclaimable(t *testing.T) {
	repo, kept := oneWorktree(t)
	vendor := filepath.Join(kept, "vendor")
	if err := os.MkdirAll(vendor, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(vendor, "lib.txt"), []byte("lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, kept, "add", "--", "vendor/lib.txt")
	git(t, kept, "commit", "-q", "-m", "lib")
	git(t, kept, "read-tree", "HEAD")
	git(t, vendor, "init", "-q", "-b", "main")
	exclude := filepath.Join(repo, ".git", "info", "exclude")
	if err := os.WriteFile(exclude, []byte("vendor/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := stamp(t, repo)
	if !(Local{}).Reclaimable(kept) {
		t.Fatal("a worktree whose nested repository tracks nothing is not reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func oneWorktree(t *testing.T) (repo, kept string) {
	t.Helper()
	repo = t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "src.txt"), []byte("src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "note.txt"), []byte("note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "base")
	git(t, repo, "worktree", "add", "-q", "-b", "kept", "kept", "HEAD")
	return repo, filepath.Join(repo, "kept")
}

func innermost(file string, repos []string) string {
	best := ""
	for _, repo := range repos {
		if file == repo || strings.HasPrefix(file, repo+"/") {
			if len(repo) > len(best) {
				best = repo
			}
		}
	}
	return best
}

func removeTree(t *testing.T, path string) {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", "rmdir", "/s", "/q", path)
	} else {
		cmd = exec.Command("rm", "-rf", path)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("remove %s: %v\n%s", path, err, out)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{
		"-c", "maintenance.auto=false",
		"-c", "gc.auto=0",
	}, args...)...)
	cmd.Dir = dir
	cmd.Env = append([]string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Fixture",
		"GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=Fixture",
		"GIT_COMMITTER_EMAIL=fixture@example.invalid",
	}, withoutGit(os.Environ())...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func TestAnUnreadableDirectoryIsNotReclaimable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("only an account that is not root can be refused a directory by its mode")
	}
	repo, kept := oneWorktree(t)
	locked := filepath.Join(kept, "locked", "inner")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "s.txt"), []byte("secret\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	locked = filepath.Dir(locked)
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	before := stamp(t, repo)
	if (Local{}).Reclaimable(kept) {
		t.Fatal("a worktree with an untracked file in a directory git cannot read is reclaimable")
	}
	if diff := mutation(before, stamp(t, repo)); diff != "" {
		t.Errorf("the repository changed:\n%s", diff)
	}
}

func withoutGit(env []string) []string {
	var kept []string
	for _, v := range env {
		key, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		kept = append(kept, v)
	}
	return kept
}

// mutation is the durable difference between two repository stamps.
// macOS can keep returning a file git has already deleted until a later
// listing, and that drop does not move the parent directory's mtime.
// A rewritten file, a new name, or a directory whose mtime moved is a change.
func mutation(before, after string) string {
	if before == after {
		return ""
	}
	b, bok := stampLines(before)
	a, aok := stampLines(after)
	if !bok || !aok {
		return after
	}
	var diffs []string
	for path, line := range b {
		got, ok := a[path]
		if !ok {
			if parentUnchanged(path, b, a) {
				continue
			}
			diffs = append(diffs, "- "+path)
			continue
		}
		if got != line {
			diffs = append(diffs, path)
		}
	}
	for path := range a {
		if _, ok := b[path]; !ok {
			diffs = append(diffs, "+ "+path)
		}
	}
	sort.Strings(diffs)
	return strings.Join(diffs, "\n")
}

func parentUnchanged(path string, before, after map[string]string) bool {
	parent := filepath.Dir(path)
	if parent == path {
		return false
	}
	b, bok := before[parent]
	a, aok := after[parent]
	return bok && aok && b == a
}

func stampLines(snapshot string) (map[string]string, bool) {
	lines := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(snapshot, "\n"), "\n") {
		if line == "" {
			continue
		}
		path, _, ok := splitStamp(line)
		if !ok {
			return nil, false
		}
		if _, dup := lines[path]; dup {
			return nil, false
		}
		lines[path] = line
	}
	return lines, true
}

func splitStamp(line string) (path, rest string, ok bool) {
	for i := 0; i+11 <= len(line); i++ {
		if line[i] != ' ' {
			continue
		}
		mode := line[i+1 : i+11]
		if modeOk(mode) && (i+11 == len(line) || line[i+11] == ' ') {
			if i == 0 {
				return "", "", false
			}
			return line[:i], line[i+1:], true
		}
	}
	return "", "", false
}

func modeOk(mode string) bool {
	if len(mode) != 10 {
		return false
	}
	switch mode[0] {
	case 'd', '-', 'L', 'T', 'D', 'S', 'p', 'c', 'b', 'u':
	default:
		return false
	}
	for _, c := range mode[1:] {
		switch c {
		case 'r', 'w', 'x', '-':
		default:
			return false
		}
	}
	return true
}

func TestAStaleNameIsNotAWrite(t *testing.T) {
	const before = "" +
		". drwxr-xr-x 2026-11-30 08:36:23.1 +0000 UTC\n" +
		"config -rw-r--r-- 2026-11-30 08:36:23.1 +0000 UTC bb\n" +
		"objects drwxr-xr-x 2026-11-30 08:36:23.8 +0000 UTC\n" +
		"objects/tmp_obj_x -rw------- 2026-11-30 08:36:23.8 +0000 UTC aa\n"
	const after = "" +
		". drwxr-xr-x 2026-11-30 08:36:23.1 +0000 UTC\n" +
		"config -rw-r--r-- 2026-11-30 08:36:23.1 +0000 UTC bb\n" +
		"objects drwxr-xr-x 2026-11-30 08:36:23.8 +0000 UTC\n"
	if diff := mutation(before, after); diff != "" {
		t.Fatalf("a dropped name whose directory did not change:\n%s", diff)
	}
	rewritten := strings.Replace(after, " bb", " cc", 1)
	if mutation(before, rewritten) == "" {
		t.Fatal("a rewritten file is not a change")
	}
	removed := strings.Replace(before, "2026-11-30 08:36:23.8 +0000 UTC\nobjects/tmp_obj_x", "2026-11-30 08:36:24.0 +0000 UTC\nobjects/tmp_obj_x", 1)
	if mutation(removed, after) == "" {
		t.Fatal("a delete that moves the directory is not a change")
	}
	created := after + "index -rw-r--r-- 2026-11-30 08:36:24.2 +0000 UTC dd\n"
	if mutation(after, created) == "" {
		t.Fatal("a new file is not a change")
	}
}

func stamp(t *testing.T, repo string) string {
	t.Helper()
	var b strings.Builder
	root := filepath.Join(repo, ".git")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		line := rel + " " + info.Mode().String() + " " + info.ModTime().UTC().String()
		if d.Type().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			line += " " + hex.EncodeToString(sum[:])
		}
		b.WriteString(line)
		b.WriteByte('\n')
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestStateOfAFile(t *testing.T) {
	dir := t.TempDir()
	note := filepath.Join(dir, "note")
	if err := os.WriteFile(note, []byte("n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	loose := filepath.Join(dir, "loose")
	if err := os.WriteFile(loose, []byte("u\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := (Local{}).State(note); got != safety.Outside {
		t.Fatalf("State of a file outside a repository = %v, want Outside", got)
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "--", "note")
	git(t, dir, "commit", "-q", "-m", "Track")
	if got := (Local{}).State(note); got != safety.Tracked {
		t.Fatalf("State of a tracked file = %v, want Tracked", got)
	}
	if got := (Local{}).State(loose); got != safety.Untracked {
		t.Fatalf("State of an untracked file = %v, want Untracked", got)
	}
	star := filepath.Join(dir, "a[b")
	if err := os.WriteFile(star, []byte("s\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "--", ":(literal)a[b")
	git(t, dir, "commit", "-q", "-m", "Track the bracket")
	if got := (Local{}).State(star); got != safety.Tracked {
		t.Fatalf("State of a tracked file named a[b = %v, want Tracked", got)
	}

	nested := filepath.Join(dir, "nested")
	if err := os.MkdirAll(filepath.Join(nested, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, ".git", "HEAD"), []byte("garbage\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(nested, "note")
	if err := os.WriteFile(inside, []byte("n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := (Local{}).State(inside); got != safety.Unknown {
		t.Fatalf("State of a file under a .git git did not use = %v, want Unknown", got)
	}
}

func TestStateOfAWorktreeGitFile(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	tracked := filepath.Join(repo, "a")
	if err := os.WriteFile(tracked, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "add", "--", "a")
	git(t, repo, "commit", "-q", "-m", "Track")
	wt := filepath.Join(dir, "wt")
	git(t, repo, "worktree", "add", "-q", "-b", "wt", wt)
	gitFile := filepath.Join(wt, ".git")
	info, err := os.Lstat(gitFile)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf(".git = %v, %v, want a file", info, err)
	}
	if got := (Local{}).State(gitFile); got != safety.Unknown {
		t.Fatalf("State of a worktree .git file = %v, want Unknown", got)
	}
	if got := (Local{}).State(filepath.Join(wt, "a")); got != safety.Tracked {
		t.Fatalf("State of a tracked file in the worktree = %v, want Tracked", got)
	}
	loose := filepath.Join(wt, "loose")
	if err := os.WriteFile(loose, []byte("u\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := (Local{}).State(loose); got != safety.Untracked {
		t.Fatalf("State of an untracked file in the worktree = %v, want Untracked", got)
	}
}
