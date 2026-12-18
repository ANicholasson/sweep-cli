//go:build linux

package main_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/system/trash"
	"golang.org/x/sys/unix"
)

// TestCleanLeavesAStrandedCandidateOnASecondFileSystem is the worst stop
// of a move onto another file system's trash. The built binary cannot be
// stopped between the info file and the rename, so this test puts that
// state on disk itself: the Candidate is at the aside name, the info file
// records its path, and files is empty. A second Clean from the same Plan
// is what the binary shows.
func TestCleanLeavesAStrandedCandidateOnASecondFileSystem(t *testing.T) {
	if !secondFileSystem(t) {
		return
	}
	parent := t.TempDir()
	top := filepath.Join(parent, "vol")
	if err := os.MkdirAll(top, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount("tmpfs", top, "tmpfs", 0, ""); err != nil {
		t.Fatalf("tmpfs: %v", err)
	}
	t.Cleanup(func() { _ = unix.Unmount(top, unix.MNT_DETACH) })

	b := build(t)
	command(t, b.fixture, top)
	b.data = t.TempDir()
	var here, there unix.Stat_t
	if err := unix.Stat(top, &here); err != nil {
		t.Fatal(err)
	}
	if err := unix.Stat(b.data, &there); err != nil {
		t.Fatal(err)
	}
	if here.Dev == there.Dev {
		t.Fatalf("device %d is shared by the Fixture and the home trash", here.Dev)
	}

	project := filepath.Join(top, "projects", "stale-app")
	candidate := filepath.Join(project, "node_modules")
	note := filepath.Join(candidate, "fake-old", "note.txt")
	before, err := os.ReadFile(note)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(parent, "plan.json")
	dry := b.run(t, top, "clean", "--dry-run", "--plan", planPath, "--kind", "Dependencies", project)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) != 1 || planned.Candidates[0].Path != candidate {
		t.Fatalf("Plan = %+v, want %s", planned.Candidates, candidate)
	}

	aside, err := trash.Mover{}.RenameAside(project, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(aside) != ".node_modules.aside.1" {
		t.Fatalf("aside name is %s", filepath.Base(aside))
	}
	rel, err := filepath.Rel(top, candidate)
	if err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
	filesDir := filepath.Join(trash, "files")
	infoDir := filepath.Join(trash, "info")
	if err := os.MkdirAll(filesDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(infoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	infoPath := filepath.Join(infoDir, "node_modules.trashinfo")
	infoBody := "[Trash Info]\nPath=" + filepath.ToSlash(rel) + "\nDeletionDate=2000-01-01T00:00:00\n"
	if err := os.WriteFile(infoPath, []byte(infoBody), 0o600); err != nil {
		t.Fatal(err)
	}

	got := b.run(t, top, "clean", "--plan", planPath)
	if got.status != 1 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Skipped 1 Candidate") {
		t.Fatalf("stdout is\n%s\nwant Skipped 1 Candidate", got.stdout)
	}
	if !strings.Contains(got.stdout, "Moved to trash\nNothing.") || !strings.Contains(got.stdout, "Failed\nNothing.") {
		t.Fatalf("stdout is\n%s\nwant nothing moved and nothing failed", got.stdout)
	}
	if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
		t.Fatalf("the original path came back: %v", err)
	}
	held, err := os.ReadFile(filepath.Join(aside, "fake-old", "note.txt"))
	if err != nil || string(held) != string(before) {
		t.Fatalf("the aside tree is %q, %v", held, err)
	}
	again, err := os.ReadFile(infoPath)
	if err != nil || string(again) != infoBody {
		t.Fatalf("info file is %q, %v", again, err)
	}
	names, err := os.ReadDir(filesDir)
	if err != nil || len(names) != 0 {
		t.Fatalf("files holds %v, %v", names, err)
	}
	homeFiles := filepath.Join(b.data, "Trash", "files")
	if _, err := os.Lstat(homeFiles); !os.IsNotExist(err) {
		t.Fatalf("the home trash was used: %v", err)
	}
}

func secondFileSystem(t *testing.T) bool {
	t.Helper()
	if os.Getenv("SWEEP_TRASH_MOUNT") == "1" {
		return true
	}
	bin, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("unshare", "--user", "--map-root-user", "--mount", bin, "-test.run=^"+t.Name()+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), "SWEEP_TRASH_MOUNT=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		if bytes.Contains(out, []byte("--- FAIL:")) {
			t.Fatalf("second file system: %v\n%s", err, out)
		}
		reason := strings.TrimSpace(string(out))
		if reason == "" {
			reason = err.Error()
		}
		t.Skipf("cannot make a second file system: %s", reason)
	}
	return false
}
