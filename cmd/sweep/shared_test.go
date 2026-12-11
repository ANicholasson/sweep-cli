package main_test

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTheNpmCacheIsASharedCache(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	cache := cacheCandidate(t, dir, key)
	root := at(key.Root)
	before := listing(t, dir)
	t.Cleanup(func() {
		for _, d := range differences(before, listing(t, dir)) {
			t.Errorf("the Fixture changed during a Scan: %s", d)
		}
	})

	got := b.run(t, dir, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	wantAdded := sharedCacheRoots(t, dir)
	if len(out.Added) != len(wantAdded) || !sameDir(t, out.Added[0], cache) {
		t.Fatalf("added = %v, want %v", out.Added, wantAdded)
	}
	var found bool
	for _, c := range out.Candidates {
		if !sameDir(t, c.Path, cache) {
			continue
		}
		found = true
		if c.Kind != "Cache" || c.Ecosystem != "Node" || c.Project != "" || !strings.HasSuffix(c.Reason, ".") {
			t.Errorf("candidate = %+v, want a Node Cache with no Project and a Reason", c)
		}
		onDisk := du(t, cache)
		if c.Size != onDisk {
			t.Errorf("Size = %d, and du -s gives %d", c.Size, onDisk)
		}
		if !c.Stale {
			t.Errorf("Stale = false, and the cache's files are older than 30 days")
		}
	}
	if !found {
		t.Fatalf("the npm cache is not listed in\n%s", got.stdout)
	}

	table := b.run(t, dir, "scan", root)
	if table.status != 0 || table.stderr != "" {
		t.Fatalf("table exit %d, stderr %q", table.status, table.stderr)
	}
	if !strings.Contains(table.stdout, "\nShared caches\n") || !strings.Contains(table.stdout, cache+"  added by sweep") {
		t.Errorf("the table does not list the cache in its own group, marked added by sweep\n%s", table.stdout)
	}

	off := b.run(t, dir, "scan", "--json", "--no-shared-caches", root)
	if off.status != 0 || off.stderr != "" {
		t.Fatalf("--no-shared-caches exit %d, stderr %q", off.status, off.stderr)
	}
	quiet := decode(t, off)
	if len(quiet.Added) != 0 {
		t.Errorf("added = %v, want none with Shared caches off", quiet.Added)
	}
	for _, c := range quiet.Candidates {
		if sameDir(t, c.Path, cache) {
			t.Errorf("--no-shared-caches listed %s", cache)
		}
	}
	if len(quiet.Roots) != 1 || !sameDir(t, quiet.Roots[0], root) {
		t.Errorf("roots = %v, want only %s", quiet.Roots, root)
	}

	elsewhere := b.run(t, dir, "scan", "--json", t.TempDir())
	if elsewhere.status != 0 {
		t.Fatalf("exit status %d, stderr %q", elsewhere.status, elsewhere.stderr)
	}
	away := decode(t, elsewhere)
	if len(away.Candidates) != len(key.Candidates)-countUnder(key, key.Root) {
		t.Errorf("candidates = %+v, want the Shared caches and not the Candidates beneath %s", away.Candidates, key.Root)
	}
	if listedCache(t, away, cache) != 1 {
		t.Errorf("the npm cache is not listed once when the Root holds nothing\n%s", elsewhere.stdout)
	}
}

func countUnder(key answerKey, root string) int {
	n := 0
	for _, c := range key.Candidates {
		if strings.HasPrefix(c.Path, root+"/") {
			n++
		}
	}
	return n
}

func TestTheSharedCachesSettingTurnsThemOff(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	cfg := b.config
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		cfg = b.home
	}
	writeConfig(t, cfg, "shared_caches = false\n")
	cache := cacheCandidate(t, dir, key)

	got := b.run(t, dir, "scan", "--json", filepath.Join(dir, filepath.FromSlash(key.Root)))
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, cache) {
			t.Errorf("shared_caches = false still listed %s", cache)
		}
	}
	if len(out.Added) != 0 {
		t.Errorf("added = %v, want none", out.Added)
	}
}

