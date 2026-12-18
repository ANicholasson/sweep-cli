package main_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
	"github.com/ANicholasson/sweep-cli/internal/domain/ecosystems"
	"github.com/ANicholasson/sweep-cli/internal/domain/plan"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/sweeptest"
	"github.com/ANicholasson/sweep-cli/internal/system/files"
	"github.com/ANicholasson/sweep-cli/internal/system/git"
	"github.com/ANicholasson/sweep-cli/internal/system/trash"
)

// The binary ships no split Rule. These tests pass one to Scan and use the
// real file and git adapters on a directory the test builds.

func TestASplitCacheOnDiskListsEachEntry(t *testing.T) {
	home := t.TempDir()
	cache := filepath.Join(home, "cache")
	blue := filepath.Join(cache, "blue")
	note := filepath.Join(cache, "note")
	red := filepath.Join(cache, "red")
	nested := filepath.Join(blue, "pkg", "node_modules")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(red, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(blue, "weight"), "synthetic\n")
	write(filepath.Join(blue, "pkg", "package.json"), "{}\n")
	write(filepath.Join(nested, "index.js"), "x\n")
	write(note, "synthetic note\n")
	write(filepath.Join(red, "weight"), "synthetic\n")
	old := time.Now().Add(-60 * 24 * time.Hour)
	for _, path := range []string{
		filepath.Join(blue, "weight"),
		filepath.Join(blue, "pkg", "package.json"),
		filepath.Join(nested, "index.js"),
		note,
		filepath.Join(red, "weight"),
	} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	projects := filepath.Join(home, "projects")
	if err := os.MkdirAll(projects, 0o755); err != nil {
		t.Fatal(err)
	}

	got := scanSplit(t, home, projects)
	if len(got.Unanswered) != 0 || len(got.Unreadable) != 0 {
		t.Fatalf("unanswered %v, unreadable %+v", got.Unanswered, got.Unreadable)
	}
	var added bool
	for _, r := range got.Added {
		if sameDir(t, string(r), cache) {
			added = true
		}
	}
	if !added {
		t.Fatalf("added = %v, want %s", got.Added, cache)
	}
	seen := map[string]bool{}
	for _, c := range got.Candidates {
		if sameDir(t, c.Path, cache) {
			t.Fatalf("the cache directory is a Candidate: %s", c.Path)
		}
		if sameDir(t, c.Path, nested) {
			t.Fatalf("%s is inside an entry", c.Path)
		}
		var key string
		switch {
		case sameDir(t, c.Path, blue):
			key = blue
		case sameDir(t, c.Path, note):
			key = note
		case sameDir(t, c.Path, red):
			key = red
		}
		if key == "" {
			continue
		}
		seen[key] = true
		if c.Project != "" || !c.Rule.SharedCache() || c.Ecosystem != "Trial" {
			t.Errorf("%s = %+v, want a Trial Shared cache with no Project", c.Path, c)
		}
		if onDisk := du(t, c.Path); c.Size != domain.Size(onDisk) {
			t.Errorf("%s: Size = %d, and du -s gives %d", c.Path, c.Size, onDisk)
		}
	}
	for _, path := range []string{blue, note, red} {
		if !seen[path] {
			t.Errorf("%s is not listed in %v", path, paths(got))
		}
	}

	disk := files.Disk{}
	none, choices, err := plan.Build(disk, got, plan.Pick{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range choices {
		if c.Picked && c.Candidate.Rule.SharedCache() {
			t.Errorf("the default Plan picks %s", c.Candidate.Path)
		}
	}
	if len(none.Picked) != 0 {
		t.Fatalf("default Plan holds %d Candidates", len(none.Picked))
	}
	one, _, err := plan.Build(disk, got, plan.Pick{Named: []string{note}})
	if err != nil {
		t.Fatal(err)
	}
	if len(one.Picked) != 1 || !sameDir(t, one.Picked[0].Path, note) {
		t.Fatalf("named Plan = %v, want %s", one.Picked, note)
	}
	all, _, err := plan.Build(disk, got, plan.Pick{Caches: []string{"Trial"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Picked) != 3 {
		t.Fatalf("ecosystem Plan holds %d, want the three entries", len(all.Picked))
	}

	deleted := clean.Run(disk, git.Local{}, trash.Mover{}, one, clean.ToDelete, nil)
	if len(deleted.Failed) != 0 || len(deleted.Skipped) != 0 || len(deleted.Deleted) != 1 {
		t.Fatalf("clean = deleted %v, skipped %v, failed %v", deleted.Deleted, deleted.Skipped, deleted.Failed)
	}
	if _, err := os.Lstat(note); !os.IsNotExist(err) {
		t.Fatalf("the file is still in place: %v", err)
	}
	if _, err := os.Lstat(blue); err != nil {
		t.Errorf("blue is not in place: %v", err)
	}
	if _, err := os.Lstat(red); err != nil {
		t.Errorf("red is not in place: %v", err)
	}
}

func TestAWorktreeGitFileInASplitCacheIsNotTaken(t *testing.T) {
	top := t.TempDir()
	repo := filepath.Join(top, "repo")
	home := filepath.Join(top, "home")
	cache := filepath.Join(home, "cache")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "a"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "init", "-q", "-b", "main")
	gitCmd(t, repo, "add", "--", "a")
	gitCmd(t, repo, "commit", "-q", "-m", "Track")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "wt", cache)
	loose := filepath.Join(cache, "loose")
	if err := os.WriteFile(loose, []byte("u\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitFile := filepath.Join(cache, ".git")
	info, err := os.Lstat(gitFile)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf(".git = %v, %v, want a file", info, err)
	}
	kept := filepath.Join(cache, "a")
	projects := filepath.Join(top, "projects")
	if err := os.MkdirAll(projects, 0o755); err != nil {
		t.Fatal(err)
	}

	got := scanSplit(t, home, projects)
	if len(got.Unanswered) != 1 || !sameDir(t, got.Unanswered[0], gitFile) {
		t.Fatalf("unanswered = %v, want %s", got.Unanswered, gitFile)
	}
	for _, c := range got.Candidates {
		if sameDir(t, c.Path, gitFile) || sameDir(t, c.Path, kept) {
			t.Errorf("listed %s", c.Path)
		}
	}
	var found bool
	for _, c := range got.Candidates {
		if sameDir(t, c.Path, loose) {
			found = true
		}
	}
	if !found {
		t.Fatalf("candidates = %v, want %s", paths(got), loose)
	}
	if _, _, err := plan.Build(files.Disk{}, got, plan.Pick{Named: []string{gitFile}}); err == nil {
		t.Fatal("a Plan named the gitfile")
	}

	measured, err := plan.FingerprintOf(files.Disk{}, gitFile)
	if err != nil {
		t.Fatal(err)
	}
	forced := plan.Plan{Roots: got.Roots, Picked: []plan.Picked{{Path: gitFile, Fingerprint: measured}}}
	out := clean.Run(files.Disk{}, git.Local{}, trash.Mover{}, forced, clean.ToDelete, nil)
	if len(out.Deleted) != 0 || len(out.Skipped) != 1 || out.Skipped[0].Rule.String() != "Git rule" {
		t.Fatalf("clean of the gitfile = deleted %v, skipped %v", out.Deleted, out.Skipped)
	}
	if info, err := os.Lstat(gitFile); err != nil || !info.Mode().IsRegular() {
		t.Fatalf(".git after the Clean = %v, %v", info, err)
	}
	if _, err := os.Lstat(kept); err != nil {
		t.Fatalf("the tracked file is not in place: %v", err)
	}
	again := scanSplit(t, home, projects)
	for _, c := range again.Candidates {
		if sameDir(t, c.Path, kept) || sameDir(t, c.Path, gitFile) {
			t.Errorf("listed %s after the gitfile stayed", c.Path)
		}
	}
}

func scanSplit(t *testing.T, home, root string) scan.Result {
	t.Helper()
	rules := append(ecosystems.All(), domain.Ecosystem{
		Name: "Trial",
		Rules: []domain.Rule{{
			Kind:   domain.Cache,
			Reason: "A later fetch puts this entry back.",
			Where: domain.InSharedCache{
				Linux:   "cache",
				MacOS:   "cache",
				Windows: "cache",
				Split:   true,
			},
		}},
	})
	return scan.Scan(files.Disk{}, git.Local{}, sweeptest.Docker{}, []domain.Root{domain.Root(root)}, rules, time.Now(), scan.Settings{
		StaleAfter:   domain.StaleAfter,
		Home:         home,
		SharedCaches: true,
	})
}

func paths(got scan.Result) []string {
	out := make([]string, len(got.Candidates))
	for i, c := range got.Candidates {
		out[i] = c.Path
	}
	return out
}
