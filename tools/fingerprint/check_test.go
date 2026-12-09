package main

import (
	"os"
	"strings"
	"testing"
)

const twostepText = `Two-step model.
The Fingerprint rule does not hold.
A Candidate that changed since the Plan was removed.

Trash
write the Plan
re-check the Fingerprint
the other actor changes the Candidate
Trash

Delete
write the Plan
re-check the Fingerprint
the other actor changes the Candidate
Delete
`

const brokenText = `Broken variant.
The Fingerprint rule does not hold.
A Candidate that changed since the Plan was removed.

Trash
write the Plan
the other actor changes the Candidate
Trash

Delete
write the Plan
the other actor changes the Candidate
Delete
`

const renameAsideText = `Rename-aside model.
The Fingerprint rule holds.
A Candidate that changed since the Plan is never removed.
Rename the Candidate aside inside its Root, re-check that moved tree, then remove it or move it back.
Trash and Delete can each take a moved tree that still matches the Plan.
A changed Candidate is moved back.
A handle already open inside the Candidate can still change the moved tree after the re-check. That is left open.
`

func TestRenameAsideDefault(t *testing.T) {
	code, text := run(nil)
	if code != 0 || text != renameAsideText {
		t.Fatalf("exit %d\n%s", code, text)
	}
}

func TestTwoStep(t *testing.T) {
	code, text := run([]string{"-twostep"})
	if code != 1 || text != twostepText {
		t.Fatalf("exit %d\n%s", code, text)
	}
}

func TestBrokenVariant(t *testing.T) {
	code, text := run([]string{"-broken"})
	if code != 1 || text != brokenText {
		t.Fatalf("exit %d\n%s", code, text)
	}
	if strings.Contains(text, "re-check the Fingerprint") {
		t.Fatal("the broken variant re-checks the Fingerprint")
	}
}

func TestARecheckThatPassesAChangedTreeFails(t *testing.T) {
	saved := movedTreeRecheck
	t.Cleanup(func() { movedTreeRecheck = saved })
	movedTreeRecheck = func(from candidate) []step {
		out := recheckTheMovedTree(from)
		if from.unmatched {
			out = append(out, step{actRecheckMoved, candidate{phase: rechecked, unmatched: true}})
		}
		return out
	}

	code, text := run(nil)
	const want = `Rename-aside model.
The Fingerprint rule does not hold.
A Candidate that changed since the Plan was removed.

Trash
write the Plan
the other actor changes the Candidate
rename the Candidate aside inside its Root
re-check the moved tree
Trash

Delete
write the Plan
the other actor changes the Candidate
rename the Candidate aside inside its Root
re-check the moved tree
Delete
`
	if code != 1 || text != want {
		t.Fatalf("exit %d\n%s", code, text)
	}
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{
		{"-broken", "-twostep"},
		{"-fixed"},
		{"elsewhere"},
		{"-nope"},
	} {
		code, text := run(args)
		if code != 2 || !strings.HasPrefix(text, "usage:") {
			t.Fatalf("run %q exit %d\n%s", args, code, text)
		}
	}
}

func TestResultRecordsTheCheck(t *testing.T) {
	body, err := os.ReadFile("result.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	for _, part := range []string{renameAsideText, twostepText, brokenText} {
		if !strings.Contains(text, part) {
			t.Fatalf("result.md does not record:\n%s", part)
		}
	}
}
