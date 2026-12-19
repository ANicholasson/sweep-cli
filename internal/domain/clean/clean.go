// Package clean carries out a Plan. It reads the file tree only through
// scan.Files, asks the Git rule only through safety.Git, and moves or
// deletes a Candidate only through Trash.
package clean

import (
	"errors"
	"io/fs"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/plan"
	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
)

// Trash moves a path into the operating system's trash, where it can be
// restored, or deletes it. Move never deletes. When Move returns an error,
// the path is still where it was. When Delete returns an error, part of
// the path may already be gone.
//
// root is the Root the path was reached from. A Link above that Root may
// be followed, because that is how the caller spelled it. A Link beneath
// the Root is refused.
//
// RenameAside renames path to a free name inside root and returns that
// path. A Candidate that is its own Root is renamed to a name inside that
// Root. The tree is not deleted. On error, path is unchanged.
// MoveBack renames held to path and does not replace a path that is already
// there. On error, held stays inside root. MoveAs moves the tree at held
// into the trash and records path as where it came from. MoveAs never
// deletes. On error, held is unchanged. Release removes path when it is
// still the empty directory id names. A missing path, a Link, a different
// file, and a directory that holds a name are left alone. Release does not
// follow a Link, and it does not touch a path outside root.
//
// RenameAside writes a Leftover record beside the Candidate, in the
// directory that holds the aside name, before it renames, so a stop leaves
// the original path and the aside path. Clear removes that record. Records
// lists the records under root. PutBack puts a leftover back at its
// original path, or leaves it when that path is already there.
type Trash interface {
	Move(root, path string) error
	Restore(root, path string) error
	Delete(root, path string) error
	RenameAside(root, path string) (string, error)
	MoveBack(root, held, path string) error
	MoveAs(root, held, path string) error
	Release(root, path string, id scan.FileID) error
	Records(root string) ([]domain.Leftover, error)
	PutBack(root string, item domain.Leftover) (PutResult, error)
	Clear(root, path string) error
}

// PutResult is what PutBack did with one Leftover.
type PutResult uint8

const (
	// PutCleared means the record is gone because the Candidate is already
	// at its path, in the trash, or deleted.
	PutCleared PutResult = iota
	// PutRestored means the Candidate is back at its path and the record is gone.
	PutRestored
	// PutLeft means the original path is already there, so it was not
	// replaced. The record stays.
	PutLeft
)

type Removal uint8

const (
	ToTrash Removal = iota
	ToDelete
)

// Rule is the Safety rule that made a Skip.
type Rule uint8

const (
	// Git is the Git rule.
	Git Rule = iota + 1
	// Root is the Root rule.
	Root
	// Fingerprint is the Fingerprint rule.
	Fingerprint
)

// String is the rule's name as the glossary writes it.
func (r Rule) String() string {
	switch r {
	case Git:
		return "Git rule"
	case Root:
		return "Root rule"
	case Fingerprint:
		return "Fingerprint rule"
	default:
		return ""
	}
}

// Item is one Candidate a Clean acted on, with the Size the Plan recorded.
type Item struct {
	Path string
	Size domain.Size
}

// Skip is a Candidate a Safety rule kept. A Git or Root skip is not
// renamed. A Fingerprint skip is back at its path, and nothing inside it
// was removed.
type Skip struct {
	Item
	Rule Rule
}

// Failure is a Candidate that could not be trashed or deleted. A failed
// Trash is still at its path. A failed Delete may be partly gone. A failed
// move back leaves the tree at the name it was renamed to.
type Failure struct {
	Item
	Err error
}

// Result is what a Clean did. Trashed space was moved to the trash and is
// not reclaimed. Deleted space is reclaimed. Restored are leftovers put
// back at their original path. Left are leftovers that stayed because the
// original path was already there. NotReached are Candidates a keyboard
// interrupt kept this Clean from starting.
type Result struct {
	How        Removal
	Trashed    []Item
	Deleted    []Item
	Skipped    []Skip
	Failed     []Failure
	Restored   []domain.Leftover
	Left       []domain.Leftover
	NotReached []Item
}

type reached int

const (
	reachOK reached = iota
	reachOutside
	reachLink
	reachGone
	reachBlocked
)

