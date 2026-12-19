package main_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestAKilledCleanNamesTheLeftoverAndPutsItBack drives a Clean of the
// Fixture, kills it once the aside name exists, and shows the next Scan
// and the next Clean. A record whose paths sit outside the Root, and a
// record directory that is a Link, are not states a Clean of the Fixture
// writes. Those are tests in the trash package.
func TestAKilledCleanNamesTheLeftoverAndPutsItBack(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(t.TempDir(), "trash")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	var modules string
	for _, c := range key.Candidates {
		if c.Path == "projects/stale-app/node_modules" {
			modules = at(c.Path)
		}
	}
	if modules == "" {
		t.Fatal("the Fixture has no projects/stale-app/node_modules")
	}
	aside := filepath.Join(filepath.Dir(modules), ".node_modules.aside.1")
	before := contentListing(t, dir)
	plan := filepath.Join(t.TempDir(), "plan.json")
	// A long Stale threshold leaves every Candidate unpicked except the one
	// named with --pick, so the Clean that follows has only that Candidate.
	dry := b.run(t, dir, "clean", "--dry-run", "--stale-days", "100000", "--no-shared-caches", "--plan", plan, "--pick", modules, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}

	hold := filepath.Join(t.TempDir(), "hold")
	if err := os.WriteFile(hold, []byte("hold\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(b.sweep, "clean", "--plan", plan)
	cmd.Dir = dir
	cmd.Env = append(b.commandEnv(t), "SWEEP_HOLD="+hold)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	dead := make(chan error, 1)
	go func() { dead <- cmd.Wait() }()
	seen := false
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-dead:
			t.Fatalf("the Clean ended before it could be killed: %v", err)
		default:
		}
		if _, err := os.Lstat(aside); err == nil {
			seen = true
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	if !seen {
		_ = cmd.Process.Kill()
		t.Fatal("the aside name never appeared")
	}
	if err := <-dead; err == nil {
		t.Fatal("the Clean finished after the aside name appeared")
	}

	scanned := b.run(t, dir, "scan", "--no-shared-caches", root)
	if scanned.status != 1 {
		t.Fatalf("scan exit %d, stderr %q\n%s", scanned.status, scanned.stderr, scanned.stdout)
	}
	if !strings.Contains(scanned.stdout, modules) || !strings.Contains(scanned.stdout, aside) {
		t.Fatalf("the Scan did not name the leftover:\n%s", scanned.stdout)
	}
	project := filepath.Dir(modules)
	narrow := b.run(t, dir, "scan", "--no-shared-caches", project)
	if narrow.status != 1 || !strings.Contains(narrow.stdout, modules) || !strings.Contains(narrow.stdout, aside) {
		t.Fatalf("a Scan of the Project did not name the leftover: exit %d\n%s", narrow.status, narrow.stdout)
	}

	dryLeft := b.run(t, dir, "clean", "--dry-run", "--all", "--no-shared-caches", "--plan", filepath.Join(t.TempDir(), "again.json"), root)
	if dryLeft.status != 1 || !strings.Contains(dryLeft.stdout, modules) || !strings.Contains(dryLeft.stdout, aside) {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dryLeft.status, dryLeft.stderr, dryLeft.stdout)
	}

	again := b.run(t, dir, "clean", "--plan", plan)
	if !strings.Contains(again.stdout, "Put back") || !strings.Contains(again.stdout, modules) || !strings.Contains(again.stdout, aside) {
		t.Fatalf("the Clean did not say it put the leftover back:\n%s\n%s", again.stdout, again.stderr)
	}
	if diff := contentDiff(before, contentListing(t, dir)); len(diff) > 0 {
		t.Fatalf("the tree differs from before the first Clean:\n%s", strings.Join(diff, "\n"))
	}
}

func TestACleanMovesACandidateWhenTheRootIsNotWritable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("only an account that is not root can be refused a directory by its mode")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(t.TempDir(), "trash")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	var modules string
	for _, c := range key.Candidates {
		if c.Path == "projects/stale-app/node_modules" {
			modules = at(c.Path)
		}
	}
	if modules == "" {
		t.Fatal("the Fixture has no projects/stale-app/node_modules")
	}
	plan := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--stale-days", "100000", "--no-shared-caches", "--plan", plan, "--pick", modules, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	got := b.run(t, dir, "clean", "--plan", plan)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if _, err := os.Lstat(modules); !os.IsNotExist(err) {
		t.Fatalf("node_modules stayed: %v", err)
	}
}

func contentListing(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			found[rel] = "link " + target
			return nil
		}
		if d.IsDir() {
			found[rel] = "dir"
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		found[rel] = fmt.Sprintf("%x", sha256.Sum256(data))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func contentDiff(before, after map[string]string) []string {
	var out []string
	for p, was := range before {
		switch is, ok := after[p]; {
		case !ok:
			out = append(out, p+" is gone")
		case is != was:
			out = append(out, p+" was "+was+" and is "+is)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, p+" is new")
		}
	}
	slices.Sort(out)
	return out
}
