// Package report prints what a Scan found, what a dry run decided, and what
// a Clean did.
package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/visible"
)

// Format is how a report is written. Only Table and JSON exist.
type Format struct{ name string }

var (
	// Table is for a person.
	Table = Format{"table"}
	// JSON is for a script: one document, whose shape is scanV1.
	JSON = Format{"json"}
)

// Scan writes everything a Scan found: the configuration file it read, the
// Roots it used, each Candidate grouped by Project with its path, Size,
// Kind, Last used, Stale mark and Reason, Docker data on a line of its own,
// and every path it could not read.
//
// The Table:
//
//	Configuration
//	  /config/sweep/config.toml
//
//	Roots
//	  /work/projects
//	  /home/ada/.npm/_cacache  added by sweep
//
//	/work/projects/web-app
//	SIZE      KIND          PATH                                 LAST USED             STALE  REASON
//	84.0 KiB  Dependencies  /work/projects/web-app/node_modules  2026-09-25 12:00:00Z  stale  npm install puts it back from package.json and the lockfile.
//
//	Held elsewhere, so this Size may be more than a Clean gets back
//	  /work/projects/web-app/node_modules
//
//	Docker data  1.2 GiB  reported only
//
//	Not read, so the list may be short and a Size may be low
//	  /work/projects/locked: open /work/projects/locked: permission denied
//
//	Git could not answer, so a path it might track is not a Candidate
//	  /work/projects/app/node_modules
//
// A control character in a path or a name is written as a visible
// escape, so it cannot change the terminal. The JSON keeps the real
// path, escaped only as JSON requires.
//
// With no Candidate the table is the line "No Candidates." A Leftover record
// is listed with its original path and its aside path. The JSON lists those
// in leftovers. A Candidate with no Project is grouped under "(no Project)".
// A Shared cache is grouped
// under "Shared caches", apart from the Candidates beneath the Roots the
// user gave. A Root sweep added is marked "added by sweep". When a file
// inside a Candidate has a hard link outside it, the table names that
// Candidate under "Held elsewhere, so this Size may be more than a Clean
// gets back". That section is absent when every hard link to those files
// is inside its Candidate. Docker data is never a row of that table. When
// it could not be read the line names why, such as "Docker data  docker is
// not running", and it has no size. The not-read section is there only when
// something was not read. With no configuration file the first section says
// none. The git section is there only when git is missing or could not
// answer. Those paths are not Candidates. The JSON lists them in
// unanswered, each with the error "git could not answer", and that list is
// empty when git could answer. held_elsewhere is true on a Candidate the
// table names in that section, and false on every other Candidate.
func Scan(w io.Writer, result scan.Result, format Format) error {
	var out bytes.Buffer
	if format == JSON {
		encoder := json.NewEncoder(&out)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(toV1(result)); err != nil {
			return err
		}
	} else {
		table(&out, result)
	}
	_, err := w.Write(out.Bytes())
	return err
}

func writeConfiguration(out *bytes.Buffer, path string) {
	out.WriteString("Configuration\n")
	if path == "" {
		path = "none"
	}
	fmt.Fprintf(out, "  %s\n\n", visible.Text(path))
}

func table(out *bytes.Buffer, result scan.Result) {
	writeConfiguration(out, result.Configuration)
	writeRoots(out, result.Roots, result.Added)
	if len(result.Candidates) == 0 {
		out.WriteString("No Candidates.\n")
	} else {
		for i, g := range grouped(result.Candidates) {
			if i > 0 {
				out.WriteString("\n")
			}
			fmt.Fprintf(out, "%s\n", visible.Text(g.heading))
			columns := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(columns, "SIZE\tKIND\tPATH\tLAST USED\tSTALE\tREASON")
			for _, c := range g.candidates {
				mark := ""
				if c.Stale {
					mark = "stale"
				}
				_, _ = fmt.Fprintf(columns, "%s\t%s\t%s\t%s\t%s\t%s\n", human(c.Size), c.Rule.Kind, visible.Text(c.Path), when(c.LastUsed), mark, c.Rule.Reason)
			}
			_ = columns.Flush()
		}
	}
	writeHeldElsewhere(out, result.Candidates)
	writeDocker(out, result.DockerData)
	writeUnreadable(out, result.Unreadable)
	writeUnanswered(out, result.Unanswered)
	writeLeftovers(out, result.Leftovers)
}

