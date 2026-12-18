package main_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAFinishedScanLeavesNoIndexCopy(t *testing.T) {
	b := build(t)
	dir, _ := b.buildFixture(t)
	repo := filepath.Join(dir, "projects", "work-app")
	tmp := t.TempDir()
	before := listing(t, dir)

	got := b.runWith(t, dir, tempEnv(t, b, tmp), "scan", "--no-shared-caches", repo)

	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q", got.status, got.stderr)
	}
	if copies := indexCopies(t, tmp); len(copies) != 0 {
		t.Fatalf("a finished Scan left %v", copies)
	}
	if diff := differences(before, listing(t, dir)); len(diff) != 0 {
		t.Fatalf("the Fixture changed:\n%s", strings.Join(diff, "\n"))
	}
}

func tempEnv(t *testing.T, b binaries, tmp string) []string {
	t.Helper()
	env := without(b.commandEnv(t), "TMPDIR", "TEMP", "TMP")
	return append(env, "TMPDIR="+tmp, "TEMP="+tmp, "TMP="+tmp)
}

func indexCopies(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sweep-index-") {
			names = append(names, e.Name())
		}
	}
	return names
}