func TestASharedCacheIsNotInTheDefaultPick(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	cache := cacheCandidate(t, dir, key)
	root := filepath.Join(dir, filepath.FromSlash(key.Root))
	planPath := filepath.Join(t.TempDir(), "plan.json")
	before := listing(t, dir)

	got := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	pickedAt := strings.Index(got.stdout, "picked: Stale\n")
	chooseAt := strings.Index(got.stdout, "not picked: choose it yourself\n")
	if pickedAt < 0 || chooseAt < pickedAt {
		t.Fatalf("stdout is\n%s\nwant picked: Stale and then not picked: choose it yourself", got.stdout)
	}
	if strings.Contains(got.stdout[pickedAt:chooseAt], cache) || !strings.Contains(got.stdout[chooseAt:], cache) {
		t.Errorf("the cache is not under not picked: choose it yourself\n%s", got.stdout)
	}
	out := decodePlan(t, planPath)
	if planHolds(t, out, cache) {
		t.Errorf("the Plan holds %s, and a Shared cache is never picked by default", cache)
	}
	var added bool
	for _, r := range out.Roots {
		if sameDir(t, r, cache) {
			added = true
		}
	}
	if !added {
		t.Errorf("Plan roots = %v, want the Shared cache written in the Plan", out.Roots)
	}
	stale := filepath.Join(dir, "projects", "stale-app", "node_modules")
	if !planHolds(t, out, stale) {
		t.Errorf("the Plan does not hold the Stale Candidate %s", stale)
	}

	picked := filepath.Join(t.TempDir(), "picked.json")
	named := b.run(t, dir, "clean", "--dry-run", "--plan", picked, "--pick-caches", "Node", root)
	if named.status != 0 || named.stderr != "" {
		t.Fatalf("--pick-caches exit %d, stderr %q\n%s", named.status, named.stderr, named.stdout)
	}
	if !planHolds(t, decodePlan(t, picked), cache) {
		t.Errorf("--pick-caches Node left the npm cache out of the Plan")
	}
	if !strings.Contains(named.stdout, "picked: named with --pick-caches") {
		t.Errorf("stdout does not say the Ecosystem was named\n%s", named.stdout)
	}

	nopePath := filepath.Join(t.TempDir(), "nope.json")
	missing := b.run(t, dir, "clean", "--dry-run", "--plan", nopePath, "--pick-caches", "Nope", root)
	if missing.status != 2 || missing.stdout != "" || !strings.Contains(missing.stderr, "Nope") {
		t.Errorf("--pick-caches Nope: exit %d, stdout %q, stderr %q", missing.status, missing.stdout, missing.stderr)
	}
	if _, err := os.Lstat(nopePath); !os.IsNotExist(err) {
		t.Errorf("a refused Pick wrote a Plan: %v", err)
	}

	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed during a dry run: %s", d)
	}
}

func TestALinkInAnAncestorStillListsTheNpmCache(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	cache := cacheCandidate(t, dir, key)
	before := listing(t, dir)

	direct := b.run(t, dir, "scan", "--json", b.home)
	if direct.status != 0 || direct.stderr != "" {
		t.Fatalf("direct exit %d, stderr %q", direct.status, direct.stderr)
	}
	if n := listedCache(t, decode(t, direct), cache); n != 1 {
		t.Fatalf("scanning the home lists the cache %d times, want once", n)
	}

	via := filepath.Join(t.TempDir(), "via")
	linkTo(t, dir, via)
	through := b.run(t, dir, "scan", "--json", filepath.Join(via, "home"))
	if through.status != 0 || through.stderr != "" {
		t.Fatalf("through a Link: exit %d, stderr %q\n%s", through.status, through.stderr, through.stdout)
	}
	if n := listedCache(t, decode(t, through), cache); n != 1 {
		t.Fatalf("scanning the home through a Link lists the cache %d times, want once\n%s", n, through.stdout)
	}

	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

func TestAnIgnoredUnreadableCacheParentDoesNotFailTheScan(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("only an account that is not root can be refused a directory by its mode")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	parent := filepath.Join(b.home, ".npm")
	if err := os.Chmod(parent, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o755) })
	root := filepath.Join(dir, filepath.FromSlash(key.Root))

	open := b.run(t, dir, "scan", "--json", root)
	if open.status != 1 {
		t.Fatalf("exit status %d, want 1 while the cache parent cannot be read", open.status)
	}
	if !strings.Contains(open.stdout, parent) {
		t.Fatalf("unreadable does not name %s\n%s", parent, open.stdout)
	}

	cfg := b.config
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		cfg = b.home
	}
	writeConfig(t, cfg, "ignore = ["+tomlPath(t, parent)+"]\n")
	got := b.run(t, dir, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q, want 0\n%s", got.status, got.stderr, got.stdout)
	}
	out := decode(t, got)
	for _, u := range out.Unreadable {
		if strings.Contains(u.Path, parent) {
			t.Errorf("reported %s, which is ignored", u.Path)
		}
	}
	for _, c := range out.Candidates {
		if strings.Contains(c.Path, "_cacache") {
			t.Errorf("listed %s, and its parent is ignored", c.Path)
		}
	}
}

