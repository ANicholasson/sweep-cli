package scan

import (
	"path/filepath"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

// WithheldBy reports the Ignore path that keeps path. path is kept when it
// is that Ignore path, is beneath it, or holds it. The spelling from ignore
// is what is reported, and the earlier path in ignore wins. An empty list
// keeps nothing.
func WithheldBy(files Files, path string, ignore []string) (string, bool) {
	if len(ignore) == 0 {
		return "", false
	}
	for _, p := range ignore {
		if covers(files, p, path) || covers(files, path, p) {
			return p, true
		}
	}
	return "", false
}

// DropWithheld removes every Candidate WithheldBy keeps. An empty Ignore
// list returns candidates unchanged.
func DropWithheld(files Files, candidates []domain.Candidate, ignore []string) []domain.Candidate {
	if len(ignore) == 0 {
		return candidates
	}
	kept := make([]domain.Candidate, 0, len(candidates))
	for _, c := range candidates {
		if _, ok := WithheldBy(files, c.Path, ignore); !ok {
			kept = append(kept, c)
		}
	}
	return kept
}

// InsideIgnore reports the Ignore path that contains where, including where
// being that path. A path that only holds an Ignore path is not inside it.
func InsideIgnore(files Files, where string, ignore []string) (string, bool) {
	if len(ignore) == 0 {
		return "", false
	}
	for _, p := range ignore {
		if covers(files, p, where) {
			return p, true
		}
	}
	return "", false
}

// covers reports whether root is path or path is beneath root. A path
// safety can already judge is compared as written. Joining it to the
// current directory would miss that spelling. A relative path is made
// absolute first. When the spelling misses, every Link in both is
// followed, when the files port can follow them, and the two are compared
// in that form.
func covers(files Files, root, path string) bool {
	abs := root
	if _, _, ok := safety.Split(root); !ok {
		var err error
		abs, err = filepath.Abs(root)
		if err != nil {
			return false
		}
		abs = filepath.Clean(abs)
	}
	if safety.Beneath(abs, path, false) {
		return true
	}
	links, ok := files.(eachLink)
	if !ok {
		return false
	}
	formed, err := links.EachLink(abs)
	if err != nil {
		return false
	}
	target := path
	if full, err := links.EachLink(path); err == nil {
		target = full
	}
	return safety.Beneath(formed, target, false)
}
