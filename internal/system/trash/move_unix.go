//go:build linux || darwin

package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// errNoFileSystemTrash is the failure when this file system's own trash
// cannot be used, including when that trash would sit inside the Candidate.
// The Candidate stays. It is not copied to the home trash.
var errNoFileSystemTrash = errors.New("this file system has no trash, so nothing was moved; use --delete to remove it")

// Mover moves paths into the trash and can put them back. In pins one
// directory. Open picks the directory for the path. Move never deletes a
// path it was asked to move.
type Mover struct {
	dir  string
	home string
}

func In(dir string) Mover { return Mover{dir: dir} }

// Move puts path in the trash. The info file is written first. path is
// renamed onto the same file system. A Link above root is followed,
// because that is how the caller spelled the Root. A Link beneath root
// is not followed. A rename that fails, including one onto another file
// system, leaves path where it was. Move does not copy and it does not
// delete path.
func (m Mover) Move(root, path string) error {
	return m.moveRecorded(root, path, path)
}

// MoveAs moves the tree at held and records path in the trash info.
func (m Mover) MoveAs(root, held, path string) error {
	return m.moveRecorded(root, held, path)
}

func (m Mover) moveRecorded(root, held, record string) error {
	if m.dir == "" && m.home == "" {
		return ErrUnavailable
	}
	heldAbs, err := filepath.Abs(held)
	if err != nil {
		return err
	}
	heldAbs = filepath.Clean(heldAbs)
	recordAbs, err := filepath.Abs(record)
	if err != nil {
		return err
	}
	recordAbs = filepath.Clean(recordAbs)
	if err := refuseMount(heldAbs, root); err != nil {
		return err
	}
	trash, err := m.locate(heldAbs, root, recordAbs, true)
	if err != nil {
		return err
	}
	// A trash inside the Candidate would be renamed with it. That includes
	// a Candidate that is the top of its file system, spelled through a
	// Link: both trash directories are under that top. There is no trash.
	if trashInCandidate(recordAbs, root, trash) {
		return errNoFileSystemTrash
	}
	recorded, err := recordedPath(m, recordAbs, root, trash)
	if err != nil {
		return err
	}
	files, info := itemDirs(trash)
	if !volumeTrashReady(m, trash) {
		if err := os.MkdirAll(files, 0o700); err != nil {
			return trashCreateErr(m, trash, err)
		}
		if err := os.MkdirAll(info, 0o700); err != nil {
			return trashCreateErr(m, trash, err)
		}
	}
	name, infoPath, err := place(recorded, recordAbs, files, info)
	if err != nil {
		return err
	}
	dest := filepath.Join(files, name)
	if err := renameBetween(heldAbs, root, false, dest, "", true); err != nil {
		_ = os.Remove(infoPath)
		return err
	}
	return nil
}

// Restore puts the most recent Move of path back. path must be gone from
// where it was. The file in the trash keeps its identity.
func (m Mover) Restore(root, path string) error {
	if m.dir == "" && m.home == "" {
		return ErrUnavailable
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	trash, err := m.locate(abs, root, abs, false)
	if err != nil {
		return err
	}
	recorded, err := recordedPath(m, abs, root, trash)
	if err != nil {
		return err
	}
	files, info := itemDirs(trash)
	name, infoPath, err := find(recorded, info)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("%s is still there, so it was not restored", abs)
	} else if !os.IsNotExist(err) {
		return err
	}
	src := filepath.Join(files, name)
	if err := renameBetween(src, "", true, abs, root, false); err != nil {
		return err
	}
	if err := os.Remove(infoPath); err != nil {
		return err
	}
	return nil
}

// trashCreateErr turns a failure to create a file system's own trash into
// the no-trash failure. A home trash or a directory pinned by In keeps the
// error from the file system.
func trashCreateErr(m Mover, trash string, err error) error {
	if m.dir == "" && m.home != "" && !isHomeTrash(m, trash) {
		return errNoFileSystemTrash
	}
	return err
}

// isHomeTrash reports the home trash on Linux ($XDG_DATA_HOME/Trash) and
// on macOS ($HOME/.Trash). A volume trash is neither of those.
func isHomeTrash(m Mover, trash string) bool {
	if m.home == "" {
		return false
	}
	return trash == filepath.Join(m.home, "Trash") || trash == filepath.Join(m.home, ".Trash")
}

func dirInside(parent, child string) bool {
	parent = filepath.Clean(parent)
	child = filepath.Clean(child)
	if parent == "" {
		return false
	}
	return child == parent || strings.HasPrefix(child, parent+string(filepath.Separator))
}

// place writes the info file for record. The file in the trash takes its
// name from named.

func place(record, named, filesDir, infoDir string) (string, string, error) {
	base := filepath.Base(named)
	if base == "." || base == ".." || base == string(filepath.Separator) {
		return "", "", fmt.Errorf("%s has no name", named)
	}
	for n := 1; n < 100000; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s.%d", base, n)
		}
		infoPath := filepath.Join(infoDir, name+".trashinfo")
		filePath := filepath.Join(filesDir, name)
		if exists(infoPath) || exists(filePath) {
			continue
		}
		body := "[Trash Info]\nPath=" + escape(record) + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
		f, err := os.OpenFile(infoPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		_, werr := f.WriteString(body)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			_ = os.Remove(infoPath)
			if werr != nil {
				return "", "", werr
			}
			return "", "", cerr
		}
		return name, infoPath, nil
	}
	return "", "", errors.New("the trash has no free name")
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func find(abs, infoDir string) (name, infoPath string, err error) {
	entries, err := os.ReadDir(infoDir)
	if err != nil {
		return "", "", err
	}
	var bestDate, bestName, bestPath string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".trashinfo") {
			continue
		}
		infoPath := filepath.Join(infoDir, e.Name())
		data, err := os.ReadFile(infoPath)
		if err != nil {
			return "", "", err
		}
		got, when, ok := parseInfo(string(data))
		if !ok || got != abs {
			continue
		}
		if when >= bestDate {
			bestDate = when
			bestName = strings.TrimSuffix(e.Name(), ".trashinfo")
			bestPath = infoPath
		}
	}
	if bestName == "" {
		return "", "", fmt.Errorf("%s is not in the trash", abs)
	}
	return bestName, bestPath, nil
}

func parseInfo(text string) (path, when string, ok bool) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 || lines[0] != "[Trash Info]" {
		return "", "", false
	}
	for _, line := range lines[1:] {
		if rest, found := strings.CutPrefix(line, "Path="); found {
			decoded, err := unescape(rest)
			if err != nil {
				return "", "", false
			}
			path = decoded
		}
		if rest, found := strings.CutPrefix(line, "DeletionDate="); found {
			when = rest
		}
	}
	return path, when, path != ""
}

func escape(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', strings.ContainsRune("-_.~/", rune(c)):
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func unescape(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", errors.New("the trash info has a bad Path")
		}
		n, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			return "", errors.New("the trash info has a bad Path")
		}
		b.WriteByte(byte(n))
		i += 2
	}
	return b.String(), nil
}
