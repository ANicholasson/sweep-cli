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
	recheckAndTake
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
	case recheckAndTake:
		return "Chosen fix."
	default:
		panic(d)
	}
}

const (
	actPlan    = "write the Plan"
	actChange  = "the other actor changes the Candidate"
	actBack    = "the other actor changes the Candidate back"
	actRecheck = "re-check the Fingerprint"
	actSkip    = "Skip"
)

type step struct {
	act       string
	candidate candidate
}

func steps(d design, how removal, from candidate) []step {
	var out []step
	if !from.phase.taken() {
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
	case rechecked:
		if d == recheckThenTake {
			out = append(out, step{how.word(), candidate{phase: takenPhase(how), unmatched: from.unmatched}})
		}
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
	case recheckAndTake:
		if from.unmatched {
			return []step{{actSkip, candidate{phase: skipped, unmatched: true}}}
		}
		act := how.word() + " while the Fingerprint matches"
		return []step{{act, candidate{phase: takenPhase(how), unmatched: false}}}
	default:
		panic(d)
	}
}

type found struct {
	how     removal
	trace   []string
	matched bool
	skip    bool
}

type node struct {
	candidate candidate
	prev      int
	act       string
}

func search(d design, how removal) found {
	nodes := []node{{prev: -1, candidate: candidate{phase: start}}}
	seen := map[candidate]bool{nodes[0].candidate: true}
	out := found{how: how}
	for i := 0; i < len(nodes); i++ {
		for _, s := range steps(d, how, nodes[i].candidate) {
			if seen[s.candidate] {
				continue
			}
			seen[s.candidate] = true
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

func check(d design) (int, string) {
	var hits []found
	matched := map[removal]bool{}
	skip := false
	for _, how := range []removal{toTrash, toDelete} {
		got := search(d, how)
		matched[how] = got.matched
		skip = skip || got.skip
		if len(got.trace) > 0 {
			hits = append(hits, got)
		}
	}
	if !matched[toTrash] || !matched[toDelete] || (d != noRecheck && !skip) {
		return 2, d.title() + "\nThe model does not cover the Clean.\n"
	}
	if len(hits) == 0 {
		return 0, d.title() + "\n" +
			"The Fingerprint rule holds.\n" +
			"A Candidate that changed since the Plan is never removed.\n" +
			"Trash and Delete can each take a Candidate that still matches the Plan.\n" +
			"A changed Candidate can be a Skip.\n"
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
