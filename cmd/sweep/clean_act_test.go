package main_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/system/trash"
)

func TestCleanOfASharedCacheRenamesItInsideItsRoot(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.data = filepath.Join(dir, "trash-home")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	cache := answerCache(t, key, at)
	note := filepath.Join(cache, "index-v5", "a")
	before, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", cache, at(key.Root))
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	if !planHolds(t, decodePlan(t, planPath), cache) {
		t.Fatal("the Plan does not hold the Shared cache")
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if _, err := os.Lstat(cache); !os.IsNotExist(err) {
		t.Fatalf("the cache is still in place: %v", err)
	}
	parent, err := os.ReadDir(filepath.Dir(cache))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range parent {
		if strings.Contains(e.Name(), ".aside.") {
			t.Errorf("aside name %s is outside the Root", e.Name())
		}
	}
	// On macOS the trash follows HOME. This test points HOME at the Fixture
	// home, because that is where the Shared cache lives.
	trashAt := b.data
	if runtime.GOOS == "darwin" {
		trashAt = b.home
	}
	landed := trashedCopy(t, trashAt, cache)
	gotNote, err := os.ReadFile(filepath.Join(landed, "index-v5", "a"))
	if err != nil || string(gotNote) != string(before) {
		t.Errorf("the trashed cache is %q, %v", gotNote, err)
	}
}

func TestCleanOfASharedCacheRestoresItsDirectoryMode(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.data = filepath.Join(dir, "trash-home")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	cache := answerCache(t, key, at)
	note := filepath.Join(cache, "index-v5", "a")
	body, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(cache, 0o750); err != nil {
		t.Fatal(err)
	}
	before := directoryMode(t, cache)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", cache, at(key.Root))
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	if !planHolds(t, decodePlan(t, planPath), cache) {
		t.Fatal("the Plan does not hold the Shared cache")
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if _, err := os.Lstat(cache); !os.IsNotExist(err) {
		t.Fatalf("the cache is still in place: %v", err)
	}
	parent, err := os.ReadDir(filepath.Dir(cache))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range parent {
		if strings.Contains(e.Name(), ".aside.") {
			t.Errorf("aside name %s is outside the Root", e.Name())
		}
	}
	trashAt := b.data
	if runtime.GOOS == "darwin" {
		trashAt = b.home
	}
	landed := trashedCopy(t, trashAt, cache)
	if held := directoryMode(t, landed); held != before {
		t.Errorf("trashed directory mode is %#o, stat before the Clean reported %#o", held, before)
	}
	gotNote, err := os.ReadFile(filepath.Join(landed, "index-v5", "a"))
	if err != nil || string(gotNote) != string(body) {
		t.Errorf("the trashed cache is %q, %v", gotNote, err)
	}

	trashDir := filepath.Join(b.data, "Trash")
	if runtime.GOOS == "darwin" {
		trashDir = filepath.Join(b.home, ".Trash")
	}
	if err := trash.In(trashDir).Restore(filepath.Dir(cache), cache); err != nil {
		t.Fatal(err)
	}
	if after := directoryMode(t, cache); after != before {
		t.Errorf("restored mode is %#o, stat before the Clean reported %#o", after, before)
	}
	gotNote, err = os.ReadFile(note)
	if err != nil || string(gotNote) != string(body) {
		t.Errorf("restored cache is %q, %v", gotNote, err)
	}
}

func TestCleanMovesThePlanAndNothingElse(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) == 0 {
		t.Fatal("the Plan is empty")
	}
	var sum int64
	saved := map[string][]byte{}
	inPlan := map[string]bool{}
	for _, c := range key.Candidates {
		if planHolds(t, planned, at(c.Path)) {
			inPlan[c.Path] = true
		}
	}
	for _, c := range planned.Candidates {
		sum += du(t, c.Path)
		note := filepath.Join(c.Path, "fake-old", "note.txt")
		if data, err := os.ReadFile(note); err == nil {
			saved[c.Path] = data
		}
	}
	if len(saved) == 0 {
		t.Fatal("no planned Candidate held fake-old/note.txt, so a restore would show nothing")
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if strings.Contains(strings.ToLower(got.stdout), "reclaimed") {
		t.Errorf("trashed space is called reclaimed:\n%s", got.stdout)
	}
	if !strings.Contains(got.stdout, "Moved to trash: "+countPhrase(len(planned.Candidates))+", "+shown(sum)+"\n") {
		t.Errorf("stdout is\n%s\nwant the Plan's Candidates and %d bytes, which du gave", got.stdout, sum)
	}
	for _, c := range planned.Candidates {
		if _, err := os.Lstat(c.Path); !os.IsNotExist(err) {
			t.Errorf("%s is still in place: %v", c.Path, err)
		}
		landed := trashedCopy(t, b.data, c.Path)
		if data, ok := saved[c.Path]; ok {
			gotData, err := os.ReadFile(filepath.Join(landed, "fake-old", "note.txt"))
			if err != nil {
				t.Fatal(err)
			}
			if string(gotData) != string(data) {
				t.Errorf("the trashed note is %q, want %q", gotData, data)
			}
			if err := trash.Place(landed, c.Path); err != nil {
				t.Fatal(err)
			}
			again, err := os.ReadFile(filepath.Join(c.Path, "fake-old", "note.txt"))
			if err != nil || string(again) != string(data) {
				t.Errorf("restoring %s gave %q, %v", c.Path, again, err)
			}
			if err := trash.Place(c.Path, landed); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, trap := range key.Traps {
		if candidateToo(key, trap.Path) {
			continue
		}
		if _, err := os.Lstat(at(trap.Path)); err != nil {
			t.Errorf("the Trap %s did not survive: %v", trap.Path, err)
		}
	}
	for _, c := range key.Candidates {
		if inPlan[c.Path] {
			continue
		}
		if _, err := os.Lstat(at(c.Path)); err != nil {
			t.Errorf("%s was not in the Plan and is gone: %v", c.Path, err)
		}
	}
	if _, err := os.Lstat(at("projects/stale-app/package.json")); err != nil {
		t.Errorf("the Project's own file is gone: %v", err)
	}
}

func TestCleanSkipsACandidateThatChangedAndTrashesTheRest(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	b.config = t.TempDir()
	if runtime.GOOS == "darwin" {
		b.config = b.data
	}
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	projects := at(key.Root)
	writeConfig(t, b.config, "roots = ["+tomlPath(t, projects)+"]\nstale_days = 0\n")
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	planned := decodePlan(t, planPath)
	if !strings.Contains(dry.stdout, configurationFile(b.config)) {
		t.Fatalf("the dry run did not read %s\n%s", configurationFile(b.config), dry.stdout)
	}
	changed := at("projects/shifted-app/node_modules")
	if !planHolds(t, planned, changed) {
		t.Fatalf("the Plan does not hold %s", changed)
	}
	for _, c := range planned.Candidates {
		rel, err := filepath.Rel(dir, c.Path)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Errorf("the Plan holds %s, outside the Fixture", c.Path)
		}
	}
	added := filepath.Join(changed, "changed.txt")
	if err := os.WriteFile(added, []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var sum int64
	var moving int
	for _, c := range planned.Candidates {
		if sameDir(t, c.Path, changed) {
			continue
		}
		sum += du(t, c.Path)
		moving++
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if strings.Contains(strings.ToLower(got.stdout), "reclaimed") {
		t.Errorf("trashed space is called reclaimed:\n%s", got.stdout)
	}
	if !strings.Contains(got.stdout, "Fingerprint rule") || !strings.Contains(got.stdout, changed) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Fingerprint rule", got.stdout, changed)
	}
	if !strings.Contains(got.stdout, "Moved to trash: "+countPhrase(moving)+", "+shown(sum)+"\n") {
		t.Errorf("stdout is\n%s\nwant %s moved, %d bytes from du", got.stdout, countPhrase(moving), sum)
	}
	body, err := os.ReadFile(added)
	if err != nil || string(body) != "changed\n" {
		t.Errorf("the changed Candidate: %q, %v", body, err)
	}
	for _, c := range planned.Candidates {
		_, err := os.Lstat(c.Path)
		if sameDir(t, c.Path, changed) {
			if err != nil {
				t.Errorf("the Skip is gone: %v", err)
			}
			continue
		}
		if !os.IsNotExist(err) {
			t.Errorf("%s is still in place: %v", c.Path, err)
		}
		if _, err := os.Lstat(trashedCopy(t, b.data, c.Path)); err != nil {
			t.Errorf("%s is not in the trash: %v", c.Path, err)
		}
	}
	for _, trap := range key.Traps {
		if _, err := os.Lstat(at(trap.Path)); err != nil {
			t.Errorf("the Trap %s did not survive: %v", trap.Path, err)
		}
	}
}

func TestCleanSkipsWhenADirectoryAboveBecomesALink(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	app := at("projects/stale-app")
	held := app + ".held"
	if err := trash.Place(app, held); err != nil {
		t.Fatal(err)
	}
	linkTo(t, at("outside/stash-app"), app)
	precious := at("outside/stash-app/node_modules/fake-theta/index.js")
	heldNote := filepath.Join(held, "node_modules", "fake-old", "note.txt")
	beforePrecious, err := os.ReadFile(precious)
	if err != nil {
		t.Fatal(err)
	}
	beforeHeld, err := os.ReadFile(heldNote)
	if err != nil {
		t.Fatal(err)
	}

	got := b.run(t, dir, "clean", "--plan", planPath)

	afterPrecious, err := os.ReadFile(precious)
	if err != nil || string(afterPrecious) != string(beforePrecious) {
		t.Errorf("the directory the Link leads to changed: %q, %v", afterPrecious, err)
	}
	afterHeld, err := os.ReadFile(heldNote)
	if err != nil || string(afterHeld) != string(beforeHeld) {
		t.Errorf("the Candidate that was renamed aside changed: %q, %v", afterHeld, err)
	}
	if !movesToTrash() {
		if got.status != 2 || got.stdout != "" || !strings.Contains(got.stderr, "no trash") {
			t.Fatalf("exit %d, stdout %q, stderr %q, want a refusal and nothing removed", got.status, got.stdout, got.stderr)
		}
		return
	}
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	candidate := filepath.Join(app, "node_modules")
	if !strings.Contains(got.stdout, "Root rule") || !strings.Contains(got.stdout, candidate) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Root rule", got.stdout, candidate)
	}
	if strings.Contains(got.stdout, "Moved to trash: 1") {
		t.Errorf("a Candidate was moved:\n%s", got.stdout)
	}
}

func TestCleanRefusesAPlanPathThatIsNotClean(t *testing.T) {
	b := build(t)
	dir, _ := b.buildFixture(t)
	b.data = filepath.Join(t.TempDir(), "trash-home")
	root := filepath.Join(dir, "projects")
	sep := string(filepath.Separator)
	outside := filepath.Join(t.TempDir(), "deep")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "a")
	if err := os.Symlink(outside, link); err != nil && runtime.GOOS == "windows" {
		out, jerr := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput()
		if jerr != nil {
			t.Fatalf("mklink /J: %v: %s", jerr, out)
		}
	} else if err != nil {
		t.Fatal(err)
	}
	dirty := root + sep + "a" + sep + ".." + sep + "tracked-app" + sep + "node_modules"
	tracked := filepath.Join(root, "tracked-app", "node_modules", "fake-gamma", "index.js")
	kept, err := os.ReadFile(tracked)
	if err != nil {
		t.Fatal(err)
	}
	before := listing(t, dir)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	body := fmt.Sprintf("{\"version\":1,\"roots\":[%q],\"candidates\":[{\"path\":%q,\"fingerprint\":{\"identity\":{\"volume\":1,\"file\":1},\"entries\":1,\"size\":1,\"newest\":\"2026-01-01T00:00:00Z\"}}]}\n", root, dirty)
	if err := os.WriteFile(planPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 2 || got.stdout != "" || !strings.Contains(got.stderr, dirty) {
		t.Fatalf("exit %d, stdout %q, stderr %q, want a refusal that names %s", got.status, got.stdout, got.stderr, dirty)
	}
	again, err := os.ReadFile(tracked)
	if err != nil || string(again) != string(kept) {
		t.Errorf("the tracked file changed: %q, %v", again, err)
	}
	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

func TestCleanFollowsALinkAboveTheRoot(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, _ := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	link := filepath.Join(t.TempDir(), "fx")
	linkTo(t, dir, link)
	cwd := filepath.Join(link, "projects", "web-app")
	b.pwd = cwd
	candidate := filepath.Join(cwd, "node_modules")
	note := filepath.Join(candidate, "fake-alpha", "index.js")
	saved, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, cwd, "clean", "--dry-run", "--plan", planPath, "--pick", "node_modules")
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Roots) != 1 || planned.Roots[0] != cwd {
		t.Fatalf("roots = %q, want the spelled Root %s", planned.Roots, cwd)
	}
	if len(planned.Candidates) != 1 || planned.Candidates[0].Path != candidate {
		t.Fatalf("candidates = %+v, want %s", planned.Candidates, candidate)
	}
	got := b.run(t, cwd, "clean", "--plan", planPath)
	if got.status != 0 || strings.Contains(got.stdout, "not a directory") || strings.Contains(got.stderr, "not a directory") {
		t.Fatalf("exit %d, stdout %q, stderr %q, want the Candidate moved", got.status, got.stdout, got.stderr)
	}
	if strings.Contains(strings.ToLower(got.stdout), "reclaimed") || !strings.Contains(got.stdout, "Moved to trash: 1") {
		t.Errorf("stdout is\n%s", got.stdout)
	}
	if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
		t.Fatalf("the Candidate is still in place: %v", err)
	}
	landed := trashedCopy(t, b.data, candidate)
	gotNote, err := os.ReadFile(filepath.Join(landed, "fake-alpha", "index.js"))
	if err != nil || string(gotNote) != string(saved) {
		t.Fatalf("the trashed file is %q, %v", gotNote, err)
	}
	if err := trash.Place(landed, candidate); err != nil {
		t.Fatal(err)
	}
	back, err := os.ReadFile(note)
	if err != nil || string(back) != string(saved) {
		t.Errorf("putting the Candidate back gave %q, %v", back, err)
	}
}

func TestCleanFollowsALinkAboveTheTrash(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	real := filepath.Join(t.TempDir(), "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	linkTo(t, real, link)
	b.data = link
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	note := at("projects/stale-app/node_modules/fake-old/note.txt")
	saved, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, at(key.Root))
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 0 || strings.Contains(got.stdout, "not a directory") || strings.Contains(got.stderr, "not a directory") {
		t.Fatalf("exit %d, stdout %q, stderr %q, want the Candidate moved through the Link", got.status, got.stdout, got.stderr)
	}
	stale := at("projects/stale-app/node_modules")
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Fatalf("the Candidate is still in place: %v", err)
	}
	landed := trashedCopy(t, real, stale)
	gotNote, err := os.ReadFile(filepath.Join(landed, "fake-old", "note.txt"))
	if err != nil || string(gotNote) != string(saved) {
		t.Fatalf("the trashed note is %q, %v", gotNote, err)
	}
	if err := trash.Place(landed, stale); err != nil {
		t.Fatal(err)
	}
	back, err := os.ReadFile(note)
	if err != nil || string(back) != string(saved) {
		t.Errorf("putting the Candidate back gave %q, %v", back, err)
	}
}

