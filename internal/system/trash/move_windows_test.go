//go:build windows

package trash

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/sweeptest"
)

func TestTheWindowsTrashPassesTheContract(t *testing.T) {
	sweeptest.TrashContract(t, func(t *testing.T, tree sweeptest.Tree) (clean.Trash, sweeptest.TrashView, string) {
		top := sweeptest.OnDisk(t, tree)
		// The trash directory is one this test created. It is not the
		// machine's Recycle Bin.
		return In(filepath.Join(t.TempDir(), "Trash")), diskView{}, top
	})
}

func TestTheTrashInfoNamesTheOriginalPath(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "keep me.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "Trash")
	if err := In(home).Move(dir, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("the file is still at %s: %v", src, err)
	}
	text := onlyInfo(t, home)
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "[Trash Info]\n") || !strings.Contains(text, "Path="+escape(abs)+"\n") {
		t.Fatalf("trash info is %q, want the original path", text)
	}
	if !strings.Contains(escape(abs), "%20") || !strings.Contains(escape(abs), "%5C") {
		t.Fatalf("Path = %q, want the space and the separators percent-encoded", escape(abs))
	}
	if err := In(home).Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Errorf("restored %q, want the original bytes", got)
	}
}

func TestAFailedMoveLeavesTheFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	blocker := filepath.Join(dir, "not-a-directory")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := In(filepath.Join(blocker, "Trash")).Move(dir, src)
	if err == nil {
		t.Fatal("Move returned no error, and it must not delete the file instead")
	}
	got, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Errorf("the file is %q, want it left in place", got)
	}
}

func TestALinkAboveTheTrashStillReceivesTheFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	linkTo(t, real, link)
	src := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(link, "Trash")
	err := In(home).Move(dir, src)
	if err != nil {
		if strings.Contains(err.Error(), "not a directory") {
			t.Fatalf("a Link above the trash was refused as not a directory: %v", err)
		}
		t.Fatal(err)
	}
	if _, statErr := os.Lstat(src); !os.IsNotExist(statErr) {
		t.Fatalf("the file is still at %s: %v", src, statErr)
	}
	if err := In(home).Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Errorf("restored %q, want the original bytes", got)
	}
}

func TestMoveDoesNotFollowALinkAboveTheFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	precious := filepath.Join(real, "precious.txt")
	if err := os.WriteFile(precious, []byte("precious\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkTo(t, real, filepath.Join(dir, "via"))
	err := In(filepath.Join(dir, "Trash")).Move(dir, filepath.Join(dir, "via", "precious.txt"))
	if err == nil {
		t.Fatal("Move followed a Link")
	}
	got, err := os.ReadFile(precious)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "precious\n" {
		t.Errorf("the file the Link leads to is %q", got)
	}
}

func TestALinkAboveTheRootIsFollowed(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real", "projects", "web-app")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(real, "keep.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	linkTo(t, filepath.Join(dir, "real"), filepath.Join(dir, "fx"))
	root := filepath.Join(dir, "fx", "projects")
	spelled := filepath.Join(root, "web-app", "keep.txt")
	home := filepath.Join(dir, "Trash")
	if err := In(home).Move(root, spelled); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("the file is still at %s: %v", src, err)
	}
	if err := In(home).Restore(root, spelled); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep\n" {
		t.Errorf("restored %q, want the original bytes", got)
	}
}

func TestALongPathMovesIntoAPrivateTrash(t *testing.T) {
	dir := t.TempDir()
	cur := dir
	for len(cur) < 280 {
		cur = filepath.Join(cur, "nested-name")
	}
	if err := os.MkdirAll(cur, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(cur, "keep.txt")
	if len(src) <= 260 {
		t.Fatalf("path length %d, want a path past 260 characters", len(src))
	}
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := mustID(t, src)
	home := filepath.Join(dir, "Trash")
	if err := In(home).Move(dir, src); err != nil {
		still, readErr := os.ReadFile(src)
		t.Fatalf("Move of a long path: %v; the file is %q, %v", err, still, readErr)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("the long path is still in place: %v", err)
	}
	if err := In(home).Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("restored %q, %v", got, err)
	}
	if mustID(t, src) != before {
		t.Errorf("restore changed the file identity")
	}
}

