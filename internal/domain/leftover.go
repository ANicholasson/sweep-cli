package domain

// RecordDir is the directory beside a Candidate, in the directory that holds
// the aside name, that keeps Leftover records. A Scan does not count the
// files there toward Last used.
const RecordDir = ".sweep-leftovers"

// Leftover is a record a Clean leaves when it stops after choosing an aside
// path and before the Candidate is trashed, deleted, or back at its path.
// Path is where the Candidate was. Aside is where it was going. Dir is the
// directory that holds this record, so a later Clean removes that file and
// not a record written beside a different Candidate. The record is removed
// once the Candidate is trashed, deleted, or back at its path.
type Leftover struct {
	Path  string
	Aside string
	Dir   string
}
