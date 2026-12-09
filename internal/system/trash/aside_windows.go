//go:build windows

package trash

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
)

func moveNew(oldpath, oldRoot, newpath, newRoot string) error {
	return renameBetween(oldpath, oldRoot, false, newpath, newRoot, false)
}

func nameTaken(err error) bool {
	return errors.Is(err, os.ErrExist)
}

func mkdirIn(root, dir, name string, _ os.FileMode) error {
	parent, err := openBeneath(dir, root, destAccess)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(parent) }()
	if err := mkdirRelative(parent, name); err != nil {
		return &os.PathError{Op: "mkdir", Path: name, Err: err}
	}
	return nil
}

var setFileInformationByHandle = syscall.NewLazyDLL("kernel32.dll").NewProc("SetFileInformationByHandle")

const fileBasicInfo = 0

func setModeIn(root, dir, name string, mode os.FileMode) error {
	if mode.Perm()&0o200 != 0 {
		return nil
	}
	parent, err := openBeneath(dir, root, parentAccess)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(parent) }()
	h, err := openRelative(parent, name, fileReadAttributes|fileWriteAttributes|synchronize, dirOptions)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	rep, err := handleIsReparse(h)
	if err != nil {
		return err
	}
	if rep {
		return &os.PathError{Op: "chmod", Path: name, Err: errors.New("it is a Link")}
	}
	info, err := handleInfo(h)
	if err != nil {
		return err
	}
	if info.FileAttributes&syscall.FILE_ATTRIBUTE_READONLY != 0 {
		return nil
	}
	if err := setReadOnly(h, info.FileAttributes|syscall.FILE_ATTRIBUTE_READONLY); err != nil {
		return &os.PathError{Op: "chmod", Path: name, Err: err}
	}
	return nil
}

func setReadOnly(h syscall.Handle, attr uint32) error {
	info := struct {
		creation   int64
		access     int64
		write      int64
		change     int64
		attributes uint32
		_          uint32
	}{attributes: attr}
	r, _, err := setFileInformationByHandle.Call(
		uintptr(h),
		fileBasicInfo,
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Sizeof(info)),
	)
	runtime.KeepAlive(&info)
	if r == 0 {
		return err
	}
	return nil
}

func namesIn(root, dir string) ([]string, error) {
	h, err := openBeneath(dir, root, parentAccess)
	if err != nil {
		return nil, err
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	return listNames(h)
}

func setMtimeIn(root, dir, name string, when time.Time) error {
	parent, err := openBeneath(dir, root, parentAccess)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(parent) }()
	h, err := openRelative(parent, name, fileWriteAttributes|synchronize, dirOptions)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	ft := syscall.NsecToFiletime(when.UnixNano())
	if err := syscall.SetFileTime(h, nil, &ft, &ft); err != nil {
		return &os.PathError{Op: "chtimes", Path: name, Err: err}
	}
	return nil
}

func removeEmptyName(root, dir, name string) error {
	parent, h, err := openEmpty(root, dir, name)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(parent) }()
	if h == 0 {
		return &os.PathError{Op: "remove", Path: name, Err: errors.New("not an empty directory")}
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	return markDeleted(h)
}

func releaseIf(root, path string, id scan.FileID) error {
	parent, h, err := openEmpty(root, filepath.Dir(path), filepath.Base(path))
	if err != nil || h == 0 {
		if parent != 0 {
			if closeErr := syscall.CloseHandle(parent); closeErr != nil {
				return nil
			}
		}
		return nil
	}
	defer func() { _ = syscall.CloseHandle(parent) }()
	defer func() { _ = syscall.CloseHandle(h) }()
	info, err := handleInfo(h)
	if err != nil {
		return nil
	}
	file := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	if uint64(info.VolumeSerialNumber) != id.Volume || file != id.File {
		return nil
	}
	if err := markDeleted(h); err != nil {
		return nil
	}
	return nil
}

// openEmpty opens dir without following a Link at root or beneath it, and
// opens name the same way when it is an empty directory. h is 0 when name
// is a Link, is not a directory, or still holds a name. The caller closes
// both handles.
func openEmpty(root, dir, name string) (parent, h syscall.Handle, err error) {
	if name == "" || name == "." || name == ".." {
		return 0, 0, &os.PathError{Op: "open", Path: name, Err: errors.New("a component has no usable name")}
	}
	parent, err = openBeneath(dir, root, parentAccess)
	if err != nil {
		return 0, 0, err
	}
	h, err = openRelative(parent, name, deleteAccess|fileListDirectory|fileReadAttributes|synchronize|standardRightsRead, childOptions)
	if err != nil {
		return parent, 0, nil
	}
	rep, rerr := handleIsReparse(h)
	if rerr != nil || rep {
		_ = syscall.CloseHandle(h)
		return parent, 0, nil
	}
	dirOK, derr := handleIsDir(h)
	if derr != nil || !dirOK {
		_ = syscall.CloseHandle(h)
		return parent, 0, nil
	}
	names, nerr := listNames(h)
	if nerr != nil || len(names) != 0 {
		_ = syscall.CloseHandle(h)
		return parent, 0, nil
	}
	return parent, h, nil
}
