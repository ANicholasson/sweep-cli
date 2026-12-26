//go:build windows

package trash

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// A Recycle Bin entry is a pair in <volume>\$Recycle.Bin\<SID>.
// $I holds the original path. $R is the renamed Candidate. The $I file is
// written first. The Candidate is renamed onto the same volume, never
// copied, so a failure leaves it where it was.

const (
	recycleVersion = 2
	shcneCreate    = 0x00000002
	shcneDelete    = 0x00000004
	shcneMkDir     = 0x00000008
	shcneRmDir     = 0x00000010
	shcneUpdateDir = 0x00001000
	shcnfPathW     = 0x0005
)

var (
	getVolumePathName                = syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumePathNameW")
	getVolumeNameForVolumeMountPoint = syscall.NewLazyDLL("kernel32.dll").NewProc("GetVolumeNameForVolumeMountPointW")
	queryDosDevice                   = syscall.NewLazyDLL("kernel32.dll").NewProc("QueryDosDeviceW")
	getDriveType                     = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")
	setFileAttributes                = syscall.NewLazyDLL("kernel32.dll").NewProc("SetFileAttributesW")
	shChangeNotify                   = syscall.NewLazyDLL("shell32.dll").NewProc("SHChangeNotify")
)

const (
	driveRemovable = 2
	driveFixed     = 3
	driveRemote    = 4
)

func recycleMoveAs(root, held, record string) error {
	heldAbs, err := absPath(held)
	if err != nil {
		return err
	}
	recordAbs, err := absPath(record)
	if err != nil {
		return err
	}
	info, err := os.Lstat(heldAbs)
	if err != nil {
		return err
	}
	bin, err := recycleBin(heldAbs)
	if err != nil {
		return err
	}
	// The per-user folder is created only inside a Recycle Bin that is
	// already there. Mkdir does not create $Recycle.Bin itself.
	if err := os.Mkdir(bin, 0o700); err != nil && !os.IsExist(err) {
		return err
	}
	if st, err := os.Lstat(bin); err != nil {
		return err
	} else if !st.IsDir() {
		return fmt.Errorf("%s has no Recycle Bin", bin)
	}
	suffix, iPath, err := claimInfo(bin, filepath.Base(recordAbs), recordAbs, info)
	if err != nil {
		return err
	}
	dest := filepath.Join(bin, "$R"+suffix)
	if err := renameBetween(heldAbs, root, false, dest, "", true); err != nil {
		_ = os.Remove(iPath)
		return err
	}
	// The index file is one this move created. The Candidate keeps the
	// attributes it had.
	hideInfo(iPath)
	notifyRemoved(heldAbs, info.IsDir())
	notify(shcneUpdateDir, bin)
	return nil
}

func recycleRestore(root, path string) error {
	abs, err := absPath(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err == nil {
		return fmt.Errorf("%s is still there, so it was not restored", abs)
	} else if !os.IsNotExist(err) {
		return err
	}
	bin, err := recycleBin(abs)
	if err != nil {
		return err
	}
	suffix, err := findRecycled(bin, abs)
	if err != nil {
		return err
	}
	src := filepath.Join(bin, "$R"+suffix)
	attr, err := fileAttributes(src)
	if err != nil {
		return err
	}
	srcInfo, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if err := renameBetween(src, "", true, abs, root, false); err != nil {
		return err
	}
	if err := setAttributes(abs, attr); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(bin, "$I"+suffix)); err != nil {
		return err
	}
	notifyRestored(abs, srcInfo.IsDir())
	notify(shcneUpdateDir, bin)
	return nil
}

func absPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

