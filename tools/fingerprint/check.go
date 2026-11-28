package main

import "slices"

type candidate struct {
	phase     phase
	unmatched bool
}

type phase uint8

const (
	start phase = iota
	planned
	rechecked
	aside
	skipped
	trashed
	deleted
)

func (p phase) taken() bool {
	return p == trashed || p == deleted
}

type design uint8

const (
	recheckThenTake design = iota
	noRecheck
	renameAside
)

type removal uint8

const (
	toTrash removal = iota
	toDelete
)

func (how removal) word() string {
	switch how {
	case toTrash:
		return "Trash"
	case toDelete:
		return "Delete"
	default:
		panic(how)
	}
}

func (d design) title() string {
	switch d {
	case recheckThenTake:
		return "Real design."
	case noRecheck:
		return "Broken variant."
	case renameAside:
		return "Chosen fix."
	default:
		panic(d)
	}
}

const (
	actPlan         = "write the Plan"
	actChange       = "the other actor changes the Candidate"
	actBack         = "the other actor changes the Candidate back"
	actRecheck      = "re-check the Fingerprint"
	actSkip         = "Skip"
	actRename       = "rename the Candidate aside inside its Root"
	actRecheckMoved = "re-check the moved tree"
	actMoveBack     = "move the Candidate back"
)

type step struct {
	act       string
	candidate candidate
}

// pathOpen reports whether the other actor can still change the tree a
// later removal would take. After the chosen fix renames the Candidate
// aside, a change to the original path is not a change to that tree.
func pathOpen(d design, from candidate) bool {
	if from.phase.taken() || from.phase == aside {
		return false
	}
	if from.phase == rechecked && d == renameAside {
		return false
	}
	return true
}

func steps(d design, how removal, from candidate) []step {
	var out []step
	if pathOpen(d, from) {
		if from.unmatched {
			out = append(out, step{actBack, candidate{phase: from.phase, unmatched: false}})
		} else {
			out = append(out, step{actChange, candidate{phase: from.phase, unmatched: true}})
		}
	}
	switch from.phase {
	case start:
		out = append(out, step{actPlan, candidate{phase: planned, unmatched: false}})
	case planned:
		out = append(out, plannedSteps(d, how, from)...)
	case aside:
		out = append(out, asideSteps(d, from)...)
	case rechecked:
		out = append(out, recheckedSteps(d, how, from)...)
	}
	return out
}

func takenPhase(how removal) phase {
	if how == toTrash {
		return trashed
	}
	return deleted
}

func plannedSteps(d design, how removal, from candidate) []step {
	switch d {
	case recheckThenTake:
		if from.unmatched {
			return []step{{actSkip, candidate{phase: skipped, unmatched: true}}}
		}
		return []step{{actRecheck, candidate{phase: rechecked, unmatched: false}}}
	case noRecheck:
		return []step{{how.word(), candidate{phase: takenPhase(how), unmatched: from.unmatched}}}
	case renameAside:
		return []step{{actRename, candidate{phase: aside, unmatched: from.unmatched}}}
	default:
		panic(d)
	}
}

func recheckTheMovedTree(from candidate) []step {
	if from.unmatched {
		return []step{{actMoveBack, candidate{phase: skipped, unmatched: true}}}
	}
	return []step{{actRecheckMoved, candidate{phase: rechecked, unmatched: false}}}
}

var movedTreeRecheck = recheckTheMovedTree

func asideSteps(d design, from candidate) []step {
	if d != renameAside {
		return nil
	}
	return movedTreeRecheck(from)
}

func recheckedSteps(d design, how removal, from candidate) []step {
	switch d {
	case recheckThenTake, renameAside:
		return []step{{how.word(), candidate{phase: takenPhase(how), unmatched: from.unmatched}}}
	default:
		return nil
	}
}

type found struct {
	how     removal
	trace   []string
	matched bool
	skip    bool
	acts    map[string]bool
}

type node struct {
	candidate candidate
	prev      int
	act       string
}

func search(d design, how removal) found {
	nodes := []node{{prev: -1, candidate: candidate{phase: start}}}
	seen := map[candidate]bool{nodes[0].candidate: true}
	out := found{how: how, acts: map[string]bool{}}
	for i := 0; i < len(nodes); i++ {
		for _, s := range steps(d, how, nodes[i].candidate) {
			if seen[s.candidate] {
				continue
			}
			seen[s.candidate] = true
			out.acts[s.act] = true
			nodes = append(nodes, node{s.candidate, i, s.act})
			at := len(nodes) - 1
			if s.candidate.phase == skipped {
				out.skip = true
			}
			if s.candidate.phase == takenPhase(how) && !s.candidate.unmatched {
				out.matched = true
			}
			if s.candidate.phase.taken() && s.candidate.unmatched && out.trace == nil {
				out.trace = path(nodes, at)
			}
		}
	}
	return out
}

func path(nodes []node, i int) []string {
	var out []string
	for i > 0 {
		out = append(out, nodes[i].act)
		i = nodes[i].prev
	}
	slices.Reverse(out)
	return out
}

func directRemoval(d design) bool {
	for _, how := range []removal{toTrash, toDelete} {
		for _, unmatched := range []bool{false, true} {
			from := candidate{phase: planned, unmatched: unmatched}
			for _, s := range steps(d, how, from) {
				if s.candidate.phase.taken() {
					return true
				}
			}
		}
	}
	return false
}

func check(d design) (int, string) {
	var hits []found
	matched := map[removal]bool{}
	acts := map[string]bool{}
	skip := false
	for _, how := range []removal{toTrash, toDelete} {
		got := search(d, how)
		matched[how] = got.matched
		skip = skip || got.skip
		for act := range got.acts {
			acts[act] = true
		}
		if len(got.trace) > 0 {
			hits = append(hits, got)
		}
	}
	mechanism := acts[actRename] && acts[actRecheckMoved] && acts[actMoveBack] && !directRemoval(d)
	if !matched[toTrash] || !matched[toDelete] || (d != noRecheck && !skip) || (d == renameAside && !mechanism) {
		return 2, d.title() + "\nThe model does not cover the Clean.\n"
	}
	if len(hits) == 0 {
		return 0, d.title() + "\n" +
			"The Fingerprint rule holds.\n" +
			"A Candidate that changed since the Plan is never removed.\n" +
			"Rename the Candidate aside inside its Root, re-check that moved tree, then remove it or move it back.\n" +
			"Trash and Delete can each take a moved tree that still matches the Plan.\n" +
			"A changed Candidate is moved back.\n" +
			"A handle already open inside the Candidate can still change the moved tree after the re-check. That is left open.\n"
	}
	text := d.title() + "\n" +
		"The Fingerprint rule does not hold.\n" +
		"A Candidate that changed since the Plan was removed.\n"
	for _, hit := range hits {
		text += "\n" + hit.how.word() + "\n"
		for _, act := range hit.trace {
			text += act + "\n"
		}
	}
	return 1, text
}