func TestRestorePutsTheOriginalAttributesBack(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "Trash")
	src := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	current, err := fileAttributes(src)
	if err != nil {
		t.Fatal(err)
	}
	const notIndexed = 0x2000
	const temporary = 0x100
	if err := setAttributes(src, current|syscall.FILE_ATTRIBUTE_READONLY|notIndexed|temporary); err != nil {
		t.Fatal(err)
	}
	before, err := fileAttributes(src)
	if err != nil {
		t.Fatal(err)
	}
	if before&syscall.FILE_ATTRIBUTE_READONLY == 0 || before&notIndexed == 0 || before&temporary == 0 || before&syscall.FILE_ATTRIBUTE_HIDDEN != 0 {
		t.Fatalf("attributes = %#x, want read-only, not-content-indexed, temporary, and visible", before)
	}
	mover := In(home)
	if err := mover.Move(dir, src); err != nil {
		t.Fatal(err)
	}
	held, err := fileAttributes(onlyFile(t, filepath.Join(home, "files")))
	if err != nil {
		t.Fatal(err)
	}
	if held&syscall.FILE_ATTRIBUTE_READONLY == 0 || held == syscall.FILE_ATTRIBUTE_HIDDEN {
		t.Errorf("attributes in the trash = %#x, want the original %#x", held, before)
	}
	if err := mover.Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	after, err := fileAttributes(src)
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("attributes after restore = %#x, want %#x", after, before)
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("restored %q, %v", got, err)
	}
}

func TestATrashedFileRestoresAsTheSameFile(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "Trash")
	src := filepath.Join(dir, "keep.txt")
	beforeBytes := []byte("keep\n")
	if err := os.WriteFile(src, beforeBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	before := mustID(t, src)
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	mover := In(home)
	if err := mover.Move(dir, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("the file is still at %s: %v", src, err)
	}
	landed := onlyFile(t, filepath.Join(home, "files"))
	if mustID(t, landed) != before {
		t.Errorf("the trash holds a different file")
	}
	text := onlyInfo(t, home)
	if !strings.Contains(text, "Path="+escape(abs)+"\n") {
		t.Fatalf("trash info is %q, want the original path", text)
	}
	if err := mover.Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil || !bytes.Equal(got, beforeBytes) {
		t.Fatalf("restored %q, %v", got, err)
	}
	if mustID(t, src) != before {
		t.Errorf("restore changed the file identity")
	}
	if _, err := os.Lstat(landed); !os.IsNotExist(err) {
		t.Errorf("the trash still holds the file: %v", err)
	}
}

func TestTwoFilesOfOneNameBothRestore(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "Trash")
	mover := In(home)
	a := filepath.Join(dir, "a", "note.txt")
	b := filepath.Join(dir, "b", "note.txt")
	if err := os.MkdirAll(filepath.Dir(a), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(b), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aID, bID := mustID(t, a), mustID(t, b)
	if err := mover.Move(dir, a); err != nil {
		t.Fatal(err)
	}
	if err := mover.Move(dir, b); err != nil {
		t.Fatal(err)
	}
	if err := mover.Restore(dir, a); err != nil {
		t.Fatal(err)
	}
	if err := mover.Restore(dir, b); err != nil {
		t.Fatal(err)
	}
	gotA, err := os.ReadFile(a)
	if err != nil || string(gotA) != "a\n" || mustID(t, a) != aID {
		t.Fatalf("a restored as %q, %v", gotA, err)
	}
	gotB, err := os.ReadFile(b)
	if err != nil || string(gotB) != "b\n" || mustID(t, b) != bID {
		t.Fatalf("b restored as %q, %v", gotB, err)
	}
}

