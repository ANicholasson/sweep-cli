package main_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/ecosystems"
)

func TestBunCache(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	shared := at(bunCacheRel(t))
	npm := cacheCandidate(t, dir, key)
	trap := at("projects/plain/.bun/install/cache")
	before := listing(t, dir)

	got := b.run(t, dir, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	var found bool
	for _, c := range out.Candidates {
		switch {
		case sameDir(t, c.Path, shared):
			found = true
			if c.Kind != domain.Cache.String() || c.Ecosystem != "bun" || c.Project != "" || !c.Stale || !strings.HasSuffix(c.Reason, ".") {
				t.Errorf("shared cache = %+v, want one stale bun Cache with no Project", c)
			}
			if c.Size != du(t, shared) {
				t.Errorf("Size = %d, and du -s gives %d", c.Size, du(t, shared))
			}
		case strings.HasPrefix(c.Path, shared+string(filepath.Separator)):
			t.Errorf("the bun cache is split: %s", c.Path)
		case sameDir(t, c.Path, trap):
			t.Errorf("listed %s, which only looks like the bun cache", c.Path)
		}
	}
	if !found {
		t.Fatal("the bun cache is not one Candidate")
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	if planHolds(t, decodePlan(t, planPath), shared) {
		t.Errorf("the default Plan holds the bun cache: %v", planPaths(t, decodePlan(t, planPath)))
	}

	bunPlan := filepath.Join(t.TempDir(), "bun.json")
	named := b.run(t, dir, "clean", "--dry-run", "--plan", bunPlan, "--pick-caches", "bun", root)
	if named.status != 0 || named.stderr != "" {
		t.Fatalf("--pick-caches bun exit %d, stderr %q\n%s", named.status, named.stderr, named.stdout)
	}
	picked := decodePlan(t, bunPlan)
	if !planHolds(t, picked, shared) || planHolds(t, picked, npm) {
		t.Errorf("--pick-caches bun = %v, want the bun cache and not the npm cache", planPaths(t, picked))
	}
	if !strings.Contains(named.stdout, "picked: named with --pick-caches") {
		t.Errorf("stdout does not say the Ecosystem was named\n%s", named.stdout)
	}

	nodePlan := filepath.Join(t.TempDir(), "node.json")
	nodePick := b.run(t, dir, "clean", "--dry-run", "--plan", nodePlan, "--pick-caches", "Node", root)
	if nodePick.status != 0 || nodePick.stderr != "" {
		t.Fatalf("--pick-caches Node exit %d, stderr %q\n%s", nodePick.status, nodePick.stderr, nodePick.stdout)
	}
	nodePlanned := decodePlan(t, nodePlan)
	if !planHolds(t, nodePlanned, npm) || planHolds(t, nodePlanned, shared) {
		t.Errorf("--pick-caches Node = %v, want the npm cache and not the bun cache", planPaths(t, nodePlanned))
	}

	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

func bunCacheRel(t *testing.T) string {
	t.Helper()
	for _, e := range ecosystems.All() {
		if e.Name != "bun" {
			continue
		}
		for _, r := range e.Rules {
			w, ok := r.Where.(domain.InSharedCache)
			if !ok {
				continue
			}
			switch runtime.GOOS {
			case "windows":
				return "home/" + w.Windows
			case "darwin":
				return "home/" + w.MacOS
			default:
				return "home/" + w.Linux
			}
		}
	}
	t.Fatal("bun has no Shared cache")
	return ""
}
