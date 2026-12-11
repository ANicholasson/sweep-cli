package main_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain"
)

func TestHuggingFaceModelsStayOutOfTheDefaultPick(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	models := modelCandidates(t, dir, key)
	hub := filepath.Dir(models[0])
	if !sameDir(t, filepath.Dir(models[1]), hub) {
		t.Fatalf("models are not in one cache: %s and %s", models[0], models[1])
	}
	root := at(key.Root)
	npm := cacheCandidate(t, dir, key)
	before := listing(t, dir)

	got := b.run(t, dir, "scan", "--json", root)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit status %d, stderr %q", got.status, got.stderr)
	}
	out := decode(t, got)
	var hubAdded bool
	for _, added := range out.Added {
		if sameDir(t, added, hub) {
			hubAdded = true
		}
	}
	if !hubAdded {
		t.Fatalf("added = %v, want the hub", out.Added)
	}
	var npmWhole bool
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, hub) {
			t.Errorf("the cache directory is a Candidate: %s", c.Path)
		}
		for _, skip := range []string{
			filepath.Join(hub, ".locks"),
			filepath.Join(hub, "version.txt"),
			filepath.Join(hub, "datasets--fake--set"),
		} {
			if sameDir(t, c.Path, skip) || c.Path == skip {
				t.Errorf("listed %s, which is not a model directory", c.Path)
			}
		}
		if sameDir(t, c.Path, npm) {
			npmWhole = true
			if c.Kind != domain.Cache.String() || c.Ecosystem != "Node" {
				t.Errorf("npm cache = %+v, want one Node Cache", c)
			}
		}
		if strings.HasPrefix(c.Path, npm+string(filepath.Separator)) {
			t.Errorf("the npm cache is split: %s", c.Path)
		}
	}
	if !npmWhole {
		t.Fatal("the npm cache is not one Candidate")
	}
	for _, path := range models {
		var found bool
		for _, c := range out.Candidates {
			if !sameDir(t, c.Path, path) {
				continue
			}
			found = true
			if c.Kind != domain.Models.String() || c.Ecosystem != "Hugging Face" || c.Project != "" || !strings.HasSuffix(c.Reason, ".") {
				t.Errorf("%s = %+v, want a Hugging Face model with no Project and a Reason", path, c)
			}
			if !c.Stale {
				t.Errorf("%s: Stale = false, and its files are older than 30 days", path)
			}
			onDisk := du(t, path)
			if c.Size != onDisk {
				t.Errorf("%s: Size = %d, and du -s gives %d", path, c.Size, onDisk)
			}
		}
		if !found {
			t.Errorf("%s is not listed", path)
		}
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	var hubRoot bool
	for _, r := range planned.Roots {
		if sameDir(t, r, hub) {
			hubRoot = true
		}
	}
	if !hubRoot {
		t.Errorf("Plan roots = %v, want the hub", planned.Roots)
	}
	chooseAt := strings.Index(dry.stdout, "not picked: choose it yourself\n")
	if chooseAt < 0 {
		t.Fatalf("stdout is\n%s\nwant not picked: choose it yourself", dry.stdout)
	}
	for _, path := range models {
		if planHolds(t, planned, path) {
			t.Errorf("the default Plan holds %s", path)
		}
		if strings.Contains(dry.stdout[:chooseAt], path) || !strings.Contains(dry.stdout[chooseAt:], path) {
			t.Errorf("%s is not under not picked: choose it yourself\n%s", path, dry.stdout)
		}
	}

	for _, d := range differences(before, listing(t, dir)) {
		t.Errorf("the Fixture changed: %s", d)
	}
}

func TestCleanOfOneModelLeavesTheBlobTheOtherUses(t *testing.T) {
	b := build(t)
	dir, key := b.buildFixture(t)
	b.home = filepath.Join(dir, "home")
	b.config = t.TempDir()
	models := modelCandidates(t, dir, key)
	gone, kept := models[0], models[1]
	blob, body := sharedBlobIn(t, kept, gone)
	if linkCount(t, blob) <= namesInside(t, kept, blob) {
		t.Fatalf("the blob in %s has no link outside that model", kept)
	}
	hub := filepath.Dir(kept)
	root := filepath.Join(dir, filepath.FromSlash(key.Root))
	planPath := filepath.Join(t.TempDir(), "plan.json")

	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, "--pick", gone, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if !planHolds(t, planned, gone) {
		t.Fatal("the Plan does not hold the picked model")
	}
	if planHolds(t, planned, kept) {
		t.Fatal("the Plan holds the model that was not picked")
	}

	got := b.run(t, dir, "clean", "--delete", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if _, err := os.Lstat(gone); !os.IsNotExist(err) {
		t.Fatalf("the picked model is still in place: %v", err)
	}
	if _, err := os.Lstat(hub); err != nil {
		t.Fatalf("the cache directory is gone: %v", err)
	}
	if _, err := os.Lstat(kept); err != nil {
		t.Fatalf("the model that was not picked is gone: %v", err)
	}
	after, err := os.ReadFile(blob)
	if err != nil || !bytes.Equal(after, body) {
		t.Fatalf("the blob the other model uses is %q, %v", after, err)
	}
}

func modelCandidates(t *testing.T, dir string, key answerKey) []string {
	t.Helper()
	var out []string
	for _, c := range key.Candidates {
		if c.Kind != domain.Models.String() {
			continue
		}
		out = append(out, filepath.Join(dir, filepath.FromSlash(c.Path)))
	}
	if len(out) != 2 {
		t.Fatalf("%d Models in the Answer key, want two", len(out))
	}
	return out
}

func sharedBlobIn(t *testing.T, kept, gone string) (string, []byte) {
	t.Helper()
	var files []string
	err := filepath.WalkDir(gone, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var blob string
	var body []byte
	err = filepath.WalkDir(kept, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || blob != "" {
			return err
		}
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		for _, other := range files {
			otherInfo, err := os.Stat(other)
			if err != nil {
				return err
			}
			if !os.SameFile(info, otherInfo) {
				continue
			}
			blob = p
			body, err = os.ReadFile(p)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if blob == "" {
		t.Fatal("the two models share no blob")
	}
	return blob, body
}
