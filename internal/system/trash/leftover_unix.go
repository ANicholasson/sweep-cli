//go:build linux || darwin

package trash

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"golang.org/x/sys/unix"
)

type recordDir struct {
	parent int
	fd     int
	path   string
}

func (d *recordDir) close() {
	if d.fd >= 0 {
		_ = syscall.Close(d.fd)
		d.fd = -1
	}
	if d.parent >= 0 {
		_ = syscall.Close(d.parent)
		d.parent = -1
	}
}

func openRecordDir(root, home string, create bool) (*recordDir, error) {
	parent, err := openBeneath(home, root)
	if err != nil {
		return nil, err
	}
	fd, err := openAt(parent, domain.RecordDir, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	if err != nil && create && errors.Is(err, syscall.ENOENT) {
		if mkErr := unix.Mkdirat(parent, domain.RecordDir, 0o755); mkErr != nil && !errors.Is(mkErr, syscall.EEXIST) {
			_ = syscall.Close(parent)
			return nil, mkErr
		}
		if err = unix.Fsync(parent); err != nil && !syncUnsupported(err) {
			_ = syscall.Close(parent)
			return nil, err
		}
		fd, err = openAt(parent, domain.RecordDir, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY|syscall.O_CLOEXEC, 0)
	}
	if err != nil {
		_ = syscall.Close(parent)
		if errors.Is(err, syscall.ELOOP) || errors.Is(err, syscall.ENOTDIR) {
			return nil, fmt.Errorf("%s is a Link", filepath.Join(home, domain.RecordDir))
		}
		return nil, err
	}
	return &recordDir{parent: parent, fd: fd, path: filepath.Join(home, domain.RecordDir)}, nil
}

func openRecordAt(root, dir string) (*recordDir, error) {
	fd, err := openBeneath(dir, root)
	if err != nil {
		return nil, err
	}
	return &recordDir{parent: -1, fd: fd, path: dir}, nil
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
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOENT) {
			return nil
		}
		return err
	}
	defer d.close()
	names, err := namesOf(d.fd)
	if err != nil {
		return err
	}
	removed := false
	for _, name := range names {
		if name == "." || name == ".." || strings.HasPrefix(name, ".") {
			continue
		}
		item, ok := d.read(name)
		if !ok || (item.Path != key && item.Aside != key) {
			continue
		}
		if err := unix.Unlinkat(d.fd, name, 0); err != nil && !errors.Is(err, syscall.ENOENT) {
			return err
		}
		removed = true
	}
	if !removed {
		return nil
	}
	left, err := namesOf(d.fd)
	if err != nil {
		return err
	}
	if len(realNames(left)) == 0 {
		if err := d.clearStaleTemps(left); err != nil {
			return err
		}
		left, err = namesOf(d.fd)
		if err != nil {
			return err
		}
		if hasEntries(left) {
			if err := unix.Fsync(d.fd); err != nil && !syncUnsupported(err) {
				return err
			}
			return nil
		}
		d.close()
		return removeEmptyName(root, filepath.Dir(dir), filepath.Base(dir))
	}
	if err := unix.Fsync(d.fd); err != nil && !syncUnsupported(err) {
		return err
	}
	return nil
}

func (d *recordDir) list() ([]domain.Leftover, error) {
	names, err := namesOf(d.fd)
	if err != nil {
		return nil, err
	}
	var out []domain.Leftover
	for _, name := range names {
		if name == "." || name == ".." || strings.HasPrefix(name, ".") {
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
	fd, err := openAt(d.fd, name, syscall.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return domain.Leftover{}, false
	}
	f := os.NewFile(uintptr(fd), name)
	data, err := io.ReadAll(f)
	_ = f.Close()
	if err != nil {
		return domain.Leftover{}, false
	}
	return unmarshalRecord(data)
}

func (d *recordDir) freeID() (string, error) {
	names, err := namesOf(d.fd)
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
	tmp, fd, err := d.createTemp()
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), tmp)
	_, werr := f.Write(body)
	serr := f.Sync()
	cerr := f.Close()
	if werr != nil || serr != nil || cerr != nil {
		_ = unix.Unlinkat(d.fd, tmp, 0)
		if werr != nil {
			return werr
		}
		if serr != nil {
			return serr
		}
		return cerr
	}
	if err := renameAt(d.fd, tmp, d.fd, id); err != nil {
		_ = unix.Unlinkat(d.fd, tmp, 0)
		return err
	}
	if err := unix.Fsync(d.fd); err != nil && !syncUnsupported(err) {
		return err
	}
	return nil
}

// createTemp creates one new temp file. A name that is already there is left
// alone, so a killed write does not block the next record and a temp another
// Clean is still writing is not taken.
func (d *recordDir) createTemp() (string, int, error) {
	pid := os.Getpid()
	for n := 1; n < 100000; n++ {
		tmp := ".tmp-" + strconv.Itoa(pid) + "-" + strconv.Itoa(n)
		fd, err := openAt(d.fd, tmp, syscall.O_CREAT|syscall.O_EXCL|syscall.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0o644)
		if err == nil {
			return tmp, fd, nil
		}
		if os.IsExist(err) {
			continue
		}
		return "", -1, err
	}
	return "", -1, errors.New("no free name")
}

func (d *recordDir) clearStaleTemps(names []string) error {
	for _, name := range names {
		if !staleTempName(name) {
			continue
		}
		if err := unix.Unlinkat(d.fd, name, 0); err != nil && !errors.Is(err, syscall.ENOENT) {
			return err
		}
	}
	return nil
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func syncUnsupported(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	return errno == syscall.EINVAL || errno == syscall.ENOTSUP
}

func realNames(names []string) []string {
	var out []string
	for _, name := range names {
		if name == "." || name == ".." || strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, name)
	}
	return out
}
