package main_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestAStopAfterTheInfoFileLeavesTheCandidateAside stops a Clean after the
// trash info file is written and before the Candidate is renamed into the
// trash. SWEEP_AFTER_INFO holds the process at that step so the stop can
// land there. The hold writes nothing.
func TestAStopAfterTheInfoFileLeavesTheCandidateAside(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	root := t.TempDir()
	app := filepath.Join(root, "app")
	candidate := filepath.Join(app, "node_modules")
	if err := os.MkdirAll(candidate, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, ".gitignore"), []byte("node_modules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(candidate, "note.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, app, "init")
	gitCmd(t, app, "add", "package.json", ".gitignore")
	gitCmd(t, app, "commit", "-m", "app")

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, root, "clean", "--dry-run", "--all", "--no-shared-caches", "--plan", planPath, app)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	planned := decodePlan(t, planPath)
	if !planHolds(t, planned, candidate) {
		t.Fatalf("the Plan does not hold %s\n%s", candidate, dry.stdout)
	}

	trashDir := filepath.Join(t.TempDir(), "trash")
	env := append(without(b.commandEnv(t), "SWEEP_TRASH", "SWEEP_AFTER_INFO"),
		"SWEEP_TRASH="+trashDir, "SWEEP_AFTER_INFO=1")
	cmd := exec.Command(b.sweep, "clean", "--plan", planPath)
	cmd.Dir = root
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})
	info := filepath.Join(trashDir, "info", "node_modules.trashinfo")
	abs, err := filepath.Abs(candidate)
	if err != nil {
		t.Fatal(err)
	}
	// The file is created empty before its body is written. Wait until the
	// body names the original path, which is after that write and close.
	deadline := time.Now().Add(20 * time.Second)
	for {
		text, readErr := os.ReadFile(info)
		if readErr == nil && recordedPath(string(text), abs) {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("the info file did not name the Candidate\ninfo %q\nstdout %s\nstderr %s", text, stdout.String(), stderr.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()

	aside := filepath.Join(app, ".node_modules.aside.1")
	got, err := os.ReadFile(filepath.Join(aside, "note.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the aside note is %q, %v", got, err)
	}
	if _, err := os.Lstat(candidate); !os.IsNotExist(err) {
		t.Fatalf("the Candidate is still at its path: %v", err)
	}
	entries, err := os.ReadDir(filepath.Join(trashDir, "files"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("files holds %d names, want none", len(entries))
	}
	text, err := os.ReadFile(info)
	if err != nil {
		t.Fatal(err)
	}
	if !recordedPath(string(text), abs) {
		t.Fatalf("info is %q, want the original path", text)
	}
}
