package sweeptest

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
)

// Trash is the fake of clean.Trash. It moves paths inside Files and can
// put them back as the same files. Delete removes them and cannot put
// them back. Fail, when set for a path, makes Move and Delete return that
// error and leave the path in place. Before runs at the start of Move and
// Delete, which is after a Clean has re-checked the path.
type Trash struct {
	Files  *Files
	Fail   map[string]error
	Before func(path string)
	Moved  []string
	held   map[string][]held
	notes  []domain.Leftover
}

type held struct {
	name   string
	parent string
	nodes  map[string]*fakeNode
}

var _ clean.Trash = (*Trash)(nil)

// NewTrash moves paths in files.
func NewTrash(files *Files) *Trash {
	return &Trash{Files: files, held: map[string][]held{}}
}

// Move takes path out of Files. A path in Fail is left in place.
// The first argument is the Root a real trash follows a Link down to.
// The fake has no Links, so it is ignored.
func (t *Trash) Move(_, p string) error {
	saved, err := t.take("move", p)
	if err != nil {
		return err
	}
	t.held[p] = append(t.held[p], saved)
	t.Moved = append(t.Moved, p)
	return nil
}

func (t *Trash) Delete(_, p string) error {
	_, err := t.take("delete", p)
	if err != nil {
		return err
	}
	t.forget(p)
	return nil
}

func (t *Trash) RenameAside(root, p string) (string, error) {
	parent := path.Dir(p)
	if p != root && (parent == root || strings.HasPrefix(parent, root+"/")) {
		if t.Files.nodes[parent] == nil || t.Files.nodes[p] == nil {
			return "", &fs.PathError{Op: "move", Path: p, Err: fs.ErrNotExist}
		}
		base := path.Base(p)
		for n := 1; n < 100000; n++ {
			dest := parent + "/" + fmt.Sprintf(".%s.aside.%d", base, n)
			if _, ok := t.Files.nodes[dest]; ok {
				continue
			}
			t.remember(p, dest)
			t.rekey(p, dest)
			return dest, nil
		}
		return "", errors.New("no free name")
	}
	return t.renameInside(p)
}

func (t *Trash) renameInside(p string) (string, error) {
	n := t.Files.nodes[p]
	if n == nil || n.is != scan.Dir {
		return "", &fs.PathError{Op: "move", Path: p, Err: fs.ErrNotExist}
	}
	base := path.Base(p)
	var dest, name string
	for i := 1; i < 100000; i++ {
		name = fmt.Sprintf(".%s.aside.%d", base, i)
		dest = p + "/" + name
		if _, ok := t.Files.nodes[dest]; !ok {
			break
		}
		dest = ""
	}
	if dest == "" {
		return "", errors.New("no free name")
	}
	t.remember(p, dest)
	t.Files.nodes[dest] = &fakeNode{
		is:       scan.Dir,
		space:    scan.Space{Bytes: n.space.Bytes, File: scan.FileID{Volume: n.space.File.Volume, File: n.space.File.File + 100000}},
		modified: n.modified,
	}
	// Adding the aside name grows the directory's allocation, and moving
	// the other names out does not shrink it.
	n.space.Bytes += DirSpace
	n.inside = append(n.inside, name)
	slices.Sort(n.inside)
	children := append([]string{}, n.inside...)
	for _, child := range children {
		if child == name {
			continue
		}
		t.rekey(p+"/"+child, dest+"/"+child)
	}
	return dest, nil
}

func (t *Trash) MoveBack(_, held, p string) error {
	if strings.HasPrefix(held, p+"/") {
		if err := t.restoreInside(held, p); err != nil {
			return err
		}
		t.forget(p)
		return nil
	}
	if _, ok := t.Files.nodes[p]; ok {
		return &fs.PathError{Op: "move", Path: held, Err: fs.ErrExist}
	}
	if t.Files.nodes[path.Dir(p)] == nil || t.Files.nodes[held] == nil {
		return &fs.PathError{Op: "move", Path: held, Err: fs.ErrNotExist}
	}
	t.rekey(held, p)
	t.forget(p)
	return nil
}

func (t *Trash) restoreInside(held, p string) error {
	n := t.Files.nodes[held]
	if n == nil {
		return &fs.PathError{Op: "move", Path: held, Err: fs.ErrNotExist}
	}
	children := append([]string{}, n.inside...)
	for _, child := range children {
		t.rekey(held+"/"+child, p+"/"+child)
	}
	parent := t.Files.nodes[p]
	name := path.Base(held)
	i := slices.Index(parent.inside, name)
	if i >= 0 {
		parent.inside = slices.Delete(parent.inside, i, i+1)
	}
	delete(t.Files.nodes, held)
	return nil
}

func (t *Trash) Release(_, p string, id scan.FileID) error {
	n := t.Files.nodes[p]
	if n == nil || n.is != scan.Dir || len(n.inside) != 0 || n.space.File != id {
		return nil
	}
	parent := t.Files.nodes[path.Dir(p)]
	if parent != nil {
		name := path.Base(p)
		i := slices.Index(parent.inside, name)
		if i >= 0 {
			parent.inside = slices.Delete(parent.inside, i, i+1)
		}
	}
	delete(t.Files.nodes, p)
	return nil
}

func (t *Trash) MoveAs(_, held, p string) error {
	saved, err := t.take("move", held)
	if err != nil {
		return err
	}
	rewritten := map[string]*fakeNode{}
	for q, n := range saved.nodes {
		rewritten[p+strings.TrimPrefix(q, held)] = n
	}
	saved.nodes = rewritten
	saved.parent = path.Dir(p)
	saved.name = path.Base(p)
	t.held[p] = append(t.held[p], saved)
	t.Moved = append(t.Moved, p)
	t.forget(p)
	t.forget(held)
	return nil
}