func TestAHomeThatIsALinkListsTheNpmCache(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	real := filepath.Join(dir, "home")
	cache := cacheCandidate(t, dir, key)
	link := filepath.Join(t.TempDir(), "home-link")
	linkTo(t, real, link)
	got := runWithHome(t, b, link, filepath.Join(dir, filepath.FromSlash(key.Root)))
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if strings.Contains(got.stdout, "Not read") {
		t.Fatalf("the home Link is reported as not read\n%s", got.stdout)
	}
	out := decode(t, got)
	if len(out.Unreadable) != 0 {
		t.Errorf("unreadable = %+v, want none", out.Unreadable)
	}
	if listedCache(t, out, cache) != 1 {
		t.Fatalf("the npm cache is not listed once\n%s", got.stdout)
	}
}

func runWithHome(t *testing.T, b binaries, home, root string) ran {
	t.Helper()
	cmd := exec.Command(b.sweep, "scan", "--json", root)
	configHome := t.TempDir()
	env := without(os.Environ(), "HOME", "USERPROFILE", "UserProfile", "HOMEDRIVE", "HomeDrive", "HOMEPATH", "HomePath")
	env = append(env, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+configHome, "XDG_CACHE_HOME="+t.TempDir(), "XDG_DATA_HOME="+t.TempDir())
	if runtime.GOOS == "windows" {
		env = windowsConfigEnv(env, configHome)
		env = windowsCacheEnv(env, t.TempDir())
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	status := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		status = exit.ExitCode()
	}
	return ran{stdout.String(), stderr.String(), status}
}

func TestAScanRunsWhenTheHomeDirectoryIsUnknown(t *testing.T) {
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		t.Skip("the configuration directory and the home directory are both HOME")
	}
	b := build(t)
	top := t.TempDir()
	candidate := filepath.Join(top, "app", "node_modules", "a.js")
	if err := os.MkdirAll(filepath.Dir(candidate), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(top, "app", "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(candidate, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	configHome := t.TempDir()
	cmd := exec.Command(b.sweep, "scan", "--json", top)
	env := without(os.Environ(), "HOME", "USERPROFILE", "UserProfile", "HOMEDRIVE", "HomeDrive", "HOMEPATH", "HomePath")
	env = append(env, "XDG_CONFIG_HOME="+configHome, "XDG_CACHE_HOME="+t.TempDir(), "XDG_DATA_HOME="+t.TempDir())
	if runtime.GOOS == "windows" {
		env = windowsConfigEnv(env, configHome)
		env = windowsCacheEnv(env, t.TempDir())
	}
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	status := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		status = exit.ExitCode()
	}
	if status != 0 || stderr.Len() != 0 {
		t.Fatalf("exit %d, stderr %q, want the Scan of the given Root", status, stderr.String())
	}
	out := decode(t, ran{stdout: stdout.String()})
	if len(out.Added) != 0 {
		t.Errorf("added = %v, want none when the home directory is unknown", out.Added)
	}
	if len(out.Candidates) != 1 || !sameDir(t, out.Candidates[0].Path, filepath.Join(top, "app", "node_modules")) {
		t.Errorf("candidates = %+v, want app/node_modules", out.Candidates)
	}
}

