package clean_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
	"github.com/ANicholasson/sweep-cli/internal/domain/ecosystems"
	"github.com/ANicholasson/sweep-cli/internal/domain/plan"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/sweeptest"
)

func TestAChangeToTheMovedTreeIsMovedBack(t *testing.T) {
	// The binary cannot show this. The change has to land after the rename
	// and before the re-check, inside one run. The wrapper around RenameAside
	// is the only place that gap can be changed.
	for _, how := range []clean.Removal{clean.ToTrash, clean.ToDelete} {
		t.Run(howName(how), func(t *testing.T) {
			files, built := planned(t)
			app := pick(t, built, "/app/node_modules")
			bin := sweeptest.NewTrash(files)
			when := time.Unix(50, 0).UTC()
			saw := false
			wrapped := afterAside{Trash: bin, run: func(held, _ string) {
				files.TouchAt(held+"/keep.txt", when)
				saw = true
			}}

			got := clean.Run(files, sweeptest.Git{}, wrapped, one(built, app), how, nil)

			if !saw {
				t.Fatal("the change never landed")
			}
			if len(got.Trashed) != 0 || len(got.Deleted) != 0 || len(got.Failed) != 0 || len(bin.Moved) != 0 {
				t.Fatalf("trashed %v deleted %v failed %v moved %v", got.Trashed, got.Deleted, got.Failed, bin.Moved)
			}
			if len(got.Skipped) != 1 || got.Skipped[0].Path != app.Path || got.Skipped[0].Rule != clean.Fingerprint {
				t.Fatalf("skipped %+v", got.Skipped)
			}
			names := namesIn(t, files, app.Path)
			if !containsName(names, "keep.txt") {
				t.Fatalf("the Candidate came back as %v", names)
			}
			gotTime, err := files.Modified(app.Path + "/keep.txt")
			if err != nil {
				t.Fatal(err)
			}
			if !gotTime.Equal(when) {
				t.Errorf("keep.txt time = %s, want %s", gotTime, when)
			}
		})
	}
}

func TestAChangeToTheOriginalPathIsNotTheMovedTree(t *testing.T) {
	// The binary cannot show this. The new tree has to appear at the
	// original path after the rename and before the re-check, inside one
	// run. The wrapper around RenameAside is the only place that gap can
	// be changed.
	for _, how := range []clean.Removal{clean.ToTrash, clean.ToDelete} {
		t.Run(howName(how), func(t *testing.T) {
			files, built := planned(t)
			app := pick(t, built, "/app/node_modules")
			bin := sweeptest.NewTrash(files)
			wrapped := afterAside{Trash: bin, run: func(_, path string) {
				files.PlantFile(path)
			}}

			got := clean.Run(files, sweeptest.Git{}, wrapped, one(built, app), how, nil)

			if len(got.Failed) != 0 || len(got.Skipped) != 0 {
				t.Fatalf("failed %+v skipped %+v", got.Failed, got.Skipped)
			}
			if how == clean.ToDelete {
				if len(got.Deleted) != 1 {
					t.Fatalf("deleted %+v", got.Deleted)
				}
			} else if len(got.Trashed) != 1 || !moved(bin, app.Path) {
				t.Fatalf("trashed %+v moved %v", got.Trashed, bin.Moved)
			}
			space, err := files.Space(app.Path)
			if err != nil {
				t.Fatal(err)
			}
			if space.Bytes != 512 {
				t.Errorf("the path taken after the rename has %d bytes, want the planted file", space.Bytes)
			}
			if _, err := files.List(app.Path + "/keep.txt"); err == nil {
				t.Fatal("the moved tree is still at its path")
			}
		})
	}
}