// recycleBin is <volume>\$Recycle.Bin\<SID> when that volume already has a
// Recycle Bin. A removable or network volume does not, and neither does a
// fixed volume whose $Recycle.Bin is absent. This does not create either.
func recycleBin(path string) (string, error) {
	vol, err := volumeOf(path)
	if err != nil {
		return "", err
	}
	kind, err := driveType(vol)
	if err != nil {
		return "", err
	}
	if !driveKeepsRecycleBin(kind) {
		return "", fmt.Errorf("%s has no Recycle Bin", strings.TrimRight(vol, `\`))
	}
	sid, err := currentSID()
	if err != nil {
		return "", err
	}
	root := filepath.Join(vol, "$Recycle.Bin")
	info, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("%s has no Recycle Bin", strings.TrimRight(vol, `\`))
		}
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s has no Recycle Bin", strings.TrimRight(vol, `\`))
	}
	return filepath.Join(root, sid), nil
}

// driveKeepsRecycleBin is true only for a fixed drive. Removable and
// network volumes have no Recycle Bin.
func driveKeepsRecycleBin(kind uintptr) bool {
	return kind == driveFixed
}

func driveType(root string) (uintptr, error) {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0, err
	}
	// GetDriveTypeW returns the drive type. Zero is DRIVE_UNKNOWN.
	r, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(p)))
	return r, nil
}

// volumeOf is the mount point that holds path, with a trailing separator.
// GetVolumePathName does not follow a junction or directory Link, so the
// lookup follows those Links first. A subst drive is not a Link, so a
// path spelled on that drive stays on its letter. On a subst drive
// GetVolumePathName fails for a file at the drive root, and for a file in
// a directory it returns that directory. Neither is a mount point, and
// the Recycle Bin is at the drive root of the path it reported.
func volumeOf(path string) (string, error) {
	path = pathForVolume(path)
	vol, err := reportedVolume(path)
	if err == nil && mountPoint(vol) {
		return preferDriveRoot(vol), nil
	}
	if err == nil {
		// A folder under a volume GUID that is not a mount point belongs
		// to that volume. A mounted folder was returned above.
		if root := guidVolumeOfFolder(vol); root != "" {
			return preferDriveRoot(root), nil
		}
		if drive := driveRoot(vol); drive != "" {
			return drive, nil
		}
	}
	if drive := driveRoot(path); drive != "" {
		return drive, nil
	}
	if root := guidVolumeOfFolder(path); root != "" {
		return preferDriveRoot(root), nil
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("%s has no volume", path)
}

// pathForVolume is the path whose volume holds the file. A junction or
// directory Link is followed, even when the drive letter stays the same.
// The Link target keeps the drive letter it names, so a Link onto a subst
// drive stays on that drive and a Link onto the host directory behind it
// stays on the host volume. A Link whose target is a folder under a volume
// GUID is followed. A volume mount point, which names the volume root, is
// left in place.
func pathForVolume(path string) string {
	walked, ok := followDirLinks(path)
	if !ok {
		return path
	}
	return walked
}

const (
	fsctlGetReparsePoint = 0x000900A8
	reparseMountPoint    = 0xA0000003
	reparseSymlink       = 0xA000000C
	maxReparse           = 16 * 1024
	maxLinkHops          = 32
)

// followDirLinks replaces each junction or directory Link in path with
// the target that Link names. A subst drive is a drive letter, not a
// Link, so the letter stays.
func followDirLinks(path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	abs = filepath.Clean(abs)
	for range maxLinkHops {
		next, changed := followOneLink(abs)
		if !changed {
			return abs, true
		}
		abs = next
	}
	return "", false
}

func followOneLink(path string) (string, bool) {
	vol := filepath.VolumeName(path)
	if vol == "" {
		return path, false
	}
	rest := strings.TrimPrefix(path[len(vol):], `\`)
	if rest == "" {
		return path, false
	}
	parts := strings.Split(rest, `\`)
	cur := strings.TrimRight(vol, `\`) + `\`
	for i, part := range parts {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		target, ok := dirLinkTarget(cur)
		if !ok {
			continue
		}
		next := target
		if i+1 < len(parts) {
			next = filepath.Join(append([]string{target}, parts[i+1:]...)...)
		}
		return filepath.Clean(next), true
	}
	return path, false
}

// dirLinkTarget is the directory a junction or directory Link names.
// A volume mount point names the volume root, and that mount stays the
// path. A Link that names a folder under a volume GUID is followed.
func dirLinkTarget(path string) (string, bool) {
	p, err := syscall.UTF16PtrFromString(long(path))
	if err != nil {
		return "", false
	}
	attr, err := syscall.GetFileAttributes(p)
	if err != nil || attr&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return "", false
	}
	h, err := syscall.CreateFile(p, fileReadAttributes, shareAll, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return "", false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	buf := make([]byte, maxReparse)
	var n uint32
	if err := syscall.DeviceIoControl(h, fsctlGetReparsePoint, nil, 0, &buf[0], uint32(len(buf)), &n, nil); err != nil {
		return "", false
	}
	target, ok := reparseTarget(buf[:n])
	if !ok || volumeRoot(target) {
		return "", false
	}
	target = guidPath(target)
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	return filepath.Clean(target), true
}

func reparseTarget(buf []byte) (string, bool) {
	if len(buf) < 16 {
		return "", false
	}
	tag := binary.LittleEndian.Uint32(buf[0:4])
	pathAt := 16
	switch tag {
	case reparseMountPoint:
	case reparseSymlink:
		if len(buf) < 20 {
			return "", false
		}
		pathAt = 20
	default:
		return "", false
	}
	off := int(binary.LittleEndian.Uint16(buf[8:10]))
	n := int(binary.LittleEndian.Uint16(buf[10:12]))
	if n < 2 || pathAt+off+n > len(buf) || n%2 != 0 {
		return "", false
	}
	chars := make([]uint16, n/2)
	for i := range chars {
		chars[i] = binary.LittleEndian.Uint16(buf[pathAt+off+i*2:])
	}
	target := syscall.UTF16ToString(chars)
	target = strings.TrimPrefix(target, `\??\`)
	if strings.HasPrefix(strings.ToUpper(target), `UNC\`) {
		target = `\\` + target[4:]
	}
	if target == "" {
		return "", false
	}
	return target, true
}

// volumeRoot reports whether target names a volume itself. A volume mount
// point does that. A folder under the volume GUID is a longer path.
func volumeRoot(target string) bool {
	target = strings.TrimPrefix(target, `\\?\`)
	target = strings.TrimRight(target, `\`)
	if !strings.HasPrefix(strings.ToLower(target), `volume{`) {
		return false
	}
	return !strings.Contains(target, `\`)
}

// guidPath keeps the prefix GetVolumePathName needs for a volume GUID.
func guidPath(target string) string {
	trimmed := strings.TrimPrefix(target, `\\?\`)
	if strings.HasPrefix(strings.ToLower(trimmed), `volume{`) {
		return `\\?\` + trimmed
	}
	return target
}

func reportedVolume(path string) (string, error) {
	vol, err := volumePath(path)
	if err != nil {
		vol, err = volumePath(filepath.Dir(path))
	}
	if err != nil {
		return "", err
	}
	vol = volumeMountPath(vol)
	if vol == "" {
		return "", fmt.Errorf("%s has no volume", path)
	}
	return vol, nil
}

// volumeMountPath is the form mountPoint can read. A volume GUID keeps
// the \\?\ prefix. Stripping that prefix makes a mounted folder look like
// an ordinary directory, and the parent volume is chosen instead.
func volumeMountPath(vol string) string {
	if vol == "" {
		return ""
	}
	trimmed := stripExtended(vol)
	if strings.HasPrefix(strings.ToLower(trimmed), `volume{`) {
		vol = `\\?\` + trimmed
	} else {
		vol = trimmed
	}
	if !strings.HasSuffix(vol, `\`) {
		vol += `\`
	}
	return vol
}

// driveRoot is the drive or share that path lives on, with a trailing separator.
func driveRoot(path string) string {
	if root := guidRoot(path); root != "" {
		return root
	}
	vol := filepath.VolumeName(stripExtended(path))
	if vol == "" {
		return ""
	}
	if strings.HasPrefix(vol, `\\`) {
		if strings.HasSuffix(vol, `\`) {
			return vol
		}
		return vol + `\`
	}
	return strings.TrimRight(vol, `\`) + `\`
}

// guidRoot is the volume root of a path spelled with a volume GUID. A
// folder under that GUID is not rewritten here: volumeOf asks mountPoint
// first, and a mounted folder stays the mounted volume.
func guidVolumeOfFolder(path string) string {
	path = volumeMountPath(path)
	trimmed := strings.TrimPrefix(path, `\\?\`)
	if !strings.HasPrefix(strings.ToLower(trimmed), `volume{`) {
		return ""
	}
	if mountPoint(path) {
		return path
	}
	name, _, _ := strings.Cut(trimmed, `\`)
	if name == "" {
		return ""
	}
	return `\\?\` + name + `\`
}

// preferDriveRoot returns the drive letter of a volume GUID root when that
// volume has a letter that is not a subst drive. A folder mount stays the
// mount path. A path spelled on a subst drive never reaches this, because
// that path keeps its letter.
func preferDriveRoot(vol string) string {
	vol = volumeMountPath(vol)
	if !volumeRoot(vol) {
		return vol
	}
	for letter := byte('A'); letter <= 'Z'; letter++ {
		root := string(letter) + `:\`
		if !strings.EqualFold(volumeGUIDOf(root), vol) {
			continue
		}
		if substLetter(string(letter) + ":") {
			continue
		}
		return root
	}
	return vol
}

func volumeGUIDOf(root string) string {
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 128)
	r, _, _ := getVolumeNameForVolumeMountPoint.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if r == 0 {
		return ""
	}
	name := syscall.UTF16ToString(buf)
	if name != "" && !strings.HasSuffix(name, `\`) {
		name += `\`
	}
	return name
}

func substLetter(letter string) bool {
	target := dosTarget(letter)
	return len(target) >= 2 && target[1] == ':'
}

func dosTarget(letter string) string {
	p, err := syscall.UTF16PtrFromString(letter)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 1024)
	n, _, _ := queryDosDevice.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	target := syscall.UTF16ToString(buf)
	target = strings.TrimPrefix(target, `\??\`)
	return strings.TrimRight(target, `\`)
}

func guidRoot(path string) string {
	path = strings.TrimPrefix(path, `\\?\`)
	if !strings.HasPrefix(strings.ToLower(path), `volume{`) {
		return ""
	}
	name, rest, _ := strings.Cut(path, `\`)
	if name == "" {
		return ""
	}
	if strings.TrimRight(rest, `\`) != "" {
		return ""
	}
	return `\\?\` + name + `\`
}

// mountPoint reports whether vol is a volume mount point. vol has a
// trailing separator, which the call requires.
func mountPoint(vol string) bool {
	vol = volumeMountPath(vol)
	p, err := syscall.UTF16PtrFromString(long(vol))
	if err != nil {
		return false
	}
	buf := make([]uint16, 128)
	r, _, _ := getVolumeNameForVolumeMountPoint.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	return r != 0
}

func volumePath(path string) (string, error) {
	p, err := syscall.UTF16PtrFromString(long(path))
	if err != nil {
		return "", err
	}
	buf := make([]uint16, 32768)
	r, _, callErr := getVolumePathName.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if r == 0 {
		return "", callErr
	}
	return syscall.UTF16ToString(buf), nil
}

func stripExtended(p string) string {
	switch {
	case strings.HasPrefix(p, `\\?\UNC\`):
		return `\\` + p[len(`\\?\UNC\`):]
	case strings.HasPrefix(p, `\\?\`):
		return p[len(`\\?\`):]
	default:
		return p
	}
}

func currentSID() (string, error) {
	token, err := syscall.OpenCurrentProcessToken()
	if err != nil {
		return "", err
	}
	defer func() { _ = token.Close() }()
	user, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	sid, err := user.User.Sid.String()
	runtime.KeepAlive(user)
	return sid, err
}

// claimInfo writes the $I file and returns the shared suffix of the pair.
// The Candidate is still in place when this returns.
func claimInfo(bin, base, abs string, info os.FileInfo) (string, string, error) {
	ext := filepath.Ext(base)
	if len(ext) > 16 {
		ext = ""
	}
	for range 100 {
		id, err := randomID()
		if err != nil {
			return "", "", err
		}
		suffix := id + ext
		iPath := filepath.Join(bin, "$I"+suffix)
		rPath := filepath.Join(bin, "$R"+suffix)
		if exists(iPath) || exists(rPath) {
			continue
		}
		if err := writeInfo(iPath, abs, fileSize(info)); err != nil {
			if errors.Is(err, os.ErrExist) {
				continue
			}
			return "", "", err
		}
		return suffix, iPath, nil
	}
	return "", "", errors.New("the trash has no free name")
}

func fileSize(info os.FileInfo) uint64 {
	if info.IsDir() || info.Size() < 0 {
		return 0
	}
	return uint64(info.Size())
}

func randomID() (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	out := make([]byte, len(b))
	for i, c := range b {
		out[i] = alphabet[int(c)%len(alphabet)]
	}
	return string(out), nil
}

// writeInfo writes a version-2 $I file. The path length counts UTF-16
// code units and includes the trailing NUL. The file ends at that path.
func writeInfo(path, original string, size uint64) error {
	encoded := utf16.Encode([]rune(original + "\x00"))
	buf := make([]byte, 28+len(encoded)*2)
	binary.LittleEndian.PutUint64(buf[0:], recycleVersion)
	binary.LittleEndian.PutUint64(buf[8:], size)
	binary.LittleEndian.PutUint64(buf[16:], nowFiletime())
	binary.LittleEndian.PutUint32(buf[24:], uint32(len(encoded)))
	for i, u := range encoded {
		binary.LittleEndian.PutUint16(buf[28+i*2:], u)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(buf)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(path)
		if werr != nil {
			return werr
		}
		return cerr
	}
	return nil
}

func nowFiletime() uint64 {
	// 100-nanosecond intervals since 1601-01-01 UTC. A Duration cannot
	// span from that epoch to now, so the count is taken from the Unix epoch.
	const windowsToUnix = 116444736000000000
	return uint64(time.Now().UnixNano()/100) + windowsToUnix
}

func findRecycled(bin, abs string) (string, error) {
	entries, err := os.ReadDir(bin)
	if err != nil {
		return "", err
	}
	var bestWhen uint64
	var best string
	var found bool
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), "$I") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(bin, e.Name()))
		if err != nil {
			return "", err
		}
		got, when, ok := parseRecycleInfo(data)
		if !ok || got != abs {
			continue
		}
		if !found || when >= bestWhen {
			found = true
			bestWhen = when
			best = strings.TrimPrefix(e.Name(), "$I")
		}
	}
	if !found {
		return "", fmt.Errorf("%s is not in the trash", abs)
	}
	return best, nil
}

func parseRecycleInfo(data []byte) (path string, when uint64, ok bool) {
	if len(data) < 28 {
		return "", 0, false
	}
	if binary.LittleEndian.Uint64(data[0:8]) != recycleVersion {
		return "", 0, false
	}
	when = binary.LittleEndian.Uint64(data[16:24])
	n := binary.LittleEndian.Uint32(data[24:28])
	end := 28 + int(n)*2
	if n == 0 || end != len(data) {
		return "", 0, false
	}
	chars := make([]uint16, n)
	for i := range chars {
		chars[i] = binary.LittleEndian.Uint16(data[28+i*2:])
	}
	if chars[n-1] != 0 {
		return "", 0, false
	}
	path = string(utf16.Decode(chars[:n-1]))
	if path == "" {
		return "", 0, false
	}
	return path, when, true
}

func fileAttributes(path string) (uint32, error) {
	p, err := syscall.UTF16PtrFromString(long(path))
	if err != nil {
		return 0, err
	}
	attr, err := syscall.GetFileAttributes(p)
	if err != nil {
		return 0, err
	}
	// These bits are reported by GetFileAttributes and rejected by
	// SetFileAttributes. Every other recorded bit is written back.
	const cannotSet = syscall.FILE_ATTRIBUTE_DIRECTORY |
		syscall.FILE_ATTRIBUTE_REPARSE_POINT |
		0x40 | // device
		0x200 | // sparse
		0x800 | // compressed
		0x4000 | // encrypted
		0x8000 | // integrity stream
		0x10000 | // virtual
		0x20000 | // no scrub
		0x40000 | // recall on open
		0x80000 | // pinned
		0x100000 | // unpinned
		0x400000 // recall on data access
	got := attr &^ cannotSet
	if got == 0 {
		return syscall.FILE_ATTRIBUTE_NORMAL, nil
	}
	return got, nil
}

func setAttributes(path string, attr uint32) error {
	if attr == 0 {
		return nil
	}
	p, err := syscall.UTF16PtrFromString(long(path))
	if err != nil {
		return err
	}
	r, _, callErr := setFileAttributes.Call(uintptr(unsafe.Pointer(p)), uintptr(attr))
	if r == 0 {
		return callErr
	}
	return nil
}

func hideInfo(path string) {
	_ = setAttributes(path, syscall.FILE_ATTRIBUTE_HIDDEN)
}

// notifyRemoved tells the shell that path left its parent. A directory
// uses the directory event. The parent is refreshed so a folder does not
// stay on screen after a Clean.
func notifyRemoved(path string, dir bool) {
	event := uintptr(shcneDelete)
	if dir {
		event = shcneRmDir
	}
	notify(event, path)
	notify(shcneUpdateDir, filepath.Dir(path))
}

// notifyRestored tells the shell that path is back in its parent.
func notifyRestored(path string, dir bool) {
	event := uintptr(shcneCreate)
	if dir {
		event = shcneMkDir
	}
	notify(event, path)
	notify(shcneUpdateDir, filepath.Dir(path))
}

func notify(event uintptr, path string) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return
	}
	_, _, _ = shChangeNotify.Call(event, shcnfPathW, uintptr(unsafe.Pointer(p)), 0)
}
