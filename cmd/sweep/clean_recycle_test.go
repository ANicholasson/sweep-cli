//go:build windows

package main_test

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"unicode/utf16"

	"github.com/ANicholasson/sweep-cli/internal/system/trash"
)

func TestCleanRestoresFromTheTrashDirectory(t *testing.T) {
	b := build(t)
	b.data = t.TempDir()
	t.Setenv("XDG_DATA_HOME", b.data)
	dir, key := b.buildFixture(t)
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) == 0 {
		t.Fatal("the Plan is empty")
	}

	sizes := map[string]int64{}
	notes := map[string][]byte{}
	for _, c := range planned.Candidates {
		sizes[c.Path] = du(t, c.Path)
		if data, err := os.ReadFile(filepath.Join(c.Path, "fake-old", "note.txt")); err == nil {
			notes[c.Path] = data
		}
		path := c.Path
		t.Cleanup(func() {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				return
			}
			mover, err := trash.Open()
			if err != nil {
				return
			}
			_ = mover.Restore(root, path)
		})
	}
	trapSize := map[string]int64{}
	for _, trap := range key.Traps {
		if planHolds(t, planned, at(trap.Path)) {
			continue
		}
		trapSize[trap.Path] = du(t, at(trap.Path))
	}

	before := listing(t, dir)
	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	after := listing(t, dir)
	for _, c := range planned.Candidates {
		if _, ok := before[c.Path]; !ok {
			t.Errorf("%s was not listed before the Clean", c.Path)
		}
		if _, ok := after[c.Path]; ok {
			t.Errorf("%s is still listed", c.Path)
		}
	}
	for _, trap := range key.Traps {
		if planHolds(t, planned, at(trap.Path)) {
			continue
		}
		p := at(trap.Path)
		// A Trap behind a Link is not a path the walk enters.
		if was, ok := before[p]; ok {
			now, ok := after[p]
			if !ok || now != was {
				t.Errorf("the Trap %s changed in the listing", trap.Path)
			}
		} else if _, err := os.Lstat(p); err != nil {
			t.Errorf("the Trap %s did not survive: %v", trap.Path, err)
		}
		if du(t, p) != trapSize[trap.Path] {
			t.Errorf("the Trap %s is %d bytes, du said %d", trap.Path, du(t, p), trapSize[trap.Path])
		}
	}

	mover, err := trash.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range planned.Candidates {
		if err := mover.Restore(root, c.Path); err != nil {
			t.Fatalf("restore %s: %v", c.Path, err)
		}
		if du(t, c.Path) != sizes[c.Path] {
			t.Errorf("%s is %d bytes, du said %d before the Clean", c.Path, du(t, c.Path), sizes[c.Path])
		}
		if data, ok := notes[c.Path]; ok {
			back, err := os.ReadFile(filepath.Join(c.Path, "fake-old", "note.txt"))
			if err != nil || string(back) != string(data) {
				t.Errorf("restored note is %q, %v", back, err)
			}
		}
	}
}

// TestCleanMovesCandidatesIntoTheRecycleBinOnItsOwnDrive runs the built
// binary with the trash directory unset. The Fixture is on a subst drive
// whose Recycle Bin is a directory this test created, so the Clean does
// not write the machine's Recycle Bin. The worst stop is after the rename
// into that bin: the Candidate is gone from the Fixture and the record
// names the path it came from.
func TestCleanMovesCandidatesIntoTheRecycleBinOnItsOwnDrive(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	b := build(t)
	b.omitData = true
	vol := ownDrive(t)
	dir := filepath.Join(vol, "fixture")
	key := b.readFixture(t, dir)
	at := func(p string) string { return filepath.Join(dir, filepath.FromSlash(p)) }
	root := at(key.Root)
	planPath := filepath.Join(t.TempDir(), "plan.json")
	dry := b.run(t, dir, "clean", "--dry-run", "--plan", planPath, root)
	if dry.status != 0 || dry.stderr != "" {
		t.Fatalf("dry run exit %d, stderr %q", dry.status, dry.stderr)
	}
	planned := decodePlan(t, planPath)
	if len(planned.Candidates) == 0 {
		t.Fatal("the Plan is empty")
	}
	for _, c := range planned.Candidates {
		path := c.Path
		t.Cleanup(func() {
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				return
			}
			mover, err := trash.Open()
			if err != nil {
				return
			}
			_ = mover.Restore(root, path)
		})
	}

	before := listing(t, dir)
	got := b.run(t, dir, "clean", "--plan", planPath)
	if got.status != 0 || got.stderr != "" {
		t.Fatalf("exit %d, stderr %q\n%s", got.status, got.stderr, got.stdout)
	}
	after := listing(t, dir)
	records := recycleRecords(t, vol)
	for _, c := range planned.Candidates {
		if _, ok := before[c.Path]; !ok {
			t.Errorf("%s was not listed before the Clean", c.Path)
		}
		if _, ok := after[c.Path]; ok {
			t.Errorf("%s is still listed", c.Path)
		}
		abs, err := filepath.Abs(c.Path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.EqualFold(filepath.VolumeName(abs), filepath.VolumeName(vol)) {
			t.Fatalf("%s is not on %s", abs, vol)
		}
		landed, ok := records[abs]
		if !ok {
			t.Errorf("no Recycle Bin record names %s", abs)
			continue
		}
		if _, err := os.Lstat(landed); err != nil {
			t.Errorf("the Recycle Bin has no file for %s: %v", abs, err)
		}
	}
}

