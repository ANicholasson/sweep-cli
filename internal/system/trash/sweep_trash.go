//go:build linux || darwin || windows

package trash

import (
	"os"
	"path/filepath"
)

// sweepTrash is $SWEEP_TRASH when that variable is set. The directory is
// the trash on Linux, macOS and Windows alike, and the variable is for
// tests. An empty value is unset. The returned path is absolute.
func sweepTrash() (string, bool, error) {
	dir := os.Getenv("SWEEP_TRASH")
	if dir == "" {
		return "", false, nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", false, err
	}
	return abs, true, nil
}

// applySweepTrash points m at $SWEEP_TRASH when that variable is set, and
// records the directory so a Clean can say where the Candidates went.
func applySweepTrash(m *Mover) (bool, error) {
	dir, ok, err := sweepTrash()
	if err != nil || !ok {
		return false, err
	}
	m.dir = dir
	m.where = dir
	return true, nil
}

// Where is the directory $SWEEP_TRASH named, or the Recycle Bin on Windows
// when that variable is unset. It is empty when the report needs no extra
// line.
func (m Mover) Where() string { return m.where }
