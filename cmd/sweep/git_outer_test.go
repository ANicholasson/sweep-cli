package main_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnOuterRepositoryKeepsThePath(t *testing.T) {
	if !movesToTrash() {
		t.Skip("this operating system has no trash yet, so a Clean removes nothing")
	}
	b := build(t)
	dir, _ := b.buildFixture(t)
	b.data = filepath.Join(dir, "trash-home")
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	repo := at("projects/tracked-app")
	modules := at("projects/tracked-app/inner-app/node_modules")
	kept := at("projects/tracked-app/inner-app/node_modules/x/a.js")

	listed := gitOutput(t, repo, "ls-files", "--", "inner-app/node_modules")
	if !strings.Contains(listed, "inner-app/node_modules/x/a.js") {
		t.Fatalf("the outer repository lists %q, want the tracked file", listed)
	}
	if inner := gitOutput(t, modules, "ls-files"); strings.TrimSpace(inner) != "" {
		t.Fatalf("the nearest repository lists %q, want nothing", inner)
	}

	root := repo
	scanned := b.run(t, dir, "scan", "--json", "--no-shared-caches", root)
	if scanned.status != 0 || scanned.stderr != "" {
		t.Fatalf("scan exit %d, stderr %q\n%s", scanned.status, scanned.stderr, scanned.stdout)
	}
	out := decode(t, scanned)
	for _, c := range out.Candidates {
		if sameDir(t, c.Path, modules) {
			t.Errorf("the Scan listed %s", modules)
		}
	}
	for _, u := range out.Unanswered {
		if sameDir(t, u.Path, modules) {
			t.Errorf("the Scan could not answer about %s", modules)
		}
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	plan := fmt.Sprintf("{\n  \"version\": 1,\n  \"roots\": [%q],\n  \"candidates\": [\n    {\n      \"path\": %q,\n      \"fingerprint\": {\n        \"identity\": {\"volume\": 1, \"file\": 1},\n        \"entries\": 1,\n        \"size\": 1,\n        \"newest\": \"2026-01-01T00:00:00Z\"\n      }\n    }\n  ]\n}\n", root, modules)
	if err := os.WriteFile(planPath, []byte(plan), 0o644); err != nil {
		t.Fatal(err)
	}
	before := gitOutput(t, repo, "status", "--short")
	got := b.run(t, dir, "clean", "--plan", planPath)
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
	// The repository also holds an untracked Candidate, so the whole status
	// is not empty. The path the outer repository tracks must stay clean.
	if pathStatus := gitOutput(t, repo, "status", "--short", "--", "inner-app"); strings.TrimSpace(pathStatus) != "" {
		t.Errorf("git status of inner-app is %q, want clean", pathStatus)
	}
	after := gitOutput(t, repo, "status", "--short")
	if after != before {
		t.Errorf("git status changed from %q to %q", before, after)
	}
}

func gitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	env := []string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
	}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		env = append(env, v)
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}
