package main_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type binaries struct {
	sweep, fixture string
	config         string
	cache          string
	home           string
	// data is the directory XDG_DATA_HOME points at, so a Clean's trash is
	// there and never in the machine's own trash. Empty uses a fresh
	// temporary directory. omitData leaves XDG_DATA_HOME unset, so Windows
	// uses the Recycle Bin. A test that sets omitData restores what it moves.
	data     string
	omitData bool
	// pwd is the PWD a shell would export for the working directory. Empty
	// leaves the environment's PWD. Set it when that directory is reached
	// through a Link and the Plan should keep that spelling.
	pwd string
}

var (
	builtOnce sync.Once
	builtBins binaries
	builtErr  error

	fixtureOnce sync.Once
	fixtureSrc  string
	fixtureKey  answerKey
	fixtureErr  error
)

func build(t *testing.T) binaries {
	t.Helper()
	builtOnce.Do(func() {
		dir, err := os.MkdirTemp("", "sweep-test-bin-")
		if err != nil {
			builtErr = err
			return
		}
		exe := func(name string) string {
			if runtime.GOOS == "windows" {
				name += ".exe"
			}
			return filepath.Join(dir, name)
		}
		builtBins = binaries{sweep: exe("sweep"), fixture: exe("fixture")}
		if out, err := exec.Command("go", "build", "-o", builtBins.sweep, ".").CombinedOutput(); err != nil {
			builtErr = fmt.Errorf("go build sweep: %w\n%s", err, out)
			return
		}
		if out, err := exec.Command("go", "build", "-o", builtBins.fixture, "../../tools/fixture").CombinedOutput(); err != nil {
			builtErr = fmt.Errorf("go build fixture: %w\n%s", err, out)
		}
	})
	if builtErr != nil {
		t.Fatal(builtErr)
	}
	return builtBins
}

type answerKey struct {
	Version      int
	Root         string
	SharedCaches []string `json:"shared_caches"`
	Candidates   []struct{ Path, Kind string }
	Traps        []struct{ Path, Reason string }
}

func (b binaries) buildFixture(t *testing.T) (string, answerKey) {
	t.Helper()
	fixtureOnce.Do(func() {
		dir, err := os.MkdirTemp("", "sweep-test-fixture-")
		if err != nil {
			fixtureErr = err
			return
		}
		fixtureSrc = filepath.Join(dir, "fixture")
		if out, err := exec.Command(b.fixture, fixtureSrc).CombinedOutput(); err != nil {
			fixtureErr = fmt.Errorf("fixture: %w\n%s", err, out)
			return
		}
		data, err := os.ReadFile(filepath.Join(fixtureSrc, "answer-key.json"))
		if err != nil {
			fixtureErr = err
			return
		}
		if err := json.Unmarshal(data, &fixtureKey); err != nil {
			fixtureErr = err
			return
		}
		if fixtureKey.Version != 1 {
			fixtureErr = fmt.Errorf("the Answer key is version %d, and these tests read version 1", fixtureKey.Version)
		}
	})
	if fixtureErr != nil {
		t.Fatal(fixtureErr)
	}
	dir := filepath.Join(t.TempDir(), "fixture")
	if err := copyFixture(fixtureSrc, dir); err != nil {
		t.Fatal(err)
	}
	return dir, fixtureKey
}

// copyFixture copies a Fixture the fixture tool built. Hard links stay one
// file, a symlink or a Windows junction stays a Link, and times stay so git
// still sees the same work tree.
func copyFixture(src, dst string) error {
	type seenFile struct {
		info os.FileInfo
		path string
	}
	var seen []seenFile
	var dirs []string
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			mapped, err := copiedLinkTarget(src, dst, p, link)
			if err != nil {
				return err
			}
			return os.Symlink(mapped, target)
		case info.Mode()&fs.ModeIrregular != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			mapped, err := copiedLinkTarget(src, dst, p, link)
			if err != nil {
				return err
			}
			if err := makeJunction(target, mapped); err != nil {
				return err
			}
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir():
			dirs = append(dirs, p)
			return os.MkdirAll(target, info.Mode().Perm())
		default:
			for _, s := range seen {
				if os.SameFile(info, s.info) {
					return os.Link(s.path, target)
				}
			}
			if err := copyFile(p, target, info.Mode().Perm()); err != nil {
				return err
			}
			seen = append(seen, seenFile{info: info, path: target})
			return os.Chtimes(target, info.ModTime(), info.ModTime())
		}
	})
	if err != nil {
		return err
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		info, err := os.Lstat(dirs[i])
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, dirs[i])
		if err != nil {
			return err
		}
		if err := os.Chtimes(filepath.Join(dst, rel), info.ModTime(), info.ModTime()); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		_ = in.Close()
		return err
	}
	_, copyErr := io.Copy(out, in)
	inErr := in.Close()
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	if inErr != nil {
		return inErr
	}
	return closeErr
}

