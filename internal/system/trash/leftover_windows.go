//go:build windows

package trash

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/ANicholasson/sweep-cli/internal/domain"
)

const fileNonDirectoryFile = 0x00000040

type recordDir struct {
	parent syscall.Handle
	fd     syscall.Handle
	path   string
	root   string
}

func (d *recordDir) close() {
	if d.fd != 0 {
		_ = syscall.CloseHandle(d.fd)
		d.fd = 0
	}
	if d.parent != 0 {
		_ = syscall.CloseHandle(d.parent)
		d.parent = 0
	}
}

func openRecordDir(root, home string, create bool) (*recordDir, error) {
	parent, err := openBeneath(home, root, destAccess)
	if err != nil {
		return nil, err
	}
	fd, err := openRelative(parent, domain.RecordDir, parentAccess, dirOptions)
	if err != nil && create && os.IsNotExist(err) {
		if mkErr := mkdirRelative(parent, domain.RecordDir); mkErr != nil && !os.IsExist(mkErr) {
			_ = syscall.CloseHandle(parent)
			return nil, mkErr
		}
		fd, err = openRelative(parent, domain.RecordDir, parentAccess, dirOptions)
	}
	if err != nil {
		_ = syscall.CloseHandle(parent)
		return nil, err
	}
	rep, rerr := handleIsReparse(fd)
	if rerr != nil || rep {
		_ = syscall.CloseHandle(fd)
		_ = syscall.CloseHandle(parent)
		if rerr != nil {
			return nil, rerr
		}
		return nil, fmt.Errorf("%s is a Link", filepath.Join(home, domain.RecordDir))
	}
	return &recordDir{parent: parent, fd: fd, path: filepath.Join(home, domain.RecordDir), root: root}, nil
}

func openRecordAt(root, dir string) (*recordDir, error) {
	fd, err := openBeneath(dir, root, parentAccess)
	if err != nil {
		return nil, err
	}
	rep, rerr := handleIsReparse(fd)
	if rerr != nil || rep {
		_ = syscall.CloseHandle(fd)
		if rerr != nil {
			return nil, rerr
		}
		return nil, fmt.Errorf("%s is a Link", dir)
	}
	return &recordDir{fd: fd, path: dir, root: root}, nil
}

func saveRecord(root, home, path, aside string) error {
	d, err := openRecordDir(root, home, true)
	if err != nil {
		return err
	}
	defer d.close()
	items, err := d.list()
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.Path == path && item.Aside != aside {
			return fmt.Errorf("%s is still recorded at %s", path, item.Aside)
		}
	}
	id, err := d.freeID()
	if err != nil {
		return err
	}
	return d.write(id, marshalRecord(path, aside))
}

func readRecordDir(root, dir string) ([]domain.Leftover, error) {
	d, err := openRecordAt(root, dir)
	if err != nil {
		return nil, err
	}
	defer d.close()
	return d.list()
}

func dropRecord(root, dir, key string) error {
	d, err := openRecordAt(root, dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer d.close()
	names, err := listNames(d.fd)
	if err != nil {
		return err
	}
	removed := false
	for _, name := range names {
		if strings.HasPrefix(name, ".") {
			continue
		}
		item, ok := d.read(name)
		if !ok || (item.Path != key && item.Aside != key) {
			continue
		}
		if err := removeRelative(d.fd, name); err != nil && !os.IsNotExist(err) {
			return err
		}
		removed = true
	}
	if !removed {
		return nil
	}
	left, err := listNames(d.fd)
	if err != nil {
		return err
	}
	if len(realNames(left)) == 0 {
		if err := d.clearStaleTemps(left); err != nil {
			return err
		}
		left, err = listNames(d.fd)
		if err != nil {
			return err
		}
		if hasEntries(left) {
			return nil
		}
		parent := filepath.Dir(dir)
		base := filepath.Base(dir)
		d.close()
		return removeEmptyName(root, parent, base)
	}
	return nil
}

func (d *recordDir) list() ([]domain.Leftover, error) {
	names, err := listNames(d.fd)
	if err != nil {
		return nil, err
	}
	var out []domain.Leftover
	for _, name := range names {
		if strings.HasPrefix(name, ".") {
			continue
		}
		item, ok := d.read(name)
		if !ok {
			continue
		}
		item.Dir = d.path
		out = append(out, item)
	}
	return out, nil
}

func (d *recordDir) read(name string) (domain.Leftover, bool) {
	h, err := openRelative(d.fd, name, syscall.GENERIC_READ|synchronize, fileOpenReparsePoint|fileSynchronousNonalert|fileNonDirectoryFile)
	if err != nil {
		return domain.Leftover{}, false
	}
	rep, err := handleIsReparse(h)
	if err != nil || rep {
		_ = syscall.CloseHandle(h)
		return domain.Leftover{}, false
	}
	f := os.NewFile(uintptr(h), name)
	data, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		return domain.Leftover{}, false
	}
	return unmarshalRecord(data)
}

