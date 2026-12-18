//go:build windows

package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/system/trash"
)

func TestCleanReportsTheRecycleBinWhenXDGDataHomeIsSet(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_DATA_HOME", xdg)
	t.Setenv("SWEEP_TRASH", "")
	b := build(t)
	b.omitData = true
	dir, key := b.buildFixture(t)
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	env := append(without(b.commandEnv(t), "XDG_DATA_HOME", "SWEEP_TRASH"), "XDG_DATA_HOME="+xdg)
	dry := b.runWith(t, dir, env, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) == 0 {
		t.Fatal("the Plan is empty")
	}

	sizes := map[string]int64{}
	notes := map[string][]byte{}
	for _, c := range planned.Candidates {
		sizes[c.Path] = du(t, c.Path)
		if data, err := os.ReadFile(filepath.Join(c.Path, "fake-old", "note.txt")); err == nil {
			notes[c.Path] = data
		}
		path := c.Path
		t.Cleanup(func() {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				return
			}
			mover, err := trash.Open()
			if err != nil {
				return
			}
			_ = mover.Restore(root, path)
		})
	}
	trapSize := map[string]int64{}
	for _, trap := range key.Traps {
		if planHolds(t, planned, at(trap.Path)) {
			continue
		}
		trapSize[trap.Path] = du(t, at(trap.Path))
	}

	before := listing(t, dir)
	got := b.runWith(t, dir, env, "clean", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "The Candidates went to the Recycle Bin.") {
		t.Fatalf("stdout is\n%s\nwant the Recycle Bin", got.stdout)
	}
	if entries, err := os.ReadDir(xdg); err != nil || len(entries) != 0 {
		t.Fatalf("XDG_DATA_HOME holds %v, %v", entries, err)
	}
	after := listing(t, dir)
	for _, c := range planned.Candidates {
		if _, ok := before[c.Path]; !ok {
			t.Errorf("%s was not listed before the Clean", c.Path)
		}
		if _, ok := after[c.Path]; ok {
			t.Errorf("%s is still listed", c.Path)
		}
	}
	for _, trap := range key.Traps {
		if planHolds(t, planned, at(trap.Path)) {
			continue
		}
		p := at(trap.Path)
		// A Trap behind a Link is not a path the walk enters.
		if was, ok := before[p]; ok {
			now, ok := after[p]
			if !ok || now != was {
				t.Errorf("the Trap %s changed in the listing", trap.Path)
			}
		} else if _, err := os.Lstat(p); err != nil {
			t.Errorf("the Trap %s did not survive: %v", trap.Path, err)
		}
		if du(t, p) != trapSize[trap.Path] {
			t.Errorf("the Trap %s is %d bytes, du said %d", trap.Path, du(t, p), trapSize[trap.Path])
		}
	}

	mover, err := trash.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range planned.Candidates {
		if err := mover.Restore(root, c.Path); err != nil {
			t.Fatalf("restore %s: %v", c.Path, err)
		}
		if du(t, c.Path) != sizes[c.Path] {
			t.Errorf("%s is %d bytes, du said %d before the Clean", c.Path, du(t, c.Path), sizes[c.Path])
		}
		if data, ok := notes[c.Path]; ok {
			back, err := os.ReadFile(filepath.Join(c.Path, "fake-old", "note.txt"))
			if err != nil || string(back) != string(data) {
				t.Errorf("restored note is %q, %v", back, err)
			}
		}
	}
}
