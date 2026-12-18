package domain

// Leftover is a record a Clean leaves when it stops after choosing an aside
// path and before the Candidate is trashed, deleted, or back at its path.
// Path is where the Candidate was. Aside is where it was going. The record
// is removed once the Candidate is trashed, deleted, or back at its path.
type Leftover struct {
	Path  string
	Aside string
}