func makeJunction(path, target string) error {
	if runtime.GOOS != "windows" {
		return os.Symlink(target, path)
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", path, target).CombinedOutput()
	if err != nil {
		return fmt.Errorf("mklink /J: %w: %s", err, out)
	}
	return nil
}

// copiedLinkTarget is the target a copied Link should use. A Windows
// junction can name its target in the NT namespace, which mklink does not
// accept. An absolute target inside the source Fixture is rewritten into
// the copy, so the copy does not keep pointing at the shared tree.
func copiedLinkTarget(src, dst, linkPath, raw string) (string, error) {
	target := junctionDOS(raw)
	abs := target
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(filepath.Dir(linkPath), abs)
	}
	if opened, err := filepath.EvalSymlinks(abs); err == nil {
		abs = opened
	}
	srcReal := src
	if opened, err := filepath.EvalSymlinks(src); err == nil {
		srcReal = opened
	}
	rel, err := filepath.Rel(srcReal, abs)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		if filepath.IsAbs(target) {
			return target, nil
		}
		return abs, nil
	}
	return filepath.Join(dst, rel), nil
}

func junctionDOS(target string) string {
	switch {
	case strings.HasPrefix(target, `\??\UNC\`):
		return `\\` + target[len(`\??\UNC\`):]
	case strings.HasPrefix(target, `\??\Volume{`):
		return `\\?\` + target[len(`\??\`):]
	case strings.HasPrefix(target, `\??\`):
		return target[len(`\??\`):]
	case strings.HasPrefix(target, `\\?\UNC\`):
		return `\\` + target[len(`\\?\UNC\`):]
	case strings.HasPrefix(target, `\\?\Volume{`):
		return target
	case strings.HasPrefix(target, `\\?\`):
		rest := target[len(`\\?\`):]
		if len(rest) >= 2 && rest[1] == ':' {
			return rest
		}
		return target
	default:
		return target
	}
}

type ran struct {
	stdout, stderr string
	status         int
}

func (b binaries) run(t *testing.T, dir string, args ...string) ran {
	t.Helper()
	return b.runWith(t, dir, b.commandEnv(t), args...)
}

func (b binaries) runWith(t *testing.T, dir string, env []string, args ...string) ran {
	t.Helper()
	cmd := exec.Command(b.sweep, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return ran{stdout.String(), stderr.String(), cmd.ProcessState.ExitCode()}
}

// du asks for 512-byte blocks, which GNU du and BSD du both give exactly,
// where -k would round each total up to 1024.
func du(t *testing.T, path string) int64 {
	t.Helper()
	cmd := exec.Command("du", "-s", path)
	cmd.Env = append(without(os.Environ(), "DU_BLOCK_SIZE", "BLOCK_SIZE", "BLOCKSIZE"), "POSIXLY_CORRECT=1", "BLOCKSIZE=512")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("du -s %s, which every Size is checked against, so the gate needs du on the PATH: %v", path, err)
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		t.Fatalf("du -s %s printed nothing", path)
	}
	blocks, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		t.Fatalf("du -s %s printed %q", path, out)
	}
	return blocks * 512
}

func directoryMode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
}

// settled gives du for a path once two readings around measure agree, so a
// file system still placing a new file's blocks cannot make a right Size
// look wrong, or a wrong one look right.
func settled(t *testing.T, path string, measure func()) int64 {
	t.Helper()
	for range 5 {
		before := du(t, path)
		measure()
		if du(t, path) == before {
			return before
		}
	}
	t.Fatalf("du -s %s never gave the same answer twice", path)
	return 0
}

func listing(t *testing.T, dir string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// On Windows d.Info gives a directory's times as its parent's listing
		// last copied them, which can lag behind the directory itself.
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		line := fmt.Sprintf("%v %d %s", info.Mode(), info.Size(), info.ModTime().UTC())
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			line += " -> " + target
		case d.Type().IsRegular():
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			line += fmt.Sprintf(" %x", sha256.Sum256(data))
		}
		found[p] = line
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func differences(before, after map[string]string) []string {
	var out []string
	for p, was := range before {
		switch is, ok := after[p]; {
		case !ok:
			out = append(out, p+" is gone")
		case is != was:
			out = append(out, p+" was "+was+" and is "+is)
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			out = append(out, p+" is new")
		}
	}
	slices.Sort(out)
	return out
}

// sameDir reports whether path a and path b are the same file, however each
// is spelled, so a short name or a Link in a temporary directory's path
// cannot fail a comparison.
func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(x, y)
}

func command(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	env := []string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Fixture",
		"GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=Fixture",
		"GIT_COMMITTER_EMAIL=fixture@example.invalid",
	}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if strings.HasPrefix(key, "GIT_") {
			continue
		}
		env = append(env, v)
	}
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func (b binaries) commandEnv(t *testing.T) []string {
	t.Helper()
	configHome, cacheHome := b.userHomes(t)
	dataHome := b.data
	if dataHome == "" && !b.omitData {
		dataHome = t.TempDir()
	}
	if runtime.GOOS == "darwin" && b.data != "" && b.config == "" {
		configHome = dataHome
		cacheHome = dataHome
		ensureDarwinHome(t, dataHome)
	}
	home := b.home
	if home == "" {
		home = configHome
	}
	env := pointUserDirs(os.Environ(), configHome, cacheHome, dataHome, home)
	if b.omitData {
		env = without(env, "XDG_DATA_HOME")
	}
	if b.pwd != "" {
		env = append(without(env, "PWD"), "PWD="+b.pwd)
	}
	return env
}

// userHomes is the configuration directory and the cache directory for one
// run. An empty field is a fresh temporary directory, so a run never reads
// or writes the real per-user directories. On macOS both come from HOME, so
// a test that sets one gets the other under that same home.
func (b binaries) userHomes(t *testing.T) (configHome, cacheHome string) {
	t.Helper()
	configHome = b.config
	if configHome == "" {
		configHome = t.TempDir()
	}
	cacheHome = b.cache
	if cacheHome == "" {
		cacheHome = t.TempDir()
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		switch {
		case b.cache != "" && b.config == "":
			configHome = cacheHome
		default:
			cacheHome = configHome
		}
	}
	return configHome, cacheHome
}

func pointUserDirs(env []string, configHome, cacheHome, dataHome, home string) []string {
	env = append(without(env, "XDG_DATA_HOME"), "XDG_DATA_HOME="+dataHome)
	switch runtime.GOOS {
	case "windows":
		env = windowsConfigEnv(env, configHome)
		env = windowsCacheEnv(env, cacheHome)
		return append(without(env, "USERPROFILE"), "USERPROFILE="+home)
	case "darwin", "ios":
		return append(without(env, "HOME"), "HOME="+home)
	default:
		env = append(without(env, "XDG_CONFIG_HOME"), "XDG_CONFIG_HOME="+configHome)
		env = append(without(env, "XDG_CACHE_HOME"), "XDG_CACHE_HOME="+cacheHome)
		return append(without(env, "HOME"), "HOME="+home)
	}
}

// windowsCacheEnv points the cache directory at cache. LocalAppData is the
// name Windows sets. The comparison is case-sensitive, so leaving that name
// in place keeps the real local directory.
func windowsCacheEnv(env []string, cache string) []string {
	return append(without(env, "LOCALAPPDATA", "LocalAppData"), "LocalAppData="+cache)
}

// windowsConfigEnv points the configuration directory at home. APPDATA is
// the name Windows sets. The comparison is case-sensitive, so leaving
// that name in place keeps the real roaming directory.
func windowsConfigEnv(env []string, home string) []string {
	return append(without(env, "APPDATA", "AppData"), "AppData="+home)
}

func TestTheRealWindowsRoamingDirectoryIsDropped(t *testing.T) {
	home := filepath.Join(t.TempDir(), "config")
	got := windowsConfigEnv([]string{
		"APPDATA=C:\\Users\\real\\AppData\\Roaming",
		"AppData=C:\\Users\\real\\AppData\\Roaming",
		"PATH=x",
	}, home)
	var n int
	for _, v := range got {
		name, value, _ := strings.Cut(v, "=")
		if name != "APPDATA" && name != "AppData" {
			continue
		}
		n++
		if value != home {
			t.Errorf("%s=%s, want the temporary directory", name, value)
		}
	}
	if n != 1 {
		t.Errorf("%d configuration directories in %v, want one", n, got)
	}
}

func TestTheRealWindowsCacheDirectoryIsDropped(t *testing.T) {
	cache := filepath.Join(t.TempDir(), "cache")
	got := windowsCacheEnv([]string{
		"LOCALAPPDATA=C:\\AppData\\Local",
		"LocalAppData=C:\\AppData\\Local",
		"PATH=x",
	}, cache)
	var n int
	for _, v := range got {
		name, value, _ := strings.Cut(v, "=")
		if name != "LOCALAPPDATA" && name != "LocalAppData" {
			continue
		}
		n++
		if value != cache {
			t.Errorf("%s=%s, want the temporary directory", name, value)
		}
	}
	if n != 1 {
		t.Errorf("%d cache directories in %v, want one", n, got)
	}
}

func movesToTrash() bool {
	return runtime.GOOS == "linux" || runtime.GOOS == "darwin" || runtime.GOOS == "windows"
}

// ensureDarwinHome creates home when a Clean will use it as HOME. A path
// that already exists is left alone, including a file that blocks the trash
// and a Link the test pointed at a real directory.
func ensureDarwinHome(t *testing.T, home string) {
	t.Helper()
	_, err := os.Lstat(home)
	if err == nil {
		return
	}
	if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
}

func configurationFile(home string) string {
	dir := home
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		dir = filepath.Join(home, "Library", "Application Support")
	}
	return filepath.Join(dir, "sweep", "config.toml")
}

// planFile is the default Plan path when the cache directory is pointed at
// home. home is that cache directory, except on macOS, where it is HOME.
func planFile(home string) string {
	dir := home
	if runtime.GOOS == "darwin" || runtime.GOOS == "ios" {
		dir = filepath.Join(home, "Library", "Caches")
	}
	return filepath.Join(dir, "sweep", "plan.json")
}

func without(env []string, names ...string) []string {
	var kept []string
	for _, v := range env {
		name, _, _ := strings.Cut(v, "=")
		if !slices.Contains(names, name) {
			kept = append(kept, v)
		}
	}
	return kept
}

func TestCopiedLinkTargetRewritesIntoTheCopy(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()
	inside := filepath.Join(src, "outside", "stash-app")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(src, "projects", "linked-app", "through")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := copiedLinkTarget(src, dst, link, `\??\`+inside)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dst, "outside", "stash-app")
	if got != want {
		t.Errorf("copied target = %q, want %q", got, want)
	}
	rel, err := copiedLinkTarget(src, dst, link, filepath.Join("..", "..", "outside", "stash-app"))
	if err != nil {
		t.Fatal(err)
	}
	if rel != want {
		t.Errorf("relative copied target = %q, want %q", rel, want)
	}
}

func TestCopyFixtureRewritesALinkIntoTheCopy(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "fixture")
	inside := filepath.Join(src, "outside", "stash-app")
	if err := os.MkdirAll(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inside, "note.txt"), []byte("n\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(src, "through")
	if err := makeJunction(link, inside); err != nil {
		t.Fatal(err)
	}
	if err := copyFixture(src, dst); err != nil {
		t.Fatal(err)
	}
	got, err := os.Readlink(filepath.Join(dst, "through"))
	if err != nil {
		t.Fatal(err)
	}
	got = junctionDOS(got)
	if !filepath.IsAbs(got) {
		got = filepath.Join(dst, got)
	}
	want := filepath.Join(dst, "outside", "stash-app")
	if filepath.Clean(got) != want {
		t.Errorf("copied link target = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(got, "note.txt")); err != nil {
		t.Errorf("the copied link does not reach the copied tree: %v", err)
	}
}