func TestMoveBackDoesNotReplaceAPathTakenAfterTheRename(t *testing.T) {
	// The binary cannot show this. The moved tree has to change, and the
	// original path has to be taken, after the rename and before the
	// re-check, inside one run. The wrapper around RenameAside is the only
	// place that gap can be changed.
	files, built := planned(t)
	app := pick(t, built, "/app/node_modules")
	bin := sweeptest.NewTrash(files)
	var held string
	wrapped := afterAside{Trash: bin, run: func(aside, path string) {
		held = aside
		files.TouchAt(aside+"/keep.txt", time.Unix(50, 0).UTC())
		files.PlantFile(path)
	}}

	got := clean.Run(files, sweeptest.Git{}, wrapped, one(built, app), clean.ToDelete, nil)

	if len(got.Deleted) != 0 || len(got.Skipped) != 0 || len(got.Failed) != 1 {
		t.Fatalf("deleted %+v skipped %+v failed %+v", got.Deleted, got.Skipped, got.Failed)
	}
	if got.Failed[0].Path != app.Path {
		t.Fatalf("failure path = %s", got.Failed[0].Path)
	}
	names := namesIn(t, files, held)
	if !containsName(names, "keep.txt") {
		t.Fatalf("the moved tree is %v, want it kept", names)
	}
	space, err := files.Space(app.Path)
	if err != nil || space.Bytes != 512 {
		t.Fatalf("the path taken after the rename is %v, %v", space, err)
	}
}

type afterAside struct {
	*sweeptest.Trash
	run func(held, path string)
}

func (a afterAside) RenameAside(root, path string) (string, error) {
	held, err := a.Trash.RenameAside(root, path)
	if err != nil {
		return "", err
	}
	if a.run != nil {
		a.run(held, path)
	}
	return held, nil
}

func TestAnIgnorePathIsLeftInPlaceAndNotRenamed(t *testing.T) {
	// The binary's listing cannot show that the trash was never asked to
	// rename the Candidate. A rename that was moved back would leave the
	// same names.
	for _, tc := range []struct {
		name   string
		ignore func(plan.Picked) string
	}{
		{name: "is", ignore: func(app plan.Picked) string { return app.Path }},
		{name: "beneath", ignore: func(app plan.Picked) string { return app.Path[:strings.LastIndex(app.Path, "/")] }},
		{name: "holds", ignore: func(app plan.Picked) string { return app.Path + "/keep.txt" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files, built := planned(t)
			app := pick(t, built, "/app/node_modules")
			other := pick(t, built, "/other/node_modules")
			bin := sweeptest.NewTrash(files)
			asked := &renameCount{Trash: bin}
			kept := tc.ignore(app)
			got := clean.Run(files, sweeptest.Git{}, asked, built, clean.ToTrash, []string{kept})
			if asked.paths[app.Path] != 0 {
				t.Fatalf("renamed the withheld Candidate %d times", asked.paths[app.Path])
			}
			if len(got.Withheld) != 1 || got.Withheld[0].Path != app.Path || got.Withheld[0].Ignore != kept {
				t.Fatalf("withheld %+v, want %s kept by %s", got.Withheld, app.Path, kept)
			}
			if len(got.Trashed) != 1 || got.Trashed[0].Path != other.Path {
				t.Fatalf("trashed %+v, want %s", got.Trashed, other.Path)
			}
			if len(got.Skipped) != 0 || len(got.Failed) != 0 || moved(bin, app.Path) {
				t.Fatalf("skipped %+v failed %+v moved %v", got.Skipped, got.Failed, bin.Moved)
			}
			if !containsName(namesIn(t, files, app.Path), "keep.txt") {
				t.Fatal("the file inside the Candidate is gone")
			}
		})
	}
}

type renameCount struct {
	*sweeptest.Trash
	paths map[string]int
}

func (r *renameCount) RenameAside(root, p string) (string, error) {
	if r.paths == nil {
		r.paths = map[string]int{}
	}
	r.paths[p]++
	return r.Trash.RenameAside(root, p)
}

func howName(how clean.Removal) string {
	if how == clean.ToDelete {
		return "delete"
	}
	return "trash"
}

func one(built plan.Plan, c plan.Picked) plan.Plan {
	built.Picked = []plan.Picked{c}
	return built
}

func namesIn(t *testing.T, files *sweeptest.Files, dir string) []string {
	t.Helper()
	entries, err := files.List(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name
	}
	return out
}

