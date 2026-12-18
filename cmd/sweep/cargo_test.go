package main_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/ecosystems"
)

func TestCargoRegistry(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	shared := at(cargoRegistryRel(t))
	npm := cacheCandidate(t, dir, key)
	target := at("projects/rust-app/target")
	trap := at("projects/plain/.cargo/registry")
	decoy := t.TempDir()
	if err := os.MkdirAll(filepath.Join(decoy, "registry", "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(decoy, "registry", "src", "crate.tgz"), []byte("elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CARGO_HOME", decoy)
	before := listing(t, dir)

	got := b.run(t, dir, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	var found, targetFound bool
	for _, c := range out.Candidates {
		switch {
		case sameDir(t, c.Path, shared):
			found = true
			if c.Kind != domain.Cache.String() || c.Ecosystem != "Cargo" || c.Project != "" || !c.Stale || !strings.HasSuffix(c.Reason, ".") {
				t.Errorf("shared cache = %+v, want one stale Cargo Cache with no Project", c)
			}
			if c.Size != du(t, shared) {
				t.Errorf("Size = %d, and du -s gives %d", c.Size, du(t, shared))
			}
		case strings.HasPrefix(c.Path, shared+string(filepath.Separator)):
			t.Errorf("the cargo registry is split: %s", c.Path)
		case sameDir(t, c.Path, target):
			targetFound = true
			if c.Kind != domain.BuildOutput.String() || c.Ecosystem != "Cargo" {
				t.Errorf("target = %+v, want Build output of Cargo", c)
			}
		case sameDir(t, c.Path, trap):
			t.Errorf("listed %s, which only looks like the cargo registry", c.Path)
		case strings.HasPrefix(c.Path, decoy+string(filepath.Separator)) || sameDir(t, c.Path, decoy):
			t.Errorf("listed %s from CARGO_HOME", c.Path)
		}
		for _, skip := range []string{
			at("home/.cargo"),
			at("home/.cargo/bin"),
			at("home/.cargo/git"),
			at("home/.cargo/config.toml"),
			at("home/.cargo/vendor"),
		} {
			if sameDir(t, c.Path, skip) {
				t.Errorf("listed %s, which the registry leaves in place", c.Path)
			}
		}
	}
	if !found {
		t.Fatal("the cargo registry is not one Candidate")
	}
	if !targetFound {
		t.Fatal("target beside Cargo.toml is not a Candidate")
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	if planHolds(t, decodePlan(t, planPath), shared) {
		t.Errorf("the default Plan holds the cargo registry: %v", planPaths(t, decodePlan(t, planPath)))
	}

	cargoPlan := filepath.Join(t.TempDir(), "cargo.json")
	named := b.run(t, dir, "clean", "--dry-run", "--plan", cargoPlan, "--pick-caches", "cargo", root)
	if named.status != 0 || named.stderr != "" {
		t.Fatalf("--pick-caches cargo exit %d, stderr %q\n%s", named.status, named.stderr, named.stdout)
	}
	picked := decodePlan(t, cargoPlan)
	if !planHolds(t, picked, shared) || planHolds(t, picked, npm) {
		t.Errorf("--pick-caches cargo = %v, want the cargo registry and not the npm cache", planPaths(t, picked))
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
		t.Errorf("--pick-caches Node = %v, want the npm cache and not the cargo registry", planPaths(t, nodePlanned))
	}

	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

func TestAStaleTargetStaysInTheDefaultPick(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	home := filepath.Join(top, "home")
	project := filepath.Join(top, "rust-app")
	registry := filepath.Join(home, ".cargo", "registry")
	target := filepath.Join(project, "target")
	for _, p := range []string{
		filepath.Join(registry, "src", "example", "crate.tgz"),
		filepath.Join(project, "src", "main.rs"),
		filepath.Join(target, "debug", "lib.rlib"),
		filepath.Join(project, "Cargo.toml"),
	} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("synthetic\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-60 * 24 * time.Hour)
	for _, p := range []string{filepath.Join(project, "Cargo.toml"), filepath.Join(project, "src", "main.rs"), filepath.Join(registry, "src", "example", "crate.tgz")} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	b.home = home
	b.config = t.TempDir()

	got := b.run(t, top, "scan", "--json", project)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	var sawTarget, sawRegistry bool
	for _, c := range out.Candidates {
		switch {
		case sameDir(t, c.Path, target):
			sawTarget = true
			if c.Kind != domain.BuildOutput.String() || c.Ecosystem != "Cargo" || !c.Stale || !sameDir(t, c.Project, project) {
				t.Errorf("target = %+v, want a stale Cargo Build output of the project", c)
			}
		case sameDir(t, c.Path, registry):
			sawRegistry = true
			if c.Kind != domain.Cache.String() || c.Ecosystem != "Cargo" || c.Project != "" || !c.Stale {
				t.Errorf("registry = %+v, want a stale Cargo Cache with no Project", c)
			}
		}
	}
	if !sawTarget || !sawRegistry {
		t.Fatalf("target found %v, registry found %v", sawTarget, sawRegistry)
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, top, "clean", "--dry-run", "--plan", planPath, project)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if !planHolds(t, planned, target) || planHolds(t, planned, registry) {
		t.Errorf("default Plan = %v, want the stale target and not the registry", planPaths(t, planned))
	}
}

func TestALinkOnTheWayToTheCargoRegistryIsNotFollowed(t *testing.T) {
	b := build(t)
	b.config = t.TempDir()
	root := t.TempDir()

	linkedParent := t.TempDir()
	realCargo := filepath.Join(t.TempDir(), "cargo-real")
	writeCargoCrate(t, filepath.Join(realCargo, "registry"))
	linkTo(t, realCargo, filepath.Join(linkedParent, ".cargo"))
	b.home = linkedParent
	parent := b.run(t, root, "scan", "--json", root)
	if parent.status != 0 || parent.stderr != "" {
		t.Fatalf("linked .cargo exit %d, stderr %q", parent.status, parent.stderr)
	}
	if n := len(decode(t, parent).Candidates); n != 0 || cargoListed(t, decode(t, parent), filepath.Join(realCargo, "registry")) {
		t.Errorf("a Link .cargo was followed, %d Candidates:\n%s", n, parent.stdout)
	}

	linkedRegistry := t.TempDir()
	realRegistry := filepath.Join(t.TempDir(), "registry-real")
	writeCargoCrate(t, realRegistry)
	if err := os.MkdirAll(filepath.Join(linkedRegistry, ".cargo"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkTo(t, realRegistry, filepath.Join(linkedRegistry, ".cargo", "registry"))
	b.home = linkedRegistry
	reg := b.run(t, root, "scan", "--json", root)
	if reg.status != 0 || reg.stderr != "" {
		t.Fatalf("linked registry exit %d, stderr %q", reg.status, reg.stderr)
	}
	if n := len(decode(t, reg).Candidates); n != 0 || cargoListed(t, decode(t, reg), realRegistry) {
		t.Errorf("a Link registry was followed, %d Candidates:\n%s", n, reg.stdout)
	}
}

func TestATrackedFileKeepsTheCargoRegistry(t *testing.T) {
	b := build(t)
	home := t.TempDir()
	registry := filepath.Join(home, ".cargo", "registry")
	writeCargoCrate(t, registry)
	gitCmd(t, registry, "init", "-q", "-b", "main")
	gitCmd(t, registry, "add", "src/example/crate.tgz")
	gitCmd(t, registry, "commit", "-qm", "track a crate")
	b.home = home
	b.config = t.TempDir()
	root := t.TempDir()

	got := b.run(t, root, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	if cargoListed(t, decode(t, got), registry) {
		t.Errorf("a registry git tracks is a Candidate:\n%s", got.stdout)
	}
}

func writeCargoCrate(t *testing.T, registry string) {
	t.Helper()
	crate := filepath.Join(registry, "src", "example", "crate.tgz")
	if err := os.MkdirAll(filepath.Dir(crate), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(crate, []byte("synthetic cargo registry\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func cargoListed(t *testing.T, out scanJSON, registry string) bool {
	t.Helper()
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, registry) || strings.HasPrefix(c.Path, registry+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func cargoRegistryRel(t *testing.T) string {
	t.Helper()
	for _, e := range ecosystems.All() {
		if e.Name != "Cargo" {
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
	t.Fatal("Cargo has no Shared cache")
	return ""
}
