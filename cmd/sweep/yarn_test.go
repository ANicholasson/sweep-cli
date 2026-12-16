package main_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/ecosystems"
)

func TestYarnCaches(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	shared := at(yarnCacheRel(t))
	stale := at("projects/stale-app/.yarn/cache")
	recent := at("projects/recent-app/.yarn/cache")
	staleModules := at("projects/stale-app/node_modules")
	npm := cacheCandidate(t, dir, key)
	before := listing(t, dir)

	got := b.run(t, dir, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	var sharedFound bool
	for _, c := range out.Candidates {
		switch {
		case sameDir(t, c.Path, shared):
			sharedFound = true
			if c.Kind != domain.Cache.String() || c.Ecosystem != "yarn" || c.Project != "" || !c.Stale || !strings.HasSuffix(c.Reason, ".") {
				t.Errorf("shared cache = %+v, want one stale yarn Cache with no Project", c)
			}
			if c.Size != du(t, shared) {
				t.Errorf("shared Size = %d, and du -s gives %d", c.Size, du(t, shared))
			}
		case strings.HasPrefix(c.Path, shared+string(filepath.Separator)):
			t.Errorf("the yarn cache is split: %s", c.Path)
		case sameDir(t, c.Path, stale):
			project := at("projects/stale-app")
			if c.Kind != domain.Cache.String() || c.Ecosystem != "yarn" || !sameDir(t, c.Project, project) || !c.Stale {
				t.Errorf("project cache = %+v, want a stale yarn Cache of %s", c, project)
			}
			if c.Size != du(t, stale) {
				t.Errorf("project Size = %d, and du -s gives %d", c.Size, du(t, stale))
			}
		case sameDir(t, c.Path, recent):
			if c.Ecosystem != "yarn" || c.Stale {
				t.Errorf("recent project cache = %+v, want a yarn Cache that is not Stale", c)
			}
		}
		for _, skip := range []string{
			at("projects/stale-app/.yarn/releases"),
			at("projects/stale-app/.yarn/plugins"),
			at("projects/stale-app/.yarn/unplugged"),
			at("projects/plain/.yarn/cache"),
			at("home/.yarn/berry/cache"),
			filepath.Join(dir, filepath.FromSlash(yarnLookalikeRel())),
		} {
			if sameDir(t, c.Path, skip) {
				t.Errorf("listed %s, which yarn did not write as a cache", c.Path)
			}
		}
	}
	if !sharedFound {
		t.Fatal("the shared yarn cache is not one Candidate")
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if !planHolds(t, planned, stale) || !planHolds(t, planned, staleModules) {
		t.Errorf("the default Plan does not hold the Stale project cache and node_modules: %v", planPaths(t, planned))
	}
	if planHolds(t, planned, shared) || planHolds(t, planned, recent) || planHolds(t, planned, npm) {
		t.Errorf("the default Plan holds a cache it should leave: %v", planPaths(t, planned))
	}

	yarnPlan := filepath.Join(t.TempDir(), "yarn.json")
	named := b.run(t, dir, "clean", "--dry-run", "--plan", yarnPlan, "--pick-caches", "yarn", root)
	if named.status != 0 || named.stderr != "" {
		t.Fatalf("--pick-caches yarn exit %d, stderr %q\n%s", named.status, named.stderr, named.stdout)
	}
	picked := decodePlan(t, yarnPlan)
	if !planHolds(t, picked, shared) || planHolds(t, picked, npm) {
		t.Errorf("--pick-caches yarn = %v, want the yarn cache and not the npm cache", planPaths(t, picked))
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
		t.Errorf("--pick-caches Node = %v, want the npm cache and not the yarn cache", planPaths(t, nodePlanned))
	}
	if !planHolds(t, nodePlanned, stale) {
		t.Errorf("--pick-caches Node left out the Stale project cache, which follows node_modules")
	}

	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

func yarnCacheRel(t *testing.T) string {
	t.Helper()
	for _, e := range ecosystems.All() {
		if e.Name != "yarn" {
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
	t.Fatal("yarn has no Shared cache")
	return ""
}

func yarnLookalikeRel() string {
	switch runtime.GOOS {
	case "windows":
		return "projects/plain/Cache"
	case "darwin":
		return "projects/plain/Yarn"
	default:
		return "projects/plain/yarn"
	}
}
