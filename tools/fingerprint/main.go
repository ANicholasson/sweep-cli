// Command fingerprint checks the Fingerprint rule.
//
// A Clean records where a Candidate is going, renames it aside inside its
// Root, re-checks that moved tree, and then trashes, deletes, or moves it
// back. Another actor can change the Candidate between those steps. The
// property is that a Candidate that changed since the Plan is never
// removed, and that a stop after any step leaves it at its path, in the
// trash, deleted on request, or recorded as a leftover.
//
//	go run ./tools/fingerprint
//	go run ./tools/fingerprint -twostep
//	go run ./tools/fingerprint -broken
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

func main() {
	code, text := run(os.Args[1:])
	if code == 2 {
		fmt.Fprint(os.Stderr, text)
	} else {
		fmt.Print(text)
	}
	os.Exit(code)
}

func run(args []string) (int, string) {
	fs := flag.NewFlagSet("fingerprint", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	brokenFlag := fs.Bool("broken", false, "no re-check")
	twostepFlag := fs.Bool("twostep", false, "re-check and removal as two steps")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || (*brokenFlag && *twostepFlag) {
		return 2, "usage: fingerprint [-broken | -twostep]\n"
	}
	d := renameAside
	switch {
	case *brokenFlag:
		d = noRecheck
	case *twostepFlag:
		d = recheckThenTake
	}
	return check(d)
}