func writeRoots(out *bytes.Buffer, roots, added []domain.Root) {
	mark := map[domain.Root]bool{}
	for _, root := range added {
		mark[root] = true
	}
	out.WriteString("Roots\n")
	for _, root := range roots {
		if mark[root] {
			fmt.Fprintf(out, "  %s  added by sweep\n", visible.Text(string(root)))
			continue
		}
		fmt.Fprintf(out, "  %s\n", visible.Text(string(root)))
	}
	out.WriteString("\n")
}

func writeHeldElsewhere(out *bytes.Buffer, candidates []domain.Candidate) {
	var paths []string
	for _, c := range candidates {
		if c.HeldElsewhere {
			paths = append(paths, c.Path)
		}
	}
	if len(paths) == 0 {
		return
	}
	out.WriteString("\nHeld elsewhere, so this Size may be more than a Clean gets back\n")
	for _, p := range paths {
		fmt.Fprintf(out, "  %s\n", visible.Text(p))
	}
}

func writeUnreadable(out *bytes.Buffer, unread []scan.Unreadable) {
	if len(unread) == 0 {
		return
	}
	out.WriteString("\nNot read, so the list may be short and a Size may be low\n")
	for _, u := range unread {
		fmt.Fprintf(out, "  %s: %s\n", visible.Text(u.Path), visible.Text(fmt.Sprint(u.Err)))
	}
}

func writeLeftovers(out *bytes.Buffer, leftovers []domain.Leftover) {
	if len(leftovers) == 0 {
		return
	}
	out.WriteString("\nLeftover, from a Clean that did not finish\n")
	for _, item := range leftovers {
		fmt.Fprintf(out, "  %s\n  aside %s\n", visible.Text(item.Path), visible.Text(item.Aside))
	}
}

func writeUnanswered(out *bytes.Buffer, paths []string) {
	if len(paths) == 0 {
		return
	}
	out.WriteString("\nGit could not answer, so a path it might track is not a Candidate\n")
	for _, p := range paths {
		fmt.Fprintf(out, "  %s\n", visible.Text(p))
	}
}

// writeDocker prints Docker data on one line, apart from the Candidate
// table. A size that was read is marked reported only. Otherwise the line
// is the reason it was not read, and the Scan is still complete.
func writeDocker(out *bytes.Buffer, data domain.DockerData) {
	out.WriteString("\n")
	if size, ok := data.Size(); ok {
		fmt.Fprintf(out, "Docker data  %s  %s\n", human(size), data.Mark())
		return
	}
	fmt.Fprintf(out, "Docker data  %s\n", data.Mark())
}

// scanV1 is the JSON of a Scan. A change that could break a script raises
// its version.
//
// Every list is written as [] when it is empty, never null. Size is in
// bytes. Kind is the Kind's name as GLOSSARY.md writes it. configuration
// is the file that was read, or "" when there was none. project is the
// Project's path, or "" when the Candidate has none. last_used is UTC.
// stale is true when the Scan marked the Candidate Stale. held_elsewhere
// is true when a file inside the Candidate has a hard link outside it.
// added lists the Roots sweep added, and those paths are also in roots.
// unanswered lists every path kept because git is missing or could not
// answer. leftovers lists every record a Clean left, each with its original
// path and its aside path, and is empty when none is left. dockerData is
// Docker data, never an entry of candidates.
type scanV1 struct {
	Version       int            `json:"version"`
	Configuration string         `json:"configuration"`
	Roots         []string       `json:"roots"`
	Added         []string       `json:"added"`
	Candidates    []candidateV1  `json:"candidates"`
	Unreadable    []unreadableV1 `json:"unreadable"`
	Unanswered    []unansweredV1 `json:"unanswered"`
	Leftovers     []leftoverV1   `json:"leftovers"`
	DockerData    dockerV1       `json:"dockerData"`
}

