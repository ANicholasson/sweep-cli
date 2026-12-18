package main_test

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestADirectoryNameCannotClearTheScreen(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows rejects a directory name that holds a control character")
	}
	const raw = "\x1b[2J"
	b := build(t)
	root := t.TempDir()
	project := filepath.Join(root, raw)
	note := filepath.Join(project, "node_modules", "pkg", "index.js")
	if err := os.MkdirAll(filepath.Dir(note), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(note, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := b.run(t, root, "scan", "--no-shared-caches", root)
	if got.status != 0 {
		t.Fatalf("exit status %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	if n := bytes.Count([]byte(got.stdout), []byte(raw)); n != 0 {
		t.Fatalf("sweep scan printed the clear sequence %d times, want 0\n%q", n, got.stdout)
	}
	if !strings.Contains(got.stdout, `\x1b[2J`) {
		t.Fatalf("stdout is\n%s\nwant the clear sequence shown as text", got.stdout)
	}

	asJSON := b.run(t, root, "scan", "--json", "--no-shared-caches", root)
	if asJSON.status != 0 {
		t.Fatalf("json exit status %d, stderr %q", asJSON.status, asJSON.stderr)
	}
	if bytes.Contains([]byte(asJSON.stdout), []byte{0x1b}) {
		t.Fatalf("JSON sent a control byte: %q", asJSON.stdout)
	}
	decoded := decode(t, asJSON)
	found := false
	for _, c := range decoded.Candidates {
		if strings.Contains(c.Path, raw) && strings.Contains(c.Project, raw) {
			found = true
		}
	}
	if !found {
		t.Fatalf("JSON candidates = %+v, want the real path", decoded.Candidates)
	}

	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, root, "clean", "--dry-run", "--plan", planPath, "--no-shared-caches", root)
	if dry.status != 0 {
		t.Fatalf("dry run exit %d, stderr %q\n%s", dry.status, dry.stderr, dry.stdout)
	}
	if bytes.Contains([]byte(dry.stdout), []byte{0x1b}) || bytes.Contains([]byte(dry.stderr), []byte{0x1b}) {
		t.Fatalf("dry run sent a control byte\nstdout %q\nstderr %q", dry.stdout, dry.stderr)
	}
	if !strings.Contains(dry.stdout, `\x1b[2J`) {
		t.Fatalf("dry run hid the name:\n%s", dry.stdout)
	}
}

func TestAnErrorDoesNotSendAControlCharacter(t *testing.T) {
	const raw = "\x1b[2J"
	b := build(t)
	root := t.TempDir()
	missing := filepath.Join(root, raw)

	got := b.run(t, root, "scan", "--no-shared-caches", missing)
	if got.status != 2 {
		t.Fatalf("exit status %d, want 2\nstdout %q\nstderr %q", got.status, got.stdout, got.stderr)
	}
	if bytes.Contains([]byte(got.stderr), []byte{0x1b}) || bytes.Contains([]byte(got.stdout), []byte{0x1b}) {
		t.Fatalf("the error sent a control byte\nstdout %q\nstderr %q", got.stdout, got.stderr)
	}
	if !strings.Contains(got.stderr, `\x1b`) {
		t.Fatalf("stderr = %q, want the control character shown", got.stderr)
	}

	flagged := b.run(t, root, "clean", "--dry-run", "--stale-days", raw)
	if flagged.status != 2 {
		t.Fatalf("flag exit %d, want 2\nstderr %q", flagged.status, flagged.stderr)
	}
	if bytes.Contains([]byte(flagged.stderr), []byte{0x1b}) {
		t.Fatalf("the flag error sent a control byte: %q", flagged.stderr)
	}
	if !strings.Contains(flagged.stderr, `\x1b`) {
		t.Fatalf("stderr = %q, want the control character shown", flagged.stderr)
	}
}

func TestFlagHelpKeepsItsTabs(t *testing.T) {
	b := build(t)
	got := b.run(t, t.TempDir(), "scan", "--jsno")
	if got.status != 2 || got.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", got.status, got.stdout, got.stderr)
	}
	if !bytes.Contains([]byte(got.stderr), []byte("\tprint the Scan as JSON")) {
		t.Fatalf("stderr = %q, want a tab before the flag text", got.stderr)
	}
	if bytes.Contains([]byte(got.stderr), []byte(`\tprint`)) {
		t.Fatalf("stderr escaped a layout tab: %q", got.stderr)
	}

	root := t.TempDir()
	named := b.run(t, root, "scan", "--no-shared-caches", filepath.Join(root, "a\tb"))
	if bytes.Contains([]byte(named.stderr), []byte{'\t'}) {
		t.Fatalf("a tab in a path reached stderr: %q", named.stderr)
	}
	if !strings.Contains(named.stderr, `\t`) {
		t.Fatalf("stderr = %q, want the tab in the path shown as text", named.stderr)
	}
}

func TestAFlagValueDoesNotSendATab(t *testing.T) {
	b := build(t)
	root := t.TempDir()

	days := b.run(t, root, "clean", "--dry-run", "--stale-days", "1\t2")
	if days.status != 2 || days.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", days.status, days.stdout, days.stderr)
	}
	first, _, _ := strings.Cut(days.stderr, "\n")
	if strings.Contains(first, "\t") {
		t.Fatalf("a tab in --stale-days reached stderr: %q", days.stderr)
	}
	if !strings.Contains(first, `\t`) {
		t.Fatalf("stderr = %q, want the tab shown as text", days.stderr)
	}

	unknown := b.run(t, root, "scan", "--no\tpe")
	if unknown.status != 2 || unknown.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", unknown.status, unknown.stdout, unknown.stderr)
	}
	line, _, _ := strings.Cut(unknown.stderr, "\n")
	if strings.Contains(line, "\t") {
		t.Fatalf("a tab in a flag name reached stderr: %q", unknown.stderr)
	}
	if !strings.Contains(line, `\t`) {
		t.Fatalf("stderr = %q, want the tab in the flag name shown as text", unknown.stderr)
	}

	shaped := b.run(t, root, "clean", "--dry-run", "--stale-days", "1\n    \t2")
	if shaped.status != 2 || shaped.stdout != "" {
		t.Fatalf("exit %d, stdout %q, stderr %q", shaped.status, shaped.stdout, shaped.stderr)
	}
	errorPart, help, found := strings.Cut(shaped.stderr, "usage:")
	if !found {
		t.Fatalf("stderr = %q, want the clean usage after the error", shaped.stderr)
	}
	if strings.Contains(errorPart, "\t") {
		t.Fatalf("a help-shaped tab in --stale-days reached the error: %q", shaped.stderr)
	}
	if !strings.Contains(errorPart, `\t`) {
		t.Fatalf("stderr = %q, want that tab shown as text", shaped.stderr)
	}
	if !bytes.Contains([]byte(help), []byte("\twrite a Plan")) {
		t.Fatalf("help lost its layout tab: %q", shaped.stderr)
	}
}