func TestCleanRefusesAMalformedPlan(t *testing.T) {
	b := build(t)
	dir, _ := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	if err := os.MkdirAll(b.data, 0o755); err != nil {
		t.Fatal(err)
	}
	before := listing(t, dir)
	for _, body := range []string{
		"{}\n",
		"{\"version\":2,\"roots\":[],\"candidates\":[]}\n",
		"{\"version\":1,\"roots\":[],\"candidates\":[],\"extra\":true}\n",
		"not a plan\n",
		"{\"version\":1,\"roots\":[],\"candidates\":[]}garbage\n",
	} {
		planPath := filepath.Join(t.TempDir(), "plan.json")
		if err := os.WriteFile(planPath, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		got := b.run(t, dir, "clean", "--plan", planPath)
		if got.status != 2 || got.stdout != "" {
			t.Fatalf("plan %s: exit %d, stdout %q, stderr %q, want a refusal", body, got.status, got.stdout, got.stderr)
		}
		if !strings.Contains(got.stderr, "malformed") && !strings.Contains(got.stderr, "version") {
			t.Errorf("stderr = %q, want the Plan refused", got.stderr)
		}
		if strings.Contains(body, "garbage") && !strings.Contains(got.stderr, "malformed") {
			t.Errorf("stderr = %q, want a Plan with trailing text refused as malformed", got.stderr)
		}
	}
	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

func TestCleanLeavesACandidateTheTrashRefuses(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	if runtime.GOOS == "darwin" {
		// HOME has to be a directory so the dry run can read the
		// configuration. The trash itself is a file, so the move fails.
		home := filepath.Join(dir, "trash-home")
		if err := os.MkdirAll(home, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, ".Trash"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		b.config = home
		b.data = home
	} else {
		blocker := filepath.Join(dir, "not-a-directory")
		if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		b.data = blocker
	}
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, at(key.Root))
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	planned := decodePlan(t, planPath)
	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if strings.Contains(strings.ToLower(got.stdout), "reclaimed") || !strings.Contains(got.stdout, "Failed\n") {
		t.Errorf("stdout is\n%s\nwant a failure and no reclaimed space", got.stdout)
	}
	for _, c := range planned.Candidates {
		if _, err := os.Lstat(c.Path); err != nil {
			t.Errorf("%s is gone after the trash refused it: %v", c.Path, err)
		}
	}
	for _, trap := range key.Traps {
		if _, err := os.Lstat(at(trap.Path)); err != nil {
			t.Errorf("the Trap %s did not survive: %v", trap.Path, err)
		}
	}
}

func TestCleanSkipsAWorktreeThatGainsAnUncommittedChange(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	kept := at("projects/work-app/kept")
	root := at(key.Root)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", kept, "--kind", "Worktree", root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) != 1 || !sameDir(t, planned.Candidates[0].Path, kept) {
		t.Fatalf("Plan paths = %v, want only %s", planPaths(t, planned), kept)
	}
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Git rule") || !strings.Contains(got.stdout, kept) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Git rule", got.stdout, kept)
	}
	if strings.Contains(got.stdout, "Fingerprint rule") {
		t.Errorf("stdout is\n%s\nwant the Git rule, which is checked first", got.stdout)
	}
	body, err := os.ReadFile(filepath.Join(kept, "src.txt"))
	if err != nil || string(body) != "changed\n" {
		t.Errorf("the uncommitted file is %q, %v", body, err)
	}
	if _, err := os.Lstat(at("projects/stale-app/node_modules")); err != nil {
		t.Errorf("a Candidate that was not in the Plan was moved: %v", err)
	}
}