func TestASplitSharedCacheListsEachEntry(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	var entries []string
	for _, c := range key.Candidates {
		if c.Kind == "Models" {
			entries = append(entries, at(c.Path))
		}
	}
	if len(entries) < 2 {
		t.Fatalf("model entries = %v, want the directories and the file", entries)
	}
	cacheDir := filepath.Dir(entries[0])
	if !sameDir(t, cacheDir, filepath.Dir(entries[1])) {
		t.Fatalf("entries %v are not in one cache", entries)
	}
	before := listing(t, dir)
	t.Cleanup(func() {
		for _, d := range differences(before, listing(t, dir)) {
			t.Errorf("the Fixture changed: %s", d)
		}
	})

	got := b.run(t, dir, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	if listedCache(t, out, cacheDir) != 0 {
		t.Fatalf("the cache directory is a Candidate\n%s", got.stdout)
	}
	var added bool
	for _, r := range out.Added {
		if sameDir(t, r, cacheDir) {
			added = true
		}
	}
	if !added {
		t.Errorf("added = %v, want %s", out.Added, cacheDir)
	}
	seen := map[string]bool{}
	var order []string
	for _, c := range out.Candidates {
		if !sameDir(t, filepath.Dir(c.Path), cacheDir) {
			if strings.HasPrefix(c.Path, cacheDir+string(filepath.Separator)) {
				t.Errorf("%s is inside an entry", c.Path)
			}
			continue
		}
		seen[c.Path] = true
		order = append(order, c.Path)
		if c.Kind != "Models" || c.Ecosystem != "Models" || c.Project != "" || !strings.HasSuffix(c.Reason, ".") || !c.Stale {
			t.Errorf("entry = %+v, want a Stale Models Candidate with no Project", c)
		}
		onDisk := du(t, c.Path)
		if c.Size != onDisk {
			t.Errorf("%s: Size = %d, and du -s gives %d", c.Path, c.Size, onDisk)
		}
	}
	if len(seen) != len(entries) {
		t.Fatalf("listed %v, want %v", order, entries)
	}
	for _, path := range entries {
		if !seen[path] {
			t.Errorf("%s is not listed", path)
		}
	}
	for i := 1; i < len(order); i++ {
		if !lessPath(order[i-1], order[i]) {
			t.Errorf("order = %v, want name order", order)
		}
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	for _, path := range entries {
		if planHolds(t, planned, path) {
			t.Errorf("the Plan holds %s, and a split entry is not in the default Pick", path)
		}
		if !strings.Contains(dry.stdout, path) || !strings.Contains(dry.stdout, "not picked: choose it yourself") {
			t.Errorf("stdout does not leave %s for the user to choose\n%s", path, dry.stdout)
		}
	}

	one := filepath.Join(t.TempDir(), "one.json")
	named := b.run(t, dir, "clean", "--dry-run", "--plan", one, "--pick", entries[0], root)
	if named.status != 0 || named.stderr != "" {
		t.Fatalf("--pick exit %d, stderr %q\n%s", named.status, named.stderr, named.stdout)
	}
	picked := decodePlan(t, one)
	if !planHolds(t, picked, entries[0]) || planHolds(t, picked, cacheCandidate(t, dir, key)) {
		t.Errorf("Plan paths = %v, want %s and not the npm cache", planPaths(t, picked), entries[0])
	}
	for _, path := range entries[1:] {
		if planHolds(t, picked, path) {
			t.Errorf("the Plan holds %s, and --pick named %s", path, entries[0])
		}
	}

	both := filepath.Join(t.TempDir(), "both.json")
	eco := b.run(t, dir, "clean", "--dry-run", "--plan", both, "--pick-caches", "Models", root)
	if eco.status != 0 || eco.stderr != "" {
		t.Fatalf("--pick-caches exit %d, stderr %q\n%s", eco.status, eco.stderr, eco.stdout)
	}
	models := decodePlan(t, both)
	for _, path := range entries {
		if !planHolds(t, models, path) {
			t.Errorf("the Plan leaves out %s", path)
		}
	}
	if planHolds(t, models, cacheCandidate(t, dir, key)) {
		t.Errorf("Plan paths = %v, want the model entries and not the npm cache", planPaths(t, models))
	}
	if !strings.Contains(eco.stdout, "picked: named with --pick-caches") {
		t.Errorf("stdout does not say the Ecosystem was named\n%s", eco.stdout)
	}
}

func TestAWorktreeGitFileInASplitCacheIsNotACandidate(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	home := filepath.Join(top, "home")
	repo := filepath.Join(top, "repo")
	cache := splitCache(home)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		t.Fatal(err)
	}
	tracked := filepath.Join(repo, "a")
	if err := os.WriteFile(tracked, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "init", "-q", "-b", "main")
	gitCmd(t, repo, "add", "--", "a")
	gitCmd(t, repo, "commit", "-q", "-m", "Track")
	gitCmd(t, repo, "worktree", "add", "-q", "-b", "wt", cache)
	gitFile := filepath.Join(cache, ".git")
	info, err := os.Lstat(gitFile)
	if err != nil || !info.Mode().IsRegular() {
		t.Fatalf(".git = %v, %v, want a file", info, err)
	}
	loose := filepath.Join(cache, "loose")
	if err := os.WriteFile(loose, []byte("u\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(cache, "a")
	if files := gitList(t, cache); files != "a\n" {
		t.Fatalf("git ls-files =\n%q\nwant a", files)
	}

	b.home = home
	b.config = t.TempDir()
	b.data = t.TempDir()
	root := filepath.Join(top, "projects")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	got := b.run(t, top, "scan", "--json", root)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q, want 1\n%s", got.status, got.stderr, got.stdout)
	}
	out := decode(t, got)
	if len(out.Unanswered) != 1 || !sameDir(t, out.Unanswered[0].Path, gitFile) || out.Unanswered[0].Error != "git could not answer" {
		t.Errorf("unanswered = %+v, want %s", out.Unanswered, gitFile)
	}
	var listed []string
	var found bool
	for _, c := range out.Candidates {
		inCache := sameDir(t, c.Path, cache) || sameDir(t, filepath.Dir(c.Path), cache)
		if inCache {
			listed = append(listed, c.Path)
		}
		if !sameDir(t, c.Path, loose) {
			continue
		}
		found = true
		if c.Kind != "Models" || c.Ecosystem != "Models" || c.Project != "" {
			t.Errorf("loose = %+v, want a Models Candidate with no Project", c)
		}
		if onDisk := du(t, loose); c.Size != onDisk {
			t.Errorf("Size = %d, and du -s gives %d", c.Size, onDisk)
		}
	}
	if len(listed) != 1 || !sameDir(t, listed[0], loose) {
		t.Fatalf("cache candidates = %v, want %s", listed, loose)
	}
	if !found {
		t.Fatalf("%s is not listed", loose)
	}
	refused := filepath.Join(t.TempDir(), "git.json")
	no := b.run(t, top, "clean", "--dry-run", "--plan", refused, "--pick", gitFile, root)
	if no.status != 2 || !strings.Contains(no.stderr, "is not a Candidate") {
		t.Fatalf("--pick of the gitfile: exit %d, stderr %q", no.status, no.stderr)
	}
	if _, err := os.Lstat(refused); !os.IsNotExist(err) {
		t.Errorf("a refused Pick wrote a Plan: %v", err)
	}
	if info, err := os.Lstat(gitFile); err != nil || !info.Mode().IsRegular() {
		t.Fatalf(".git after the refused Pick = %v, %v", info, err)
	}

	planPath := filepath.Join(t.TempDir(), "loose.json")
	dry := b.run(t, top, "clean", "--dry-run", "--plan", planPath, "--pick-caches", "Models", root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("--pick-caches exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if !planHolds(t, planned, loose) || planHolds(t, planned, gitFile) || planHolds(t, planned, kept) {
		t.Fatalf("Plan paths = %v, want %s", planPaths(t, planned), loose)
	}
	deleted := b.run(t, top, "clean", "--delete", "--plan", planPath)
	if deleted.status != 0 || deleted.stderr != "" || strings.Contains(deleted.stdout, "Git rule") {
		t.Fatalf("clean exit %d, stderr %q\n%s", deleted.status, deleted.stderr, deleted.stdout)
	}
	if _, err := os.Lstat(loose); !os.IsNotExist(err) {
		t.Fatalf("loose is still in place: %v", err)
	}
	if info, err := os.Lstat(gitFile); err != nil || !info.Mode().IsRegular() {
		t.Fatalf(".git after the Clean = %v, %v", info, err)
	}
	if _, err := os.Lstat(kept); err != nil {
		t.Fatalf("the tracked file is not in place: %v", err)
	}
	if files := gitList(t, cache); files != "a\n" {
		t.Fatalf("git ls-files after the Clean =\n%q\nwant a", files)
	}

	again := b.run(t, top, "scan", "--json", root)
	if again.status != 1 || again.stderr != "" {
		t.Fatalf("second scan exit %d, stderr %q, want 1\n%s", again.status, again.stderr, again.stdout)
	}
	second := decode(t, again)
	for _, c := range second.Candidates {
		if sameDir(t, c.Path, gitFile) || sameDir(t, c.Path, kept) {
			t.Errorf("listed %s after the gitfile stayed", c.Path)
		}
	}
}

func splitCache(home string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "AppData", "Local", "models")
	}
	return filepath.Join(home, ".cache", "models")
}

func gitList(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "ls-files")
	cmd.Dir = dir
	env := []string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
	}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		env = append(env, v)
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	return string(out)
}

func lessPath(a, b string) bool {
	return filepath.Base(a) < filepath.Base(b)
}

func listedCache(t *testing.T, out scanJSON, cache string) int {
	t.Helper()
	n := 0
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, cache) {
			n++
		}
	}
	return n
}