func (t *Trash) Records(root string) ([]domain.Leftover, error) {
	var out []domain.Leftover
	for _, note := range t.notes {
		if note.Path == root || strings.HasPrefix(note.Path, root+"/") || note.Aside == root || strings.HasPrefix(note.Aside, root+"/") {
			out = append(out, note)
		}
	}
	return out, nil
}

func (t *Trash) Clear(_, p string) error {
	t.forget(p)
	return nil
}

// Leave plants a leftover record, as a Clean would before it renamed.
func (t *Trash) Leave(path, aside string) {
	t.remember(path, aside)
}

func (t *Trash) PutBack(_ string, item domain.Leftover) (clean.PutResult, error) {
	if gone(t.Files, item.Aside) {
		t.forget(item.Path)
		return clean.PutCleared, nil
	}
	if strings.HasPrefix(item.Aside, item.Path+"/") {
		stayed, err := t.putChildren(item.Aside, item.Path)
		if err != nil {
			return 0, err
		}
		if stayed {
			return clean.PutLeft, nil
		}
		t.forget(item.Path)
		return clean.PutRestored, nil
	}
	if !gone(t.Files, item.Path) {
		return clean.PutLeft, nil
	}
	if err := t.MoveBack("", item.Aside, item.Path); err != nil {
		return 0, err
	}
	t.forget(item.Path)
	return clean.PutRestored, nil
}

func gone(files *Files, p string) bool {
	return files.nodes[p] == nil
}

func (t *Trash) putChildren(held, p string) (bool, error) {
	n := t.Files.nodes[held]
	if n == nil {
		return false, &fs.PathError{Op: "move", Path: held, Err: fs.ErrNotExist}
	}
	stayed := false
	children := append([]string{}, n.inside...)
	for _, child := range children {
		dest := p + "/" + child
		if t.Files.nodes[dest] != nil {
			stayed = true
			continue
		}
		t.rekey(held+"/"+child, dest)
	}
	if stayed {
		return true, nil
	}
	parent := t.Files.nodes[p]
	name := path.Base(held)
	i := slices.Index(parent.inside, name)
	if i >= 0 {
		parent.inside = slices.Delete(parent.inside, i, i+1)
	}
	delete(t.Files.nodes, held)
	return false, nil
}

func (t *Trash) remember(path, aside string) {
	t.forget(path)
	t.notes = append(t.notes, domain.Leftover{Path: path, Aside: aside})
}

func (t *Trash) forget(p string) {
	kept := t.notes[:0]
	for _, note := range t.notes {
		if note.Path == p || note.Aside == p {
			continue
		}
		kept = append(kept, note)
	}
	t.notes = kept
}

func (t *Trash) rekey(from, to string) {
	prefix := from + "/"
	moved := map[string]*fakeNode{}
	for q, n := range t.Files.nodes {
		if q == from || strings.HasPrefix(q, prefix) {
			moved[q] = n
		}
	}
	for q := range moved {
		delete(t.Files.nodes, q)
	}
	for q, n := range moved {
		t.Files.nodes[to+strings.TrimPrefix(q, from)] = n
	}
	fromParent := t.Files.nodes[path.Dir(from)]
	toParent := t.Files.nodes[path.Dir(to)]
	fromName := path.Base(from)
	i := slices.Index(fromParent.inside, fromName)
	fromParent.inside = slices.Delete(fromParent.inside, i, i+1)
	toParent.inside = append(toParent.inside, path.Base(to))
	slices.Sort(fromParent.inside)
	slices.Sort(toParent.inside)
}

func (t *Trash) take(op, p string) (held, error) {
	if t.Before != nil {
		t.Before(p)
	}
	if err := t.Fail[p]; err != nil {
		return held{}, err
	}
	parent := path.Dir(p)
	name := path.Base(p)
	pn := t.Files.nodes[parent]
	if pn == nil || t.Files.nodes[p] == nil || slices.Index(pn.inside, name) < 0 {
		return held{}, &fs.PathError{Op: op, Path: p, Err: fs.ErrNotExist}
	}
	saved := map[string]*fakeNode{}
	prefix := p + "/"
	for q, n := range t.Files.nodes {
		if q == p || strings.HasPrefix(q, prefix) {
			saved[q] = n
		}
	}
	for q := range saved {
		delete(t.Files.nodes, q)
	}
	i := slices.Index(pn.inside, name)
	pn.inside = slices.Delete(pn.inside, i, i+1)
	return held{name: name, parent: parent, nodes: saved}, nil
}

// Restore puts the most recent Move of p back into Files.
func (t *Trash) Restore(_, p string) error {
	stack := t.held[p]
	if len(stack) == 0 {
		return &fs.PathError{Op: "restore", Path: p, Err: fs.ErrNotExist}
	}
	h := stack[len(stack)-1]
	t.held[p] = stack[:len(stack)-1]
	parent := t.Files.nodes[h.parent]
	if parent == nil {
		return &fs.PathError{Op: "restore", Path: p, Err: fs.ErrNotExist}
	}
	for q, n := range h.nodes {
		t.Files.nodes[q] = n
	}
	parent.inside = append(parent.inside, h.name)
	slices.Sort(parent.inside)
	return nil
}

// View reads Files the way a trash contract watches a tree.
func (f *Files) View() TrashView { return filesView{f} }

type filesView struct{ files *Files }

func (v filesView) List(dir string) ([]scan.Entry, error) { return v.files.List(dir) }

func (v filesView) Identity(p string) (scan.FileID, error) {
	space, err := v.files.Space(p)
	if err != nil {
		return scan.FileID{}, err
	}
	return space.File, nil
}