func TestCleanSkipsAWorktreeLockedAfterThePlan(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	repo := filepath.Join(dir, "projects", "work-app")
	kept := filepath.Join(repo, "kept")
	root := filepath.Join(dir, filepath.FromSlash(key.Root))
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", kept, "--kind", "Worktree", root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) != 1 || !sameDir(t, planned.Candidates[0].Path, kept) {
		t.Fatalf("Plan paths = %v, want only %s", planPaths(t, planned), kept)
	}
	gitCmd(t, repo, "worktree", "lock", "--reason", "leave it", "kept")
	lock := filepath.Join(repo, ".git", "worktrees", "kept", "locked")
	before, err := os.ReadFile(lock)
	if err != nil || len(before) == 0 {
		t.Fatalf("the lock is %q, %v", before, err)
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Git rule") || !strings.Contains(got.stdout, kept) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Git rule", got.stdout, kept)
	}
	if strings.Contains(got.stdout, "Fingerprint rule") {
		t.Errorf("stdout is\n%s\nwant the Git rule, which is checked first", got.stdout)
	}
	body, err := os.ReadFile(filepath.Join(kept, "src.txt"))
	if err != nil || string(body) != "fn main() {}\n" {
		t.Errorf("the worktree file is %q, %v", body, err)
	}
	after, err := os.ReadFile(lock)
	if err != nil || string(after) != string(before) {
		t.Errorf("the lock is %q, %v", after, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "projects", "stale-app", "node_modules")); err != nil {
		t.Errorf("a Candidate that was not in the Plan was moved: %v", err)
	}
}

