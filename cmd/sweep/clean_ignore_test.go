package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCleanOfAnOldPlanLeavesAnIgnorePath is the command-line case: a Plan
// written before an Ignore path was added must not take that path.
func TestCleanOfAnOldPlanLeavesAnIgnorePath(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	top := t.TempDir()
	b.config = filepath.Join(top, "config")
	b.data = filepath.Join(top, "trash")
	writeOldProject(t, top)
	app := filepath.Join(top, "app")
	candidate := filepath.Join(app, "node_modules")
	planPath := filepath.Join(top, "plan.json")

	dry := b.run(t, top, "clean", "--dry-run", "--all", "--no-shared-caches", "--plan", planPath, "app")
	if dry.status != 0 || dry.stderr != "" || !strings.Contains(dry.stdout, "1 Candidate in the Plan") {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	writeConfig(t, b.config, "ignore = ["+tomlPath(t, candidate)+"]\n")
	scanned := b.run(t, top, "scan", "--no-shared-caches", "app")
	if scanned.status != 0 || scanned.stderr != "" || !strings.Contains(scanned.stdout, "No Candidates.") {
		t.Fatalf("scan exit %d, stderr %q\n%s", scanned.status, scanned.stderr, scanned.stdout)
	}

	before := listing(t, app)
	got := b.run(t, top, "clean", "--plan", planPath)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Withheld") || !strings.Contains(got.stdout, candidate) {
		t.Fatalf("stdout is\n%s\nwant the Candidate withheld with %s", got.stdout, candidate)
	}
	if strings.Contains(got.stdout, "Moved to trash: 1") {
		t.Fatalf("stdout is\n%s\nwant nothing moved", got.stdout)
	}
	for _, d := range differences(before, listing(t, app)) {
		t.Errorf("the Candidate changed: %s", d)
	}

	again := b.run(t, top, "clean", "--plan", planPath, "--delete")
	if again.status != 1 || again.stderr != "" || !strings.Contains(again.stdout, "Withheld") {
		t.Fatalf("delete exit %d, stderr %q\n%s", again.status, again.stderr, again.stdout)
	}
	for _, d := range differences(before, listing(t, app)) {
		t.Errorf("delete changed the Candidate: %s", d)
	}
}

func TestCleanLeavesACandidateBeneathOrHoldingAnIgnorePath(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	for _, tc := range []struct {
		name string
		rel  string
	}{
		{name: "beneath", rel: "app"},
		{name: "holds", rel: "app/node_modules/keep"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := build(t)
			top := t.TempDir()
			b.config = filepath.Join(top, "config")
			b.data = filepath.Join(top, "trash")
			writeOldProject(t, top)
			app := filepath.Join(top, "app")
			candidate := filepath.Join(app, "node_modules")
			kept := filepath.Join(top, filepath.FromSlash(tc.rel))
			planPath := filepath.Join(t.TempDir(), "plan.json")
			dry := b.run(t, top, "clean", "--dry-run", "--all", "--no-shared-caches", "--plan", planPath, top)
			if dry.status != 0 || dry.stderr != "" {
				t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
			}
			writeConfig(t, b.config, "ignore = ["+tomlPath(t, kept)+"]\n")
			before := listing(t, candidate)
			got := b.run(t, top, "clean", "--plan", planPath)
			if got.status != 1 || got.stderr != "" {
				t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
			}
			if !strings.Contains(got.stdout, "Withheld") || !strings.Contains(got.stdout, candidate) || !strings.Contains(got.stdout, kept) {
				t.Fatalf("stdout is\n%s\nwant %s withheld by %s", got.stdout, candidate, kept)
			}
			for _, d := range differences(before, listing(t, candidate)) {
				t.Errorf("the Candidate changed: %s", d)
			}
			other := filepath.Join(top, "other", "node_modules")
			if _, err := os.Lstat(other); !os.IsNotExist(err) {
				t.Fatalf("the other Candidate is still in place: %v", err)
			}
		})
	}
}

func TestCleanStopsWhenTheConfigurationIsRejected(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	b.config = filepath.Join(top, "config")
	b.data = filepath.Join(top, "trash")
	writeOldProject(t, top)
	app := filepath.Join(top, "app")
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, top, "clean", "--dry-run", "--all", "--no-shared-caches", "--plan", planPath, "app")
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	file := writeConfig(t, b.config, "not_a_key = true\n")
	before := listing(t, app)
	got := b.run(t, top, "clean", "--plan", planPath)
	if got.status != 2 || got.stdout != "" || !strings.Contains(got.stderr, file) || !strings.Contains(got.stderr, `"not_a_key"`) {
		t.Fatalf("exit %d, stdout %q, stderr %q, want 2 naming %s and not_a_key", got.status, got.stdout, got.stderr, file)
	}
	for _, d := range differences(before, listing(t, app)) {
		t.Errorf("a rejected Configuration changed the tree: %s", d)
	}
}

func TestTheScreenReadsTheConfigurationBeforeItCleans(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	top := t.TempDir()
	work := filepath.Join(top, "work")
	b.config = filepath.Join(top, "config")
	b.data = filepath.Join(top, "trash")
	writeOldProject(t, work)
	candidate := filepath.Join(work, "app", "node_modules")
	env := b.commandEnv(t)

	session := startTerminal(t, b.sweep, work, env)
	t.Cleanup(session.close)
	session.waitFor(t, "enter review")
	session.send(t, []byte{'\r'})
	session.waitFor(t, "will be moved to trash")
	writeConfig(t, b.config, "ignore = ["+tomlPath(t, candidate)+"]\n")
	before := listing(t, candidate)
	session.send(t, []byte("y"))
	outcome := session.waitFor(t, "Withheld")
	if !strings.Contains(outcome, candidate) {
		t.Fatalf("outcome is\n%s\nwant %s", outcome, candidate)
	}
	session.send(t, []byte("q"))
	if code := session.finish(t); code != 1 {
		t.Fatalf("screen exit %d, want 1\n%s", code, outcome)
	}
	for _, d := range differences(before, listing(t, candidate)) {
		t.Errorf("the screen changed the Candidate: %s", d)
	}
}