func TestATrashedDirectoryRestores(t *testing.T) {
	dir := t.TempDir()
	home := filepath.Join(dir, "Trash")
	mover := In(home)
	folder := filepath.Join(dir, "dir")
	child := filepath.Join(folder, "child.txt")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("child\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := mustID(t, folder)
	childBefore := mustID(t, child)
	if err := mover.Move(dir, folder); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(folder); !os.IsNotExist(err) {
		t.Fatalf("the directory is still in place: %v", err)
	}
	if err := mover.Restore(dir, folder); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(child)
	if err != nil || string(got) != "child\n" {
		t.Fatalf("restored child %q, %v", got, err)
	}
	if mustID(t, folder) != before || mustID(t, child) != childBefore {
		t.Errorf("restore changed the file identity")
	}
}

// TestTheRecycleRecordKeepsThePathAndTheSize writes the record the Recycle
// Bin stores and reads those bytes back. The file is in a directory from
// the testing package. Nothing is written to the machine's Recycle Bin.
func TestTheRecycleRecordKeepsThePathAndTheSize(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "keep.txt")
	record := filepath.Join(dir, "record")
	const size = 6
	if err := writeInfo(record, original, size); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	gotPath, gotSize := decodeRecycleRecord(t, data, original)
	if gotPath != original {
		t.Fatalf("path = %q, want %s", gotPath, original)
	}
	if gotSize != size {
		t.Fatalf("size = %d, want %d", gotSize, size)
	}
}

// decodeRecycleRecord reads a version-2 $I file without the production
// parser. The path length counts UTF-16 code units and includes the NUL,
// and the file ends at the path.
func decodeRecycleRecord(t *testing.T, data []byte, abs string) (string, uint64) {
	t.Helper()
	if len(data) < 28 {
		t.Fatalf("the $I record is %d bytes", len(data))
	}
	version := binary.LittleEndian.Uint64(data[:8])
	if version != 2 {
		t.Fatalf("version %d, want 2", version)
	}
	units := utf16.Encode([]rune(abs + "\x00"))
	n := binary.LittleEndian.Uint32(data[24:28])
	if int(n) != len(units) {
		t.Fatalf("path length %d, want %d UTF-16 code units including NUL", n, len(units))
	}
	want := 28 + int(n)*2
	if len(data) != want {
		t.Fatalf("the $I record is %d bytes, want %d", len(data), want)
	}
	chars := make([]uint16, n)
	for i := range chars {
		chars[i] = binary.LittleEndian.Uint16(data[28+i*2:])
	}
	if chars[len(chars)-1] != 0 {
		t.Fatal("the path length does not include the NUL")
	}
	for i, u := range units {
		if chars[i] != u {
			t.Fatalf("the path differs at unit %d", i)
		}
	}
	return string(utf16.Decode(chars[:len(chars)-1])), binary.LittleEndian.Uint64(data[8:16])
}

