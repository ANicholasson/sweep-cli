package domain

// Ecosystem is a toolchain whose leftovers sweep knows. A user picks one by
// its Name, so no two Ecosystems share a Name, whatever the case.
type Ecosystem struct {
	Name  string
	Rules []Rule
}

// Rule is one pattern in an Ecosystem that recognises a Candidate.
type Rule struct {
	Kind   Kind
	Reason Reason
	Where  where
}

// Reason is the sentence a Rule gives for why its Candidates are safe to
// reclaim.
type Reason string

// InProject finds a Candidate beneath the directory that holds Manifest.
// Candidate is one file name, or a slash-separated path of file names. The
// last name is the Candidate. The names before it are directories the Scan
// leaves in place. Manifest is one file name in that directory.
type InProject struct {
	Manifest  string
	Candidate string
}

// InSharedCache finds a Shared cache at its location on each operating
// system. A location is a slash-separated path inside the home directory. An
// empty one means the cache does not exist on that operating system.
type InSharedCache struct {
	Linux, MacOS, Windows string
	// Split makes each entry directly inside the cache its own Candidate.
	// Unset, the whole cache is one Candidate.
	Split bool
	// Prefix, when set with Split, keeps a direct entry only when it is a
	// directory whose name begins with Prefix.
	Prefix string
}

// LinkedWorktree finds a linked git worktree. The repository's main
// worktree is never a Candidate. The directory is a Candidate only when
// the Git port says it can be reclaimed.
type LinkedWorktree struct{}

type where interface{ where() }

func (InProject) where()      {}
func (InSharedCache) where()  {}
func (LinkedWorktree) where() {}

// SharedCache reports whether the Rule finds a Shared cache.
func (r Rule) SharedCache() bool {
	_, ok := r.Where.(InSharedCache)
	return ok
}
