//go:build linux || darwin || windows

package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func place(abs, filesDir, infoDir string) (string, string, error) {
	base := filepath.Base(abs)
	if base == "." || base == ".." || base == string(filepath.Separator) {
		return "", "", fmt.Errorf("%s has no name", abs)
	}
	for n := 1; n < 100000; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s.%d", base, n)
		}
		infoPath := filepath.Join(infoDir, name+".trashinfo")
		filePath := filepath.Join(filesDir, name)
		if exists(infoPath) || exists(filePath) {
			continue
		}
		body := "[Trash Info]\nPath=" + escape(abs) + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
		f, err := os.OpenFile(infoPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", "", err
		}
		_, werr := f.WriteString(body)
		cerr := f.Close()
		if werr != nil || cerr != nil {
			_ = os.Remove(infoPath)
			if werr != nil {
				return "", "", werr
			}
			return "", "", cerr
		}
		// The info file is closed. A test can stop the process here, before
		// the caller renames the Candidate into the trash.
		holdAfterInfo()
		return name, infoPath, nil
	}
	return "", "", errors.New("the trash has no free name")
}

// holdAfterInfo blocks when SWEEP_AFTER_INFO is set. The info file is
// already on disk and the Candidate has not been renamed into the trash.
// A test sets it so it can stop the process at that step. Unset, it
// returns at once.
func holdAfterInfo() {
	if os.Getenv("SWEEP_AFTER_INFO") == "" {
		return
	}
	for {
		time.Sleep(time.Hour)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func find(abs, infoDir string) (name, infoPath string, err error) {
	entries, err := os.ReadDir(infoDir)
	if err != nil {
		return "", "", err
	}
	var bestDate, bestName, bestPath string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".trashinfo") {
			continue
		}
		infoPath := filepath.Join(infoDir, e.Name())
		data, err := os.ReadFile(infoPath)
		if err != nil {
			return "", "", err
		}
		got, when, ok := parseInfo(string(data))
		if !ok || got != abs {
			continue
		}
		if when >= bestDate {
			bestDate = when
			bestName = strings.TrimSuffix(e.Name(), ".trashinfo")
			bestPath = infoPath
		}
	}
	if bestName == "" {
		return "", "", fmt.Errorf("%s is not in the trash", abs)
	}
	return bestName, bestPath, nil
}

func parseInfo(text string) (path, when string, ok bool) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) == 0 || lines[0] != "[Trash Info]" {
		return "", "", false
	}
	for _, line := range lines[1:] {
		if rest, found := strings.CutPrefix(line, "Path="); found {
			decoded, err := unescape(rest)
			if err != nil {
				return "", "", false
			}
			path = decoded
		}
		if rest, found := strings.CutPrefix(line, "DeletionDate="); found {
			when = rest
		}
	}
	return path, when, path != ""
}

func escape(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		c := p[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', strings.ContainsRune("-_.~/", rune(c)):
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func unescape(s string) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", errors.New("the trash info has a bad Path")
		}
		n, err := strconv.ParseUint(s[i+1:i+3], 16, 8)
		if err != nil {
			return "", errors.New("the trash info has a bad Path")
		}
		b.WriteByte(byte(n))
		i += 2
	}
	return b.String(), nil
}