// Run carries out p. Each Candidate is judged on its own, immediately
// before it is trashed or deleted, and one Candidate does not stop the rest.
//
// The Root rule comes first. The Candidate is reached from a Root one
// component at a time, and a Link on that walk is a Skip. Nothing under
// the Link is listed, so a directory above the Candidate that was swapped
// for a Link is not followed.
//
// The Git rule is next. A path the Git rule keeps is a Skip, and so is a
// Candidate that holds a directory that cannot be read, because a
// repository with tracked files could be inside it. A linked worktree is
// a Skip unless the Git port still says it can be reclaimed. That includes
// one whose files git no longer tracks, and one locked after the Plan.
// It is not treated as an ordinary untracked directory.
//
// The Fingerprint rule is last. The Candidate is renamed aside inside its
// Root, and the Fingerprint is read from that moved tree. A match is
// trashed or deleted there. A mismatch, or a Fingerprint that cannot be
// read, moves the Candidate back and is a Skip. A change to the original
// path after the rename is not a change to the moved tree. A Candidate
// that is its own Root is renamed to a name inside that Root.
//
// Leftovers under the Plan's Roots are put back before any of that. A path
// that was put back in this run is not removed. stop reports a keyboard
// interrupt. The Candidate in hand is finished or moved back, and every
// Candidate not started is NotReached. A nil stop never interrupts.
func Run(files scan.Files, git safety.Git, bin Trash, p plan.Plan, removal Removal, stop func() bool) Result {
	if stop == nil {
		stop = func() bool { return false }
	}
	out := Result{How: removal}
	hold := map[string]bool{}
	for _, root := range p.Roots {
		items, err := bin.Records(string(root))
		if err != nil {
			out.Failed = append(out.Failed, Failure{Item: Item{Path: string(root)}, Err: err})
			continue
		}
		for _, item := range items {
			result, putErr := bin.PutBack(string(root), item)
			if putErr != nil {
				out.Failed = append(out.Failed, Failure{Item: Item{Path: item.Path}, Err: putErr})
				out.Left = append(out.Left, item)
				hold[item.Path] = true
				continue
			}
			switch result {
			case PutRestored:
				out.Restored = append(out.Restored, item)
				hold[item.Path] = true
			case PutLeft:
				out.Left = append(out.Left, item)
				hold[item.Path] = true
			}
		}
	}
	for i, c := range p.Picked {
		item := Item{Path: c.Path, Size: c.Fingerprint.Size}
		if stop() {
			for _, rest := range p.Picked[i:] {
				out.NotReached = append(out.NotReached, Item{Path: rest.Path, Size: rest.Fingerprint.Size})
			}
			return out
		}
		if hold[c.Path] {
			continue
		}
		root, how := reach(files, p.Roots, c.Path)
		switch how {
		case reachOutside, reachLink, reachBlocked:
			out.Skipped = append(out.Skipped, Skip{Item: item, Rule: Root})
			continue
		case reachGone:
			out.Skipped = append(out.Skipped, Skip{Item: item, Rule: Fingerprint})
			continue
		}
		if !readable(files, c.Path) || gitKeeps(git, c.Path) {
			out.Skipped = append(out.Skipped, Skip{Item: item, Rule: Git})
			continue
		}
		before, err := files.Space(c.Path)
		if err != nil {
			out.Skipped = append(out.Skipped, Skip{Item: item, Rule: Fingerprint})
			continue
		}
		held, err := bin.RenameAside(string(root), c.Path)
		if err != nil {
			out.Failed = append(out.Failed, Failure{Item: item, Err: err})
			continue
		}
		same, err := plan.MatchTree(files, c.Path, held, before.Bytes, c.Fingerprint)
		if stop() {
			if backErr := bin.MoveBack(string(root), held, c.Path); backErr != nil {
				out.Failed = append(out.Failed, Failure{Item: item, Err: backErr})
			} else {
				_ = bin.Clear(string(root), c.Path)
				out.Restored = append(out.Restored, domain.Leftover{Path: c.Path, Aside: held})
			}
			for _, rest := range p.Picked[i+1:] {
				out.NotReached = append(out.NotReached, Item{Path: rest.Path, Size: rest.Fingerprint.Size})
			}
			return out
		}
		if err != nil || !same {
			if backErr := bin.MoveBack(string(root), held, c.Path); backErr != nil {
				out.Failed = append(out.Failed, Failure{Item: item, Err: backErr})
				continue
			}
			_ = bin.Clear(string(root), c.Path)
			out.Skipped = append(out.Skipped, Skip{Item: item, Rule: Fingerprint})
			continue
		}
		if removal == ToDelete {
			err = bin.Delete(string(root), held)
		} else {
			err = bin.MoveAs(string(root), held, c.Path)
		}
		if err != nil {
			if backErr := bin.MoveBack(string(root), held, c.Path); backErr != nil {
				err = errors.Join(err, backErr)
			} else {
				_ = bin.Clear(string(root), c.Path)
			}
			out.Failed = append(out.Failed, Failure{Item: item, Err: err})
			continue
		}
		_ = bin.Clear(string(root), c.Path)
		if space, spaceErr := files.Space(c.Path); spaceErr == nil && space.File == c.Fingerprint.ID {
			if relErr := bin.Release(string(root), c.Path, c.Fingerprint.ID); relErr != nil {
				out.Failed = append(out.Failed, Failure{Item: item, Err: relErr})
				continue
			}
		}
		if removal == ToDelete {
			out.Deleted = append(out.Deleted, item)
			continue
		}
		out.Trashed = append(out.Trashed, item)
	}
	return out
}

