//go:build windows

package trash

import (
	"errors"
	"os"
)

func moveNew(oldpath, oldRoot, newpath, newRoot string) error {
	return renameBetween(oldpath, oldRoot, false, newpath, newRoot, false)
}

func nameTaken(err error) bool {
	return errors.Is(err, os.ErrExist)
}
