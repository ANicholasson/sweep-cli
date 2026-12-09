package main_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanSaysWhenASizeIsHeldOutsideTheCandidate(t *testing.T) {
	b := build(t)
	top := t.TempDir()
	shared := filepath.Join(top, "shared", "node_modules")
	inner := filepath.Join(top, "inner", "node_modules")
	for _, dir := range []string{
		filepath.Join(shared, "pkg"),
		filepath.Join(top, "shared", "keep"),
		filepath.Join(inner, "pkg"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string, body []byte) {
		t.Helper()
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(top, "shared", "package.json"), []byte("{}\n"))
	write(filepath.Join(top, "inner", "package.json"), []byte("{}\n"))
	sharedFile := filepath.Join(shared, "pkg", "body.txt")
	write(filepath.Join(top, "shared", "keep", "body.txt"), bytes.Repeat([]byte("shared\n"), 64))
	if err := os.Link(filepath.Join(top, "shared", "keep", "body.txt"), sharedFile); err != nil {
		t.Fatal(err)
	}
	innerFile := filepath.Join(inner, "pkg", "body.txt")
	write(innerFile, bytes.Repeat([]byte("inner\n"), 64))
	if err := os.Link(innerFile, filepath.Join(inner, "pkg", "body-again.txt")); err != nil {
		t.Fatal(err)
	}

	sharedLinks, sharedNames := linkCount(t, sharedFile), namesInside(t, shared, sharedFile)
	if sharedLinks <= sharedNames {
		t.Fatalf("stat reports %d links for %s, and %d of them are inside the Candidate", sharedLinks, sharedFile, sharedNames)
	}
	innerLinks, innerNames := linkCount(t, innerFile), namesInside(t, inner, innerFile)
	if innerLinks != innerNames || innerLinks < 2 {
		t.Fatalf("stat reports %d links for %s, and %d names inside the Candidate, want the same and at least 2", innerLinks, innerFile, innerNames)
	}
	wantShared := settled(t, shared, func() {})
	wantInner := settled(t, inner, func() {})

	before := listing(t, top)
	got := b.run(t, top, "scan", "--json", "--no-shared-caches", top)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("sweep scan --json: exit status %d, stderr %q", got.status, got.stderr)
	}
	if diffs := differences(before, listing(t, top)); len(diffs) != 0 {
		t.Fatalf("the Scan changed the tree: %v", diffs)
	}
	out := decode(t, got)
	if len(out.Candidates) != 2 {
		t.Fatalf("candidates = %+v, want the two node_modules", out.Candidates)
	}
	for _, c := range out.Candidates {
		switch {
		case sameDir(t, c.Path, shared):
			if c.Size != wantShared || !c.HeldElsewhere {
				t.Errorf("%s: Size = %d, held_elsewhere = %v, and du -s gives %d with a link outside", c.Path, c.Size, c.HeldElsewhere, wantShared)
			}
		case sameDir(t, c.Path, inner):
			if c.Size != wantInner || c.HeldElsewhere {
				t.Errorf("%s: Size = %d, held_elsewhere = %v, and du -s gives %d with every link inside", c.Path, c.Size, c.HeldElsewhere, wantInner)
			}
		default:
			t.Errorf("listed %s, which is neither Candidate", c.Path)
		}
	}

	table := b.run(t, top, "scan", "--no-shared-caches", top)
	if table.status != 0 || table.stderr != "" {
		t.Fatalf("sweep scan: exit status %d, stderr %q", table.status, table.stderr)
	}
	const heading = "Held elsewhere, so this Size may be more than a Clean gets back\n"
	at := strings.Index(table.stdout, "\n"+heading)
	if at < 0 {
		t.Fatalf("the table is\n%s\nwant the held-elsewhere section", table.stdout)
	}
	section := table.stdout[at+1:]
	if end := strings.Index(section, "\n\n"); end >= 0 {
		section = section[:end]
	}
	if !strings.Contains(section, "\n  "+shared) || strings.Contains(section, inner) {
		t.Errorf("the section is\n%s\nwant only %s", section, shared)
	}
}

func namesInside(t *testing.T, candidate, file string) int {
	t.Helper()
	target, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	err = filepath.WalkDir(candidate, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if os.SameFile(target, info) {
			n++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}
