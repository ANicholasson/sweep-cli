package main_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAKilledCleanNamesTheLeftoverAndPutsItBack(t *testing.T) {
	b := build(t)
	dir := t.TempDir()
	app := filepath.Join(dir, "app")
	modules := filepath.Join(app, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4000; i++ {
		name := filepath.Join(modules, fmt.Sprintf("f%05d.txt", i))
		if err := os.WriteFile(name, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := contentListing(t, dir)
	plan := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--all", "--no-shared-caches", "--plan", plan, dir)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}

	cmd := exec.Command(b.sweep, "clean", "--plan", plan)
	cmd.Dir = dir
	cmd.Env = b.commandEnv(t)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	aside := filepath.Join(app, ".node_modules.aside.1")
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
		time.Sleep(time.Millisecond)
	}
	if !seen {
		_ = cmd.Process.Kill()
		t.Fatal("the aside name never appeared")
	}
	if err := <-dead; err == nil {
		t.Fatal("the Clean finished after the aside name appeared")
	}

	scanned := b.run(t, dir, "scan", "--no-shared-caches", dir)
	if scanned.status != 1 {
		t.Fatalf("scan exit %d, stderr %q\n%s", scanned.status, scanned.stderr, scanned.stdout)
	}
	if !strings.Contains(scanned.stdout, modules) || !strings.Contains(scanned.stdout, aside) {
		t.Fatalf("the Scan did not name the leftover:\n%s", scanned.stdout)
	}

	dryLeft := b.run(t, dir, "clean", "--dry-run", "--all", "--no-shared-caches", "--plan", filepath.Join(t.TempDir(), "again.json"), dir)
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