func TestAMoveIntoTheRecycleBinRestoresTheSameFile(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	root := ownVolume(t)
	src := filepath.Join(root, "keep.txt")
	body := []byte("keep\n")
	if err := os.WriteFile(src, body, 0o644); err != nil {
		t.Fatal(err)
	}
	before := mustID(t, src)
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	putBack(t, root, src)
	mover := bin(t)
	if err := mover.Move(root, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("the file is still in place: %v", err)
	}
	gotPath, gotSize := decodeRecycleRecord(t, recycleInfo(t, root), abs)
	if gotPath != abs {
		t.Fatalf("record path = %q, want %s", gotPath, abs)
	}
	if gotSize != uint64(len(body)) {
		t.Fatalf("record size = %d, want %d", gotSize, len(body))
	}
	if err := mover.Restore(root, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != string(body) || mustID(t, src) != before {
		t.Fatalf("restored %q, %v", got, err)
	}
}

// recycleInfo is the one $I record under the test's Recycle Bin. The bytes
// are decoded by the test, not by the production parser.
func recycleInfo(t *testing.T, root string) []byte {
	t.Helper()
	var found []string
	err := filepath.WalkDir(filepath.Join(root, "$Recycle.Bin"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasPrefix(d.Name(), "$I") {
			found = append(found, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 {
		t.Fatalf("%d $I records, want one", len(found))
	}
	data, err := os.ReadFile(found[0])
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestASameLetterLinkUsesTheTargetVolume(t *testing.T) {
	dir := t.TempDir()
	letter := substTemp(t, dir)
	target := letter + `:\`
	if err := os.Mkdir(filepath.Join(dir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app", "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "via")
	linkTo(t, filepath.Join(target, "app"), link)
	spelled := filepath.Join(link, "keep.txt")
	if walked := pathForVolume(spelled); !strings.EqualFold(filepath.VolumeName(walked), letter+":") {
		t.Fatalf("path for volume of %s is %s, want a path on %s", spelled, walked, target)
	}
	got, err := volumeOf(spelled)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(got, target) {
		t.Fatalf("volume of %s is %s, want %s", spelled, got, target)
	}
}

func TestALinkToASubstBackingDirectoryUsesTheHostVolume(t *testing.T) {
	dir := t.TempDir()
	letter := substTemp(t, dir)
	real := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(real, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "via")
	linkTo(t, dir, link)
	spelled := filepath.Join(link, "keep.txt")
	if walked := pathForVolume(spelled); strings.Contains(strings.ToLower(walked), `\via\`) {
		t.Fatalf("path for volume of %s is %s, want the host directory", spelled, walked)
	}
	got, err := volumeOf(spelled)
	if err != nil {
		t.Fatal(err)
	}
	want, err := volumeOf(real)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(got, want) {
		t.Fatalf("volume of %s is %s, want the host volume %s", spelled, got, want)
	}
	if strings.EqualFold(got, letter+`:\`) {
		t.Fatalf("volume of %s is the subst drive %s:", spelled, letter)
	}
}

func TestAVolumeRootNamesTheVolumeAndAFolderDoesNot(t *testing.T) {
	if !volumeRoot(`\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}\`) {
		t.Fatal("a volume GUID root was not treated as the volume")
	}
	if !volumeRoot(`Volume{01234567-89ab-cdef-0123-456789abcdef}`) {
		t.Fatal("a volume GUID with no folder was not treated as the volume")
	}
	if volumeRoot(`\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}\app`) {
		t.Fatal("a folder under a volume GUID was treated as the volume root")
	}
	if volumeRoot(`C:\app`) {
		t.Fatal("a drive path was treated as a volume GUID root")
	}
}

func TestAVolumeGUIDRootStaysTheVolumeRoot(t *testing.T) {
	root := `\\?\Volume{01234567-89ab-cdef-0123-456789abcdef}\`
	if got := guidRoot(root); !strings.EqualFold(got, root) {
		t.Fatalf("volume root %s became %s", root, got)
	}
	if got := guidRoot(root + `mnt\`); got != "" {
		t.Fatalf("folder under the volume GUID became %s", got)
	}
}

func TestAMountedFolderInGUIDFormKeepsTheMountedVolume(t *testing.T) {
	dir := t.TempDir()
	mount := filepath.Join(dir, "mnt")
	if err := os.Mkdir(mount, 0o755); err != nil {
		t.Fatal(err)
	}
	rootFile := filepath.VolumeName(dir) + `\keep.txt`
	before, beforeErr := os.ReadFile(rootFile)
	mountOwnVolume(t, mount)
	app := filepath.Join(mount, "app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(app, "keep.txt")
	if err := os.WriteFile(real, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	after, afterErr := os.ReadFile(rootFile)
	if beforeErr != nil {
		if afterErr == nil {
			t.Fatalf("the test wrote %s", rootFile)
		}
	} else if afterErr != nil || string(after) != string(before) {
		t.Fatalf("the test changed %s", rootFile)
	}
	link := filepath.Join(t.TempDir(), "via")
	junctionTo(t, volumeGUIDPath(t, mount), link)
	spelled := filepath.Join(link, "app", "keep.txt")
	got, err := volumeOf(spelled)
	if err != nil {
		t.Fatal(err)
	}
	want, err := volumeOf(real)
	if err != nil {
		t.Fatal(err)
	}
	if !sameVolume(t, got, want) {
		t.Fatalf("volume of %s is %s, want the mounted volume %s", spelled, got, want)
	}
	parent, err := volumeOf(dir)
	if err != nil {
		t.Fatal(err)
	}
	if sameVolume(t, got, parent) {
		t.Fatalf("volume of %s is the parent volume %s", spelled, parent)
	}
}

// sameVolume reports whether two mount paths name the same volume. One
// path may be GUID form and the other a drive-letter path.
func sameVolume(t *testing.T, a, b string) bool {
	t.Helper()
	return strings.EqualFold(volumeGUIDName(t, a), volumeGUIDName(t, b))
}

// mountOwnVolume mounts a volume this test created at mount. The volume
// file stays in a directory from the testing package, so a write through
// the mount does not land on the drive root.
func mountOwnVolume(t *testing.T, mount string) {
	t.Helper()
	dir := t.TempDir()
	vhd := filepath.Join(dir, "volume.vhdx")
	script := filepath.Join(dir, "diskpart.txt")
	body := "create vdisk file=\"" + vhd + "\" maximum=64\r\n" +
		"select vdisk file=\"" + vhd + "\"\r\n" +
		"attach vdisk\r\n" +
		"create partition primary\r\n" +
		"format fs=ntfs quick\r\n" +
		"assign mount=\"" + mount + "\"\r\n"
	if err := os.WriteFile(script, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	// Detach even when a later diskpart step fails after the disk is attached.
	t.Cleanup(func() {
		point := mount
		if !strings.HasSuffix(point, `\`) {
			point += `\`
		}
		if p, err := syscall.UTF16PtrFromString(point); err == nil {
			del := syscall.NewLazyDLL("kernel32.dll").NewProc("DeleteVolumeMountPointW")
			_, _, _ = del.Call(uintptr(unsafe.Pointer(p)))
		}
		detach := filepath.Join(dir, "detach.txt")
		_ = os.WriteFile(detach, []byte("select vdisk file=\""+vhd+"\"\r\ndetach vdisk\r\n"), 0o644)
		if err := releaseVirtualDisk(vhd, detach); err != nil {
			t.Errorf("the virtual disk stayed in use: %v", err)
		}
	})
	out, err := exec.Command("diskpart", "/s", script).CombinedOutput()
	if err != nil {
		if os.Getenv("CI") == "" {
			t.Skipf("diskpart: %v: %s", err, out)
		}
		t.Fatalf("diskpart: %v: %s", err, out)
	}
}

// releaseVirtualDisk detaches the disk and waits until its file can be
// removed. diskpart can return before Windows releases the file.
func releaseVirtualDisk(vhd, detach string) error {
	var last error
	for range 60 {
		_ = exec.Command("diskpart", "/s", detach).Run()
		_ = exec.Command("powershell", "-NoProfile", "-Command", "Dismount-DiskImage -ImagePath '"+vhd+"'").Run()
		err := os.Remove(vhd)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		last = err
		time.Sleep(500 * time.Millisecond)
	}
	return last
}

func volumeGUIDPath(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	vol := filepath.VolumeName(abs)
	guid := volumeGUIDName(t, vol+`\`)
	rest := strings.TrimPrefix(abs[len(vol):], `\`)
	if rest == "" {
		return guid
	}
	return guid + rest
}

func TestALinkToAFolderUnderAVolumeGUIDUsesThatVolume(t *testing.T) {
	dir := t.TempDir()
	app := filepath.Join(dir, "app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(app, "keep.txt")
	if err := os.WriteFile(real, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	guid := volumeGUIDName(t, filepath.VolumeName(dir)+`\`)
	link := filepath.Join(t.TempDir(), "via")
	junctionTo(t, guid+`app`, link)
	spelled := filepath.Join(link, "keep.txt")
	if walked := pathForVolume(spelled); strings.Contains(strings.ToLower(walked), `\via\`) {
		t.Fatalf("path for volume of %s is %s, want the folder under the volume GUID", spelled, walked)
	}
	got, err := volumeOf(spelled)
	if err != nil {
		t.Fatal(err)
	}
	want, err := volumeOf(real)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(got, want) {
		t.Fatalf("volume of %s is %s, want %s", spelled, got, want)
	}
}

func volumeGUIDName(t *testing.T, root string) string {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, 128)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumeNameForVolumeMountPointW")
	r, _, callErr := proc.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		t.Fatal(callErr)
	}
	name := syscall.UTF16ToString(buf)
	if name == "" {
		t.Fatalf("%s has no volume GUID", root)
	}
	if !strings.HasSuffix(name, `\`) {
		name += `\`
	}
	return name
}

func junctionTo(t *testing.T, target, link string) {
	t.Helper()
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		if os.Getenv("CI") == "" {
			t.Skipf("mklink /J: %v: %s", err, out)
		}
		t.Fatalf("mklink /J: %v: %s", err, out)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("junction %s was not created: %v: %s", link, err, out)
	}
}

func TestAMoveThroughALinkUsesTheTargetVolume(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	spelled := ownVolume(t)
	target := ownVolume(t)
	app := filepath.Join(target, "app")
	if err := os.Mkdir(app, 0o755); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(app, "inner")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	real := filepath.Join(inner, "keep.txt")
	if err := os.WriteFile(real, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(spelled, "via")
	linkTo(t, app, link)
	// The Link is above the Root, which is how a caller spells a Root
	// reached through a Link. A Link at the Root is refused.
	root := filepath.Join(link, "inner")
	src := filepath.Join(root, "keep.txt")
	before := mustID(t, real)
	abs, err := filepath.Abs(src)
	if err != nil {
		t.Fatal(err)
	}
	putBack(t, root, src)
	if err := bin(t).Move(root, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(real); !os.IsNotExist(err) {
		t.Fatalf("the file is still at %s: %v", real, err)
	}
	gotPath, _ := decodeRecycleRecord(t, recycleInfo(t, target), abs)
	if gotPath != abs {
		t.Fatalf("record path = %q, want %s", gotPath, abs)
	}
	if err := bin(t).Restore(root, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(real)
	if err != nil || string(got) != "keep\n" || mustID(t, real) != before {
		t.Fatalf("restored %q, %v", got, err)
	}
}

func TestAFileTheRecycleBinCannotTakeStays(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	dir := ownVolume(t)
	src := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := mustID(t, src)
	held := holdExclusive(t, src)
	defer func() { _ = syscall.CloseHandle(held) }()
	err := moveIntoBin(t, dir, src)
	if err == nil {
		t.Fatal("Move of a file that cannot be renamed returned no error")
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the file is %q, %v, want it left in place", got, err)
	}
	if mustID(t, src) != before {
		t.Errorf("the file was replaced")
	}
}

func TestALongPathIsTrashedOrLeftInPlace(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	dir := ownVolume(t)
	cur := dir
	for len(cur) < 280 {
		cur = filepath.Join(cur, "nested-name")
	}
	if err := os.MkdirAll(cur, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(cur, "keep.txt")
	if len(src) <= 260 {
		t.Fatalf("path length %d, want a path past 260 characters", len(src))
	}
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	putBack(t, dir, src)
	before := mustID(t, src)
	err := moveIntoBin(t, dir, src)
	if err != nil {
		got, readErr := os.ReadFile(src)
		if readErr != nil || string(got) != "keep\n" || mustID(t, src) != before {
			t.Fatalf("a failed Move of a long path removed it: %v; file %q, %v", err, got, readErr)
		}
		return
	}
	if _, statErr := os.Lstat(src); !os.IsNotExist(statErr) {
		t.Fatalf("Move reported success and left the file: %v", statErr)
	}
	if err := bin(t).Restore(dir, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != "keep\n" || mustID(t, src) != before {
		t.Fatalf("restored %q, %v", got, err)
	}
}

func TestARemovableOrNetworkDriveHasNoRecycleBin(t *testing.T) {
	for _, kind := range []uintptr{0, 1, driveRemovable, driveRemote, 5, 6} {
		if driveKeepsRecycleBin(kind) {
			t.Errorf("drive type %d was treated as having a Recycle Bin", kind)
		}
	}
	if !driveKeepsRecycleBin(driveFixed) {
		t.Fatal("a fixed drive was refused")
	}
}

func TestAVolumeWithNoRecycleBinIsLeftInPlace(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	dir := t.TempDir()
	letter := substTemp(t, dir)
	root := letter + `:\`
	kind, err := driveType(root)
	if err != nil {
		t.Fatal(err)
	}
	if kind != driveFixed {
		t.Fatalf("subst drive type %d, want a fixed drive that has no Recycle Bin", kind)
	}
	binRoot := letter + `:\$Recycle.Bin`
	if _, err := os.Lstat(binRoot); !os.IsNotExist(err) {
		t.Fatalf("%s is already there: %v", binRoot, err)
	}
	src := letter + `:\keep.txt`
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	putBack(t, root, src)
	before := mustID(t, src)
	err = moveIntoBin(t, root, src)
	if err == nil {
		t.Fatal("Move reported success on a volume with no Recycle Bin")
	}
	if _, statErr := os.Lstat(binRoot); !os.IsNotExist(statErr) {
		t.Fatalf("Move created %s: %v", binRoot, statErr)
	}
	got, readErr := os.ReadFile(src)
	if readErr != nil || string(got) != "keep\n" || mustID(t, src) != before {
		t.Fatalf("the file was not left in place: %v; file %q, %v", err, got, readErr)
	}
}

func TestAPathOnAnotherDriveIsTrashedOrLeftInPlace(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "")
	dir := t.TempDir()
	letter := substTemp(t, dir)
	if err := os.MkdirAll(filepath.Join(letter+`:\`, "$Recycle.Bin"), 0o700); err != nil {
		t.Fatal(err)
	}
	src := letter + `:\keep.txt`
	if err := os.WriteFile(src, []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	putBack(t, letter+`:\`, src)
	before := mustID(t, src)
	err := moveIntoBin(t, letter+`:\`, src)
	if err != nil {
		got, readErr := os.ReadFile(src)
		if readErr != nil || string(got) != "keep\n" || mustID(t, src) != before {
			t.Fatalf("a failed Move on %s: removed the file: %v; file %q, %v", letter, err, got, readErr)
		}
		return
	}
	if _, statErr := os.Lstat(src); !os.IsNotExist(statErr) {
		t.Fatalf("Move reported success and left the file: %v", statErr)
	}
	if err := bin(t).Restore(letter+`:\`, src); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(src)
	if err != nil || string(got) != "keep\n" || mustID(t, src) != before {
		t.Fatalf("restored %q, %v", got, err)
	}
}

// ownVolume is a drive letter whose Recycle Bin is a directory this test
// created. A file moved there stays inside the temporary directory the
// drive letter names.
func ownVolume(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	letter := substTemp(t, dir)
	binRoot := filepath.Join(letter+`:\`, "$Recycle.Bin")
	if err := os.MkdirAll(binRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	// A real Recycle Bin is hidden and a system directory. The open of the
	// per-user folder follows that shape.
	p, err := syscall.UTF16PtrFromString(binRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.SetFileAttributes(p, syscall.FILE_ATTRIBUTE_HIDDEN|syscall.FILE_ATTRIBUTE_SYSTEM); err != nil {
		t.Fatal(err)
	}
	return letter + `:\`
}

func substTemp(t *testing.T, dir string) string {
	t.Helper()
	var lastOut []byte
	var lastErr error
	for range 8 {
		letter := freeDrive(t)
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

// moveIntoBin moves path only when the Recycle Bin it would use is on the
// same volume as root.
func moveIntoBin(t *testing.T, root, path string) error {
	t.Helper()
	if where, err := recycleBin(path); err == nil {
		vol := filepath.VolumeName(root)
		if vol == "" || !strings.EqualFold(filepath.VolumeName(where), vol) {
			t.Fatalf("recycle bin %s is not on %s", where, root)
		}
	}
	return bin(t).Move(root, path)
}

func bin(t *testing.T) Mover {
	t.Helper()
	mover, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if mover.dir != "" {
		t.Fatal("Open used a private directory; the Recycle Bin was not asked")
	}
	return mover
}

func putBack(t *testing.T, root, path string) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return
		}
		mover, err := Open()
		if err != nil {
			return
		}
		_ = mover.Restore(root, path)
	})
}

func onlyFile(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("%d files in %s, want one", len(entries), dir)
	}
	return filepath.Join(dir, entries[0].Name())
}

func holdExclusive(t *testing.T, path string) syscall.Handle {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(long(path))
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func freeDrive(t *testing.T) string {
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

func onlyInfo(t *testing.T, home string) string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home, "info"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("%d info files, want one", len(entries))
	}
	data, err := os.ReadFile(filepath.Join(home, "info", entries[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func linkTo(t *testing.T, target, link string) {
	t.Helper()
	err := os.Symlink(target, link)
	if err == nil {
		return
	}
	out, jerr := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if jerr != nil {
		if os.Getenv("CI") == "" {
			t.Skipf("this account may not make a Link: %v", err)
		}
		t.Fatalf("mklink /J: %v: %s", jerr, out)
	}
}

func mustID(t *testing.T, path string) scan.FileID {
	t.Helper()
	id, err := (diskView{}).Identity(path)
	if err != nil {
		t.Fatal(err)
	}
	if id == (scan.FileID{}) {
		t.Fatalf("%s has the zero FileID", path)
	}
	return id
}

type diskView struct{}

func (diskView) List(dir string) ([]scan.Entry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int { return cmp.Compare(a.Name(), b.Name()) })
	out := make([]scan.Entry, len(entries))
	for i, e := range entries {
		kind := scan.Other
		switch {
		case e.Type()&os.ModeSymlink != 0:
			kind = scan.Link
		case e.IsDir():
			kind = scan.Dir
		case e.Type().IsRegular():
			kind = scan.File
		}
		out[i] = scan.Entry{Name: e.Name(), Path: filepath.Join(dir, e.Name()), Is: kind}
	}
	return out, nil
}

func (diskView) Identity(p string) (scan.FileID, error) {
	name, err := syscall.UTF16PtrFromString(long(p))
	if err != nil {
		return scan.FileID{}, err
	}
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	const flags = syscall.FILE_FLAG_BACKUP_SEMANTICS | syscall.FILE_FLAG_OPEN_REPARSE_POINT
	h, err := syscall.CreateFile(name, 0, share, nil, syscall.OPEN_EXISTING, flags, 0)
	if err != nil {
		return scan.FileID{}, err
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	info, err := handleInfo(h)
	if err != nil {
		return scan.FileID{}, err
	}
	return scan.FileID{
		Volume: uint64(info.VolumeSerialNumber),
		File:   uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow),
	}, nil
}