func containsName(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

func TestACandidateThatIsItsRootStaysInside(t *testing.T) {
	for _, how := range []clean.Removal{clean.ToTrash, clean.ToDelete} {
		t.Run(howName(how), func(t *testing.T) {
			files, root, built := rootCandidate(t)
			bin := sweeptest.NewTrash(files)

			got := clean.Run(files, sweeptest.Git{}, bin, built, how, nil)

			if len(got.Failed) != 0 || len(got.Skipped) != 0 {
				t.Fatalf("failed %+v skipped %+v", got.Failed, got.Skipped)
			}
			if _, err := files.List(root); err == nil {
				t.Fatal("the Root is still listed")
			}
			parent, err := files.List(sweeptest.Top)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range parent {
				if strings.Contains(e.Name, ".aside.") {
					t.Errorf("aside name %s is outside the Root", e.Name)
				}
			}
			if how == clean.ToDelete {
				if len(bin.Moved) != 0 {
					t.Fatalf("a Delete was recorded as trash: %v", bin.Moved)
				}
				return
			}
			if err := bin.Restore("", root); err != nil {
				t.Fatal(err)
			}
			if !containsName(namesIn(t, files, root), "keep.txt") {
				t.Fatal("restore did not put the tree back")
			}
		})
	}
}

func TestARootCandidateStaysInsideWhenTheRemovalFails(t *testing.T) {
	files, root, built := rootCandidate(t)
	bin := sweeptest.NewTrash(files)
	got := clean.Run(files, sweeptest.Git{}, failRemoval{Trash: bin}, built, clean.ToTrash, nil)
	if len(got.Failed) != 1 || len(got.Trashed) != 0 {
		t.Fatalf("failed %+v trashed %+v", got.Failed, got.Trashed)
	}
	names := namesIn(t, files, root)
	if len(names) != 1 || !strings.Contains(names[0], ".aside.") {
		t.Fatalf("the Root holds %v, want the tree inside it", names)
	}
	if !containsName(namesIn(t, files, root+"/"+names[0]), "keep.txt") {
		t.Fatal("the file is not inside the Root")
	}
}

type failRemoval struct {
	*sweeptest.Trash
}

func (failRemoval) MoveAs(string, string, string) error { return errors.New("trash failed") }

func (failRemoval) MoveBack(string, string, string) error { return errors.New("back failed") }

func rootCandidate(t *testing.T) (*sweeptest.Files, string, plan.Plan) {
	t.Helper()
	files := sweeptest.NewFiles(sweeptest.Tree{
		"cache/keep.txt": sweeptest.File{Bytes: 20},
	})
	root := sweeptest.Top + "/cache"
	fp, err := plan.FingerprintOf(files, root)
	if err != nil {
		t.Fatal(err)
	}
	return files, root, plan.Plan{
		Roots:  []domain.Root{domain.Root(root)},
		Picked: []plan.Picked{{Path: root, Fingerprint: fp}},
	}
}

func planned(t *testing.T) (*sweeptest.Files, plan.Plan) {
	t.Helper()
	files := sweeptest.NewFiles(sweeptest.Tree{
		"app/package.json":          sweeptest.File{Bytes: 20},
		"app/src/index.js":          sweeptest.File{Bytes: 20},
		"app/node_modules/keep.txt": sweeptest.File{Bytes: 20},
		"other/package.json":        sweeptest.File{Bytes: 20},
		"other/node_modules/a.js":   sweeptest.File{Bytes: 20},
	})
	found := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top}, ecosystems.All(), time.Now(), scan.Settings{})
	built, _, err := plan.Build(files, found, plan.Pick{})
	if err != nil {
		t.Fatal(err)
	}
	if len(built.Picked) != 2 {
		t.Fatalf("%d Candidates in the Plan, want app and other", len(built.Picked))
	}
	return files, built
}

func pick(t *testing.T, built plan.Plan, suffix string) plan.Picked {
	t.Helper()
	for _, c := range built.Picked {
		if strings.HasSuffix(c.Path, suffix) {
			return c
		}
	}
	t.Fatalf("no Candidate ending in %s in %+v", suffix, built.Picked)
	return plan.Picked{}
}

func moved(bin *sweeptest.Trash, path string) bool {
	for _, p := range bin.Moved {
		if p == path {
			return true
		}
	}
	return false
}
