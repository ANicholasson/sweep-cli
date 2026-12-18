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

func TestALeftoverIsPutBackBeforeAnythingElse(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"app/package.json":                   sweeptest.File{Bytes: 10},
		"app/.node_modules.aside.1/keep.txt": sweeptest.File{Bytes: 10},
		"other/package.json":                 sweeptest.File{Bytes: 10},
		"other/node_modules/a.js":            sweeptest.File{Bytes: 10},
	})
	bin := sweeptest.NewTrash(files)
	path := sweeptest.Top + "/app/node_modules"
	aside := sweeptest.Top + "/app/.node_modules.aside.1"
	bin.Leave(path, aside)
	other := sweeptest.Top + "/other/node_modules"
	fp, err := plan.FingerprintOf(files, other)
	if err != nil {
		t.Fatal(err)
	}
	built := plan.Plan{
		Roots: []domain.Root{sweeptest.Top},
		Picked: []plan.Picked{
			{Path: path},
			{Path: other, Fingerprint: fp},
		},
	}

	got := clean.Run(files, sweeptest.Git{}, bin, built, clean.ToTrash, nil)

	if len(got.Restored) != 1 || got.Restored[0].Path != path || got.Restored[0].Aside != aside {
		t.Fatalf("restored %+v", got.Restored)
	}
	if len(got.Left) != 0 || len(got.Failed) != 0 {
		t.Fatalf("left %+v failed %+v", got.Left, got.Failed)
	}
	if !containsName(namesIn(t, files, path), "keep.txt") {
		t.Fatal("the leftover is not back at its path")
	}
	if _, err := files.List(aside); err == nil {
		t.Fatal("the aside name is still there")
	}
	notes, err := bin.Records(sweeptest.Top)
	if err != nil || len(notes) != 0 {
		t.Fatalf("record left: %+v, %v", notes, err)
	}
	trashed := map[string]bool{}
	for _, item := range got.Trashed {
		trashed[item.Path] = true
	}
	if trashed[path] {
		t.Fatal("the Candidate that was put back was removed in the same run")
	}
	if !trashed[other] {
		t.Fatalf("trashed %+v, want the other Candidate removed", got.Trashed)
	}
}

func TestALeftoverStaysWhenThePathIsAlreadyThere(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"app/node_modules/new.txt":           sweeptest.File{Bytes: 10},
		"app/.node_modules.aside.1/keep.txt": sweeptest.File{Bytes: 10},
	})
	bin := sweeptest.NewTrash(files)
	path := sweeptest.Top + "/app/node_modules"
	aside := sweeptest.Top + "/app/.node_modules.aside.1"
	bin.Leave(path, aside)
	built := plan.Plan{Roots: []domain.Root{sweeptest.Top}, Picked: []plan.Picked{{Path: path}}}

	got := clean.Run(files, sweeptest.Git{}, bin, built, clean.ToDelete, nil)

	if len(got.Left) != 1 || got.Left[0].Path != path || got.Left[0].Aside != aside {
		t.Fatalf("left %+v", got.Left)
	}
	if len(got.Restored) != 0 || len(got.Deleted) != 0 {
		t.Fatalf("restored %+v deleted %+v", got.Restored, got.Deleted)
	}
	if !containsName(namesIn(t, files, path), "new.txt") {
		t.Fatal("the path that was already there was replaced")
	}
	if !containsName(namesIn(t, files, aside), "keep.txt") {
		t.Fatal("the aside tree was moved")
	}
	notes, err := bin.Records(sweeptest.Top)
	if err != nil || len(notes) != 1 || notes[0].Aside != aside {
		t.Fatalf("the record is %+v, %v", notes, err)
	}
}

func TestARootLeftoverGetsItsChildrenBack(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"cache/keep.txt":                 sweeptest.File{Bytes: 10},
		"cache/.cache.aside.1/other.txt": sweeptest.File{Bytes: 12},
	})
	bin := sweeptest.NewTrash(files)
	root := sweeptest.Top + "/cache"
	aside := root + "/.cache.aside.1"
	bin.Leave(root, aside)
	built := plan.Plan{Roots: []domain.Root{domain.Root(root)}, Picked: []plan.Picked{{Path: root}}}

	got := clean.Run(files, sweeptest.Git{}, bin, built, clean.ToTrash, nil)

	if len(got.Restored) != 1 || len(got.Left) != 0 || len(got.Trashed) != 0 {
		t.Fatalf("restored %+v left %+v trashed %+v", got.Restored, got.Left, got.Trashed)
	}
	names := namesIn(t, files, root)
	if !containsName(names, "keep.txt") || !containsName(names, "other.txt") {
		t.Fatalf("the Root holds %v", names)
	}
	if _, err := files.List(aside); err == nil {
		t.Fatal("the aside directory is still in the Root")
	}
}

func TestARootChildThatIsAlreadyThereStaysInTheAside(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"cache/keep.txt":                 sweeptest.File{Bytes: 10},
		"cache/.cache.aside.1/keep.txt":  sweeptest.File{Bytes: 99},
		"cache/.cache.aside.1/other.txt": sweeptest.File{Bytes: 12},
	})
	bin := sweeptest.NewTrash(files)
	root := sweeptest.Top + "/cache"
	aside := root + "/.cache.aside.1"
	bin.Leave(root, aside)

	result, err := bin.PutBack(root, domain.Leftover{Path: root, Aside: aside})
	if err != nil {
		t.Fatal(err)
	}
	if result != clean.PutLeft {
		t.Fatalf("result %v, want the leftover to stay", result)
	}
	if !containsName(namesIn(t, files, root), "other.txt") {
		t.Fatal("the child that was free did not come back")
	}
	if !containsName(namesIn(t, files, aside), "keep.txt") {
		t.Fatal("the name that was already there was replaced")
	}
	space, err := files.Space(root + "/keep.txt")
	if err != nil || space.Bytes == 0 {
		t.Fatal(err)
	}
}

func TestAnInterruptMovesTheCandidateBackAndNamesTheRest(t *testing.T) {
	files, built := planned(t)
	bin := sweeptest.NewTrash(files)
	armed := false
	wrapped := afterAside{Trash: bin, run: func(string, string) { armed = true }}

	got := clean.Run(files, sweeptest.Git{}, wrapped, built, clean.ToTrash, func() bool { return armed })

	if len(got.Trashed) != 0 || len(got.Deleted) != 0 || len(got.Failed) != 0 {
		t.Fatalf("trashed %v deleted %v failed %v", got.Trashed, got.Deleted, got.Failed)
	}
	if len(got.Restored) != 1 {
		t.Fatalf("restored %+v", got.Restored)
	}
	if len(got.NotReached) != 1 || got.NotReached[0].Path == got.Restored[0].Path {
		t.Fatalf("not reached %+v, restored %+v", got.NotReached, got.Restored)
	}
	if !containsName(namesIn(t, files, got.Restored[0].Path), "keep.txt") && !containsName(namesIn(t, files, got.Restored[0].Path), "a.js") {
		t.Fatalf("the Candidate in hand is not back at %s", got.Restored[0].Path)
	}
}

func moved(bin *sweeptest.Trash, path string) bool {
	for _, p := range bin.Moved {
		if p == path {
			return true
		}
	}
	return false
}
