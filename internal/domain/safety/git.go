// Package safety holds the Safety rules. A Scan applies the Git rule and the
// Root rule, and a Clean calls the same checks again before it touches a path.
package safety

// State is what the Git rule knows about one path.
type State uint8

const (
	// Outside means the path is not inside a work tree. The Git rule does
	// not keep it.
	Outside State = iota + 1
	// Untracked means the path is inside a work tree and holds no file git
	// tracks. The Git rule does not keep it.
	Untracked
	// Tracked means a repository whose work tree contains the path tracks a
	// file beneath it, not only the nearest repository. The Git rule keeps
	// the path.
	Tracked
	// Unknown means git is missing or failed, so there is no answer. The
	// Git rule keeps the path.
	Unknown
)

// Git is the port that reports the State of a path, and whether a linked
// worktree can be reclaimed. It only reads.
type Git interface {
	State(path string) State
	// Reclaimable reports whether path is a linked worktree, not the main
	// one, with nothing uncommitted or untracked, whose commits exist on a
	// branch or remote, and which is not locked. A nested repository's
	// tracked files, a file an outer repository tracks, an index flag that
	// hides a local edit, a directory git could not list, or a lock from
	// git worktree lock, keep it from being reclaimed. A missing git, or
	// any failure, is false.
	Reclaimable(path string) bool
	// Linked reports whether path is a linked worktree root, not the main
	// one. It does not ask whether the worktree can be reclaimed. A missing
	// git, or any failure, is false.
	Linked(path string) bool
}

// Keeps reports whether the Git rule keeps path. A path it keeps is never
// a Candidate. It keeps a path that holds a file git tracks, and any path
// whose State git cannot report, because a missing git cannot say whether
// the path is inside a work tree.
func Keeps(git Git, path string) bool {
	switch git.State(path) {
	case Outside, Untracked:
		return false
	default:
		return true
	}
}