// leftoverV1 is one record a Clean left: the original path and the aside path.
type leftoverV1 struct {
	Path  string `json:"path"`
	Aside string `json:"aside"`
}

// dockerV1 is Docker data. size is set only when it was read, in bytes,
// including zero. mark is the words the table shows.
type dockerV1 struct {
	Size *int64 `json:"size,omitempty"`
	Mark string `json:"mark"`
}

type candidateV1 struct {
	Path          string    `json:"path"`
	Size          int64     `json:"size"`
	Kind          string    `json:"kind"`
	Ecosystem     string    `json:"ecosystem"`
	Reason        string    `json:"reason"`
	Project       string    `json:"project"`
	LastUsed      time.Time `json:"last_used"`
	Stale         bool      `json:"stale"`
	HeldElsewhere bool      `json:"held_elsewhere"`
}

type unreadableV1 struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

type unansweredV1 struct {
	Path  string `json:"path"`
	Error string `json:"error"`
}

func toV1(result scan.Result) scanV1 {
	out := scanV1{Version: 1, Configuration: result.Configuration, Roots: []string{}, Added: []string{}, Candidates: []candidateV1{}, Unreadable: []unreadableV1{}, Unanswered: []unansweredV1{}, Leftovers: []leftoverV1{}}
	for _, root := range result.Roots {
		out.Roots = append(out.Roots, string(root))
	}
	for _, root := range result.Added {
		out.Added = append(out.Added, string(root))
	}
	for _, c := range result.Candidates {
		out.Candidates = append(out.Candidates, candidateV1{
			Path:          c.Path,
			Size:          int64(c.Size),
			Kind:          c.Rule.Kind.String(),
			Ecosystem:     c.Ecosystem,
			Reason:        string(c.Rule.Reason),
			Project:       c.Project,
			LastUsed:      c.LastUsed.UTC(),
			Stale:         c.Stale,
			HeldElsewhere: c.HeldElsewhere,
		})
	}
	for _, u := range result.Unreadable {
		out.Unreadable = append(out.Unreadable, unreadableV1{Path: u.Path, Error: u.Err.Error()})
	}
	for _, p := range result.Unanswered {
		out.Unanswered = append(out.Unanswered, unansweredV1{Path: p, Error: "git could not answer"})
	}
	for _, item := range result.Leftovers {
		out.Leftovers = append(out.Leftovers, leftoverV1{Path: item.Path, Aside: item.Aside})
	}
	out.DockerData.Mark = result.DockerData.Mark()
	if size, ok := result.DockerData.Size(); ok {
		n := int64(size)
		out.DockerData.Size = &n
	}
	return out
}

type projectGroup struct {
	heading    string
	candidates []domain.Candidate
}

func grouped(candidates []domain.Candidate) []projectGroup {
	var out []projectGroup
	index := map[string]int{}
	shared := -1
	for _, c := range candidates {
		if _, ok := c.Rule.Where.(domain.InSharedCache); ok {
			if shared < 0 {
				out = append(out, projectGroup{heading: "Shared caches", candidates: []domain.Candidate{c}})
				shared = len(out) - 1
				continue
			}
			out[shared].candidates = append(out[shared].candidates, c)
			continue
		}
		heading := c.Project
		if heading == "" {
			heading = "(no Project)"
		}
		if i, ok := index[c.Project]; ok {
			out[i].candidates = append(out[i].candidates, c)
			continue
		}
		index[c.Project] = len(out)
		out = append(out, projectGroup{heading: heading, candidates: []domain.Candidate{c}})
	}
	return out
}

func when(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05Z")
}

func human(size domain.Size) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	value, unit := float64(size)/1024, 0
	for value >= 1024 && unit < 3 {
		value, unit = value/1024, unit+1
	}
	return fmt.Sprintf("%.1f %s", value, [...]string{"KiB", "MiB", "GiB", "TiB"}[unit])
}
