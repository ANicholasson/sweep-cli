//go:build linux || darwin

package trash

import (
	"errors"
	"os"
	"syscall"
)

func moveNew(oldpath, oldRoot, newpath, newRoot string) error {
	return renameNoReplace(oldpath, oldRoot, newpath, newRoot)
}

func nameTaken(err error) bool {
	return errors.Is(err, os.ErrExist) || errors.Is(err, syscall.ENOTEMPTY)
}
