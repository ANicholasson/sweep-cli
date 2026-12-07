//go:build windows

package trash

import (
	"syscall"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
)

func fileID(t *testing.T, path string) scan.FileID {
	t.Helper()
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	const share = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE | syscall.FILE_SHARE_DELETE
	const itself = syscall.FILE_FLAG_BACKUP_SEMANTICS | syscall.FILE_FLAG_OPEN_REPARSE_POINT
	h, err := syscall.CreateFile(p, 0, share, nil, syscall.OPEN_EXISTING, itself, 0)
	if err != nil {
		t.Fatal(err)
	}
	var info syscall.ByHandleFileInformation
	err = syscall.GetFileInformationByHandle(h, &info)
	cerr := syscall.CloseHandle(h)
	if err != nil {
		t.Fatal(err)
	}
	if cerr != nil {
		t.Fatal(cerr)
	}
	return scan.FileID{
		Volume: uint64(info.VolumeSerialNumber),
		File:   uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow),
	}
}
