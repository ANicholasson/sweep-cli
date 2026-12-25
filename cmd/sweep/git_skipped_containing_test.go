package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestASkippedContainingRepositoryIsNotACandidate(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	top := t.TempDir()
	b.data = filepath.Join(top, "trash-home")
	outer := filepath.Join(top, "outer")
	middle := filepath.Join(outer, "middle")
	inner := filepath.Join(middle, "inner")
	modules := filepath.Join(inner, "node_modules")
	kept := filepath.Join(modules, "x", "a.js")
	if err := os.MkdirAll(filepath.Join(modules, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(outer, "readme"), "o\n")
	write(filepath.Join(inner, "package.json"), "{}\n")
	write(kept, "x\n")
	gitCmd(t, outer, "init", "-q", "-b", "main")
	gitCmd(t, outer, "add", "--", "readme")
	gitCmd(t, outer, "commit", "-q", "-m", "outer")
	gitCmd(t, middle, "init", "-q", "-b", "main")
	gitCmd(t, middle, "add", "-f", "inner")
	gitCmd(t, middle, "commit", "-q", "-m", "middle")
	gitCmd(t, inner, "init", "-q", "-b", "main")
	listed := gitOutput(t, middle, "ls-files")
	if !strings.Contains(listed, "inner/node_modules/x/a.js") {
		t.Fatalf("the containing repository lists %q, want the tracked file", listed)
	}
	head := filepath.Join(middle, ".git", "HEAD")
	saved, err := os.ReadFile(head)
	if err != nil {
		t.Fatal(err)
	}
	write(head, "garbage\n")
	probe, err := exec.Command("git", "-C", middle, "rev-parse", "--path-format=absolute", "--git-dir").Output()
	if err != nil {
		t.Fatalf("git rev-parse: %v", err)
	}
	if !sameDir(t, strings.TrimSpace(string(probe)), filepath.Join(outer, ".git")) {
		t.Fatalf("git answers from %s, want the repository above", strings.TrimSpace(string(probe)))
	}

	scanned := b.run(t, top, "scan", "--json", "--no-shared-caches", inner)
	if scanned.status != 1 || scanned.stderr != "" {
		t.Fatalf("scan exit %d, stderr %q\n%s", scanned.status, scanned.stderr, scanned.stdout)
	}
	out := decode(t, scanned)
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, modules) {
			t.Errorf("the Scan listed %s", modules)
		}
	}
	if len(out.Unanswered) != 1 || !sameDir(t, out.Unanswered[0].Path, modules) || out.Unanswered[0].Error != "git could not answer" {
		t.Errorf("unanswered = %+v, want %s", out.Unanswered, modules)
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	plan := fmt.Sprintf("{\n  \"version\": 1,\n  \"roots\": [%q],\n  \"candidates\": [\n    {\n      \"path\": %q,\n      \"fingerprint\": {\n        \"identity\": {\"volume\": 1, \"file\": 1},\n        \"entries\": 1,\n        \"size\": 1,\n        \"newest\": \"2026-01-01T00:00:00Z\"\n      }\n    }\n  ]\n}\n", inner, modules)
	if err := os.WriteFile(planPath, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	got := b.run(t, top, "clean", "--plan", planPath)
	if got.status != 1 {
		t.Fatalf("exit %d, want 1, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if !strings.Contains(got.stdout, "Git rule") || !strings.Contains(got.stdout, modules) {
		t.Errorf("stdout is\n%s\nwant a Skip of %s under the Git rule", got.stdout, modules)
	}
	body, err := os.ReadFile(kept)
	if err != nil || string(body) != "x\n" {
		t.Errorf("the tracked file: %q, %v", body, err)
	}
	if err := os.WriteFile(head, saved, 0o644); err != nil {
		t.Fatal(err)
	}
	if status := gitOutput(t, middle, "status", "--short"); strings.TrimSpace(status) != "" {
		t.Errorf("git status is %q, want clean", status)
	}
}