func TestCleanSkipsAWorktreeAfterCachedRemoval(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	kept := filepath.Join(dir, "projects", "work-app", "kept")
	root := filepath.Join(dir, filepath.FromSlash(key.Root))
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", kept, "--kind", "Worktree", root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	gitCmd(t, kept, "rm", "-r", "--cached", ".")
	body, err := os.ReadFile(filepath.Join(kept, "src.txt"))
	if err != nil || string(body) == "" {
		t.Fatalf("cached removal removed the file: %q, %v", body, err)
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Git rule") || !strings.Contains(got.stdout, kept) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Git rule", got.stdout, kept)
	}
	if strings.Contains(got.stdout, "Fingerprint rule") {
		t.Errorf("stdout is\n%s\nwant the Git rule", got.stdout)
	}
	if _, err := os.Lstat(kept); err != nil {
		t.Errorf("the worktree was removed: %v", err)
	}
}

func TestCleanSkipsAWorktreeWhoseIndexHidesAnEdit(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	kept := filepath.Join(dir, "projects", "work-app", "kept")
	root := filepath.Join(dir, filepath.FromSlash(key.Root))
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", kept, "--kind", "Worktree", root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	gitCmd(t, kept, "update-index", "--skip-worktree", "src.txt")
	if err := os.WriteFile(filepath.Join(kept, "src.txt"), []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dir, "projects", "work-app", ".git", "worktrees", "kept", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Git rule") || strings.Contains(got.stdout, "Fingerprint rule") {
		t.Errorf("stdout is\n%s\nwant a Skip under the Git rule", got.stdout)
	}
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("the index changed")
	}
	body, err := os.ReadFile(filepath.Join(kept, "src.txt"))
	if err != nil || string(body) != "edited\n" {
		t.Errorf("the edit is %q, %v", body, err)
	}
}