// recycleRecords maps each original path in the drive's Recycle Bin to the
// renamed tree beside its record. The path is read by this test, not by
// the production parser.
func recycleRecords(t *testing.T, vol string) map[string]string {
	t.Helper()
	found := map[string]string{}
	root := filepath.Join(vol, "$Recycle.Bin")
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasPrefix(d.Name(), "$I") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		path := decodeRecordPath(t, data)
		found[path] = filepath.Join(filepath.Dir(p), "$R"+strings.TrimPrefix(d.Name(), "$I"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func decodeRecordPath(t *testing.T, data []byte) string {
	t.Helper()
	if len(data) < 28 {
		t.Fatalf("the $I record is %d bytes", len(data))
	}
	if binary.LittleEndian.Uint64(data[:8]) != 2 {
		t.Fatalf("version %d, want 2", binary.LittleEndian.Uint64(data[:8]))
	}
	n := binary.LittleEndian.Uint32(data[24:28])
	want := 28 + int(n)*2
	if n < 1 || len(data) != want {
		t.Fatalf("the $I record is %d bytes, path length %d", len(data), n)
	}
	chars := make([]uint16, n)
	for i := range chars {
		chars[i] = binary.LittleEndian.Uint16(data[28+i*2:])
	}
	if chars[len(chars)-1] != 0 {
		t.Fatal("the path length does not include the NUL")
	}
	return string(utf16.Decode(chars[:len(chars)-1]))
}

// ownDrive is a subst drive whose Recycle Bin is a directory this test
// created. A Clean of a path on that drive stays inside the temporary
// directory the drive letter names.
func ownDrive(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	letter := substDrive(t, dir)
	binRoot := filepath.Join(letter+`:\`, "$Recycle.Bin")
	if err := os.MkdirAll(binRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	p, err := syscall.UTF16PtrFromString(binRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(p, syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM); err != nil {
		t.Fatal(err)
	}
	return letter + `:\`
}

func substDrive(t *testing.T, dir string) string {
	t.Helper()
	var lastOut []byte
	var lastErr error
	for range 8 {
		letter := freeLetter(t)
		out, err := exec.Command("subst", letter+":", dir).CombinedOutput()
		if err == nil {
			t.Cleanup(func() {
				_ = exec.Command("subst", letter+":", "/d").Run()
			})
			return letter
		}
		lastOut, lastErr = out, err
	}
	if os.Getenv("CI") == "" {
		t.Skipf("subst: %v: %s", lastErr, lastOut)
	}
	t.Fatalf("subst: %v: %s", lastErr, lastOut)
	return ""
}

func freeLetter(t *testing.T) string {
	t.Helper()
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetLogicalDrives")
	mask, _, _ := proc.Call()
	if mask == 0 {
		t.Fatal("GetLogicalDrives returned no drives")
	}
	for letter := byte('Z'); letter >= 'D'; letter-- {
		if mask&(1<<uint(letter-'A')) == 0 {
			return string(letter)
		}
	}
	t.Skip("no free drive letter")
	return ""
}