// gitKeeps reports whether the Git rule keeps path. A linked worktree is
// kept unless it can still be reclaimed, even when it holds no tracked
// file of its own. Any other path is kept when it holds a file git tracks
// or git cannot answer.
func gitKeeps(git safety.Git, path string) bool {
	if git.Linked(path) {
		return !git.Reclaimable(path)
	}
	return safety.Keeps(git, path)
}

// reach walks from the shallowest Root that contains candidate, one
// component at a time. It lists only a directory it has already seen is
// not a Link, and it takes the next path from that listing.
func reach(files scan.Files, roots []domain.Root, candidate string) (domain.Root, reached) {
	root, ok := shallowest(roots, candidate)
	if !ok {
		return "", reachOutside
	}
	parts, ok := steps(string(root), candidate)
	if !ok {
		return "", reachOutside
	}
	current := string(root)
	if len(parts) == 0 {
		return root, listed(files, current)
	}
	for i, name := range parts {
		entries, err := files.List(current)
		if err != nil {
			return "", listedErr(err)
		}
		var found scan.Entry
		seen := false
		for _, e := range entries {
			if e.Name == name {
				found = e
				seen = true
				break
			}
		}
		if !seen {
			return "", reachGone
		}
		if found.Is == scan.Link {
			return "", reachLink
		}
		if found.Is != scan.Dir && found.Is != scan.File {
			return "", reachBlocked
		}
		if i < len(parts)-1 {
			if found.Is != scan.Dir {
				return "", reachGone
			}
			current = found.Path
		}
	}
	return root, reachOK
}

func listed(files scan.Files, dir string) reached {
	if _, err := files.List(dir); err != nil {
		return listedErr(err)
	}
	return reachOK
}

func listedErr(err error) reached {
	if errors.Is(err, fs.ErrNotExist) {
		return reachGone
	}
	return reachBlocked
}

func shallowest(roots []domain.Root, candidate string) (domain.Root, bool) {
	var best domain.Root
	bestN := -1
	for _, root := range roots {
		if !safety.Beneath(string(root), candidate, false) {
			continue
		}
		_, parts, ok := safety.Split(string(root))
		if !ok {
			continue
		}
		if bestN < 0 || len(parts) < bestN {
			best = root
			bestN = len(parts)
		}
	}
	return best, bestN >= 0
}

func steps(root, candidate string) ([]string, bool) {
	_, rp, rok := safety.Split(root)
	_, cp, cok := safety.Split(candidate)
	if !rok || !cok || len(cp) < len(rp) {
		return nil, false
	}
	for i := range rp {
		if rp[i] != cp[i] {
			return nil, false
		}
	}
	return cp[len(rp):], true
}

// readable reports whether every directory inside path can be listed.
// A Link is not entered. A directory that cannot be listed hides whatever
// is inside it, so the caller keeps the Candidate.
func readable(files scan.Files, path string) bool {
	seen := map[scan.FileID]bool{}
	var walk func(string) bool
	walk = func(dir string) bool {
		entries, err := files.List(dir)
		if err != nil {
			return errors.Is(err, scan.ErrNotDir) && dir == path
		}
		for _, e := range entries {
			if e.Is != scan.Dir || !safety.Beneath(path, e.Path, false) {
				continue
			}
			space, err := files.Space(e.Path)
			if err != nil {
				return false
			}
			if seen[space.File] {
				continue
			}
			seen[space.File] = true
			if !walk(e.Path) {
				return false
			}
		}
		return true
	}
	return walk(path)
}
