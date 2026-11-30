// Command fingerprint checks the Fingerprint rule.
//
// A Clean writes a Plan, re-checks the Fingerprint, and then trashes or
// deletes. Another actor can change the Candidate between any of those
// steps. The property is that a Candidate that changed since the Plan is
// never removed.
//
//	go run ./tools/fingerprint
//	go run ./tools/fingerprint -broken
//	go run ./tools/fingerprint -fixed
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
	fixedFlag := fs.Bool("fixed", false, "rename aside, re-check the moved tree, then remove or move back")
	if err := fs.Parse(args); err != nil || fs.NArg() != 0 || (*brokenFlag && *fixedFlag) {
		return 2, "usage: fingerprint [-broken | -fixed]\n"
	}
	d := recheckThenTake
	switch {
	case *brokenFlag:
		d = noRecheck
	case *fixedFlag:
		d = renameAside
	}
	return check(d)
}