func TestRestoringATrashedWorktreeLeavesGitWorking(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, key := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	kept := at("projects/work-app/kept")
	root := at(key.Root)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", kept, "--kind", "Worktree", root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}

	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if strings.Contains(strings.ToLower(got.stdout), "reclaimed") || !strings.Contains(got.stdout, "Moved to trash:") {
		t.Errorf("stdout is\n%s\nwant the worktree moved to the trash", got.stdout)
	}
	if _, err := os.Lstat(kept); !os.IsNotExist(err) {
		t.Fatalf("the worktree is still in place: %v", err)
	}
	for _, trap := range []string{"projects/work-app/dirty", "projects/work-app/loose", "projects/work-app/lost", "projects/work-app/src.txt"} {
		if _, err := os.Lstat(at(trap)); err != nil {
			t.Errorf("the Trap %s did not survive: %v", trap, err)
		}
	}
	landed := trashedCopy(t, b.data, kept)
	if err := trash.Place(landed, kept); err != nil {
		t.Fatal(err)
	}
	out, code := gitStatus(t, kept)
	if code != 0 || out != "" {
		t.Fatalf("git status exit %d\n%s", code, out)
	}
}

func gitStatus(t *testing.T, dir string) (string, int) {
	t.Helper()
	cmd := exec.Command("git", "status", "--porcelain=v1")
	cmd.Dir = dir
	env := []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "LC_ALL=C"}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		env = append(env, v)
	}
	cmd.Env = env
	out, err := cmd.Output()
	if err == nil {
		return string(out), 0
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return string(exit.Stderr), exit.ExitCode()
}