func (d *recordDir) freeID() (string, error) {
	names, err := listNames(d.fd)
	if err != nil {
		return "", err
	}
	used := map[string]bool{}
	for _, name := range names {
		used[name] = true
	}
	for n := 1; n < 100000; n++ {
		id := strconv.Itoa(n)
		if !used[id] {
			return id, nil
		}
	}
	return "", errors.New("no free name")
}

func (d *recordDir) write(id string, body []byte) error {
	tmp, h, err := d.createTemp()
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(h), tmp)
	_, werr := f.Write(body)
	serr := f.Sync()
	cerr := f.Close()
	if werr != nil || serr != nil || cerr != nil {
		_ = removeRelative(d.fd, tmp)
		if werr != nil {
			return werr
		}
		if serr != nil {
			return serr
		}
		return cerr
	}
	src, err := openRelative(d.fd, tmp, deleteAccess|fileReadAttributes|synchronize, fileOpenReparsePoint|fileSynchronousNonalert|fileNonDirectoryFile)
	if err != nil {
		_ = removeRelative(d.fd, tmp)
		return err
	}
	if err := renameByHandle(src, d.fd, id); err != nil {
		_ = syscall.CloseHandle(src)
		_ = removeRelative(d.fd, tmp)
		return err
	}
	_ = syscall.CloseHandle(src)
	return nil
}

// createTemp creates one new temp file. A name that is already there is left
// alone, so a killed write does not block the next record and a temp another
// Clean is still writing is not taken.
func (d *recordDir) createTemp() (string, syscall.Handle, error) {
	pid := os.Getpid()
	for n := 1; n < 100000; n++ {
		tmp := ".tmp-" + strconv.Itoa(pid) + "-" + strconv.Itoa(n)
		h, err := createNewFile(d.fd, tmp)
		if err == nil {
			return tmp, h, nil
		}
		if os.IsExist(err) || errors.Is(err, syscall.ERROR_ALREADY_EXISTS) || errors.Is(err, syscall.ERROR_FILE_EXISTS) {
			continue
		}
		return "", 0, err
	}
	return "", 0, errors.New("no free name")
}

func (d *recordDir) clearStaleTemps(names []string) error {
	for _, name := range names {
		if !staleTempName(name) {
			continue
		}
		if err := removeRelative(d.fd, name); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err == nil {
		_ = syscall.CloseHandle(h)
		return true
	}
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED)
}

const processQueryLimitedInformation = 0x1000

func createNewFile(parent syscall.Handle, name string) (syscall.Handle, error) {
	chars, err := syscall.UTF16FromString(name)
	if err != nil {
		return 0, err
	}
	if len(chars) < 2 || len(chars)*2 > 0xffff {
		return 0, errors.New("a component has no usable name")
	}
	us := ntUnicodeString{
		Length:        uint16((len(chars) - 1) * 2),
		MaximumLength: uint16(len(chars) * 2),
		Buffer:        &chars[0],
	}
	oa := objectAttributes{
		RootDirectory: parent,
		ObjectName:    &us,
		Attributes:    objCaseInsensitive,
	}
	oa.Length = uint32(unsafe.Sizeof(oa))
	var iosb ioStatusBlock
	var h syscall.Handle
	status, _, _ := ntCreateFile.Call(
		uintptr(unsafe.Pointer(&h)),
		uintptr(syscall.GENERIC_WRITE|synchronize),
		uintptr(unsafe.Pointer(&oa)),
		uintptr(unsafe.Pointer(&iosb)),
		0,
		uintptr(syscall.FILE_ATTRIBUTE_NORMAL),
		uintptr(shareAll),
		fileCreate,
		uintptr(fileOpenReparsePoint|fileSynchronousNonalert|fileNonDirectoryFile),
		0,
		0,
	)
	runtime.KeepAlive(chars)
	runtime.KeepAlive(&us)
	runtime.KeepAlive(&oa)
	runtime.KeepAlive(&iosb)
	if status != 0 {
		return 0, ntErrno(status)
	}
	return h, nil
}

func realNames(names []string) []string {
	var out []string
	for _, name := range names {
		if strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, name)
	}
	return out
}
