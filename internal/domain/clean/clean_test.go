package clean_test

import (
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

func TestCleanRemovesATreeThatStillMatches(t *testing.T) {
	for _, how := range []clean.Removal{clean.ToTrash, clean.ToDelete} {
		t.Run(howName(how), func(t *testing.T) {
			files, built := planned(t)
			bin := sweeptest.NewTrash(files)

			got := clean.Run(files, sweeptest.Git{}, bin, built, how)

			if len(got.Failed) != 0 || len(got.Skipped) != 0 {
				t.Fatalf("failed %d, skipped %d", len(got.Failed), len(got.Skipped))
			}
			for _, c := range built.Picked {
				if _, err := files.List(c.Path); err == nil {
					t.Errorf("%s is still listed", c.Path)
				}
			}
			if how == clean.ToDelete {
				if len(got.Deleted) != len(built.Picked) || len(bin.Moved) != 0 {
					t.Fatalf("deleted %d, moved %v", len(got.Deleted), bin.Moved)
				}
				return
			}
			if len(got.Trashed) != len(built.Picked) {
				t.Fatalf("trashed %d, want %d", len(got.Trashed), len(built.Picked))
			}
			for _, c := range built.Picked {
				if !moved(bin, c.Path) {
					t.Errorf("%s was not recorded at its path", c.Path)
				}
				if err := bin.Restore("", c.Path); err != nil {
					t.Fatal(err)
				}
				if _, err := files.List(c.Path); err != nil {
					t.Errorf("restore did not put %s back: %v", c.Path, err)
				}
			}
		})
	}
}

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

			got := clean.Run(files, sweeptest.Git{}, wrapped, one(built, app), how)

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
	for _, how := range []clean.Removal{clean.ToTrash, clean.ToDelete} {
		t.Run(howName(how), func(t *testing.T) {
			files, built := planned(t)
			app := pick(t, built, "/app/node_modules")
			bin := sweeptest.NewTrash(files)
			wrapped := afterAside{Trash: bin, run: func(_, path string) {
				files.PlantFile(path)
			}}

			got := clean.Run(files, sweeptest.Git{}, wrapped, one(built, app), how)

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
	files, built := planned(t)
	app := pick(t, built, "/app/node_modules")
	bin := sweeptest.NewTrash(files)
	var held string
	wrapped := afterAside{Trash: bin, run: func(aside, path string) {
		held = aside
		files.TouchAt(aside+"/keep.txt", time.Unix(50, 0).UTC())
		files.PlantFile(path)
	}}

	got := clean.Run(files, sweeptest.Git{}, wrapped, one(built, app), clean.ToDelete)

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