func trashedCopy(t *testing.T, dataHome, original string) string {
	t.Helper()
	info := filepath.Join(dataHome, "Trash", "info")
	files := filepath.Join(dataHome, "Trash", "files")
	if runtime.GOOS == "darwin" {
		info = filepath.Join(dataHome, ".Trash", ".info")
		files = filepath.Join(dataHome, ".Trash")
	}
	entries, err := os.ReadDir(info)
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(original)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(info, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if recordedPath(string(data), abs) {
			return filepath.Join(files, strings.TrimSuffix(e.Name(), ".trashinfo"))
		}
	}
	t.Fatalf("%s is not in the trash", original)
	return ""
}

// recordedPath reports whether a trash info file names abs. The Path line
// percent-encodes bytes outside the unreserved set, so a Windows path is
// not stored as its raw spelling.
func recordedPath(data, abs string) bool {
	for _, line := range strings.Split(data, "\n") {
		rest, ok := strings.CutPrefix(line, "Path=")
		if !ok {
			continue
		}
		got, err := percentDecode(rest)
		if err == nil && got == abs {
			return true
		}
	}
	return false
}

func percentDecode(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", os.ErrInvalid
		}
		n, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			return "", err
		}
		b.WriteByte(byte(n))
		i += 2
	}
	return b.String(), nil
}

func linkTo(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err == nil {
		return
	}
	if runtime.GOOS != "windows" {
		t.Fatal(err)
	}
	out, jerr := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if jerr != nil {
		if os.Getenv("CI") == "" {
			t.Skipf("this account may not make a Link: %v", err)
		}
		t.Fatalf("mklink /J: %v: %s", jerr, out)
	}
}
