package git

import (
	"bytes"
	"crypto/sha1"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/safety"
)

// TestReadsLeaveTheIndexUnchanged runs every git read the adapter makes,
// with the adapter's flags and environment, and compares the repository
// index before and after. The stand-in records each invocation and then
// runs git, so the bytes are git's and a copy would arrive as GIT_INDEX_FILE.
func TestReadsLeaveTheIndexUnchanged(t *testing.T) {
	log := filepath.Join(t.TempDir(), "reads.log")
	bin := gitStandIn(t, log)
	driveReads(t, bin)
	got := readTails(t, log)
	if diff := readDiff(got, adapterReads()); diff != "" {
		t.Fatalf("the reads the adapter makes:\n%s", diff)
	}

	t.Run("a tracked file whose time changed", func(t *testing.T) {
		dir, index := setupTimeChanged(t)
		assertTimeChanged(t, dir, index)
		leaveIndex(t, bin, dir, index, got, func(args []string, stdout []byte) {
			if slices.Equal(args, []string{"diff-files", "--numstat"}) && len(bytes.TrimSpace(stdout)) != 0 {
				t.Fatalf("diff-files reports a content change:\n%s", stdout)
			}
		})
	})

	t.Run("a same-size edit in the same second", func(t *testing.T) {
		dir, index := setupRacy(t)
		assertRacy(t, dir, index)
		leaveIndex(t, bin, dir, index, got, func(args []string, stdout []byte) {
			if slices.Equal(args, []string{"diff-files", "--numstat"}) && !bytes.Contains(stdout, []byte("src.txt")) {
				t.Fatalf("diff-files does not report the edit:\n%s", stdout)
			}
		})
	})

	t.Run("an index with a conflict", func(t *testing.T) {
		dir, index := setupConflict(t)
		assertConflict(t, index)
		leaveIndex(t, bin, dir, index, got, func(args []string, stdout []byte) {
			if slices.Equal(args, []string{"diff-files", "--numstat"}) && !bytes.Contains(stdout, []byte("src.txt")) {
				t.Fatalf("diff-files does not report the conflict:\n%s", stdout)
			}
		})
	})

	if diff := readDiff(readTails(t, log), adapterReads()); diff != "" {
		t.Fatalf("a read ran that the adapter does not make:\n%s", diff)
	}
}

// adapterReads is every git read the adapter makes. driveReads has to
// reach each of them, and the byte comparison runs each of them.
func adapterReads() [][]string {
	return [][]string{
		{"ls-files", "-z", "--", ":(literal)src.txt"},
		{"ls-files", "-z"},
		{"--git-dir", "<git-dir>", "ls-files", "-z", "--full-name"},
		{"rev-parse", "--path-format=absolute", "--git-path", "index"},
		{"rev-parse", "--show-toplevel"},
		{"rev-parse", "--path-format=absolute", "--show-toplevel"},
		{"rev-parse", "--path-format=absolute", "--git-dir"},
		{"rev-parse", "--path-format=absolute", "--git-common-dir"},
		{"diff-index", "--cached", "--quiet", "HEAD"},
		{"config", "--name-only", "--get-regexp", `^filter\.`},
		{"diff-files", "--numstat"},
		{"-c", "filter.indent.required=false", "-c", "filter.indent.process=", "-c", "filter.indent.clean=", "diff-files", "--numstat"},
		{"ls-files", "-z", "--others", "--exclude-standard"},
		{"ls-files", "-v", "-z"},
		{"symbolic-ref", "-q", "HEAD"},
		{"for-each-ref", "--format=%(objectname)", "--contains", "HEAD", "refs/heads", "refs/remotes"},
	}
}

func driveReads(t *testing.T, bin string) {
	t.Helper()
	repo, kept := oneWorktree(t)
	local := Local{Bin: bin}
	if local.State(filepath.Join(repo, "src.txt")) != safety.Tracked {
		t.Fatal("src.txt is not tracked")
	}
	if local.State(repo) != safety.Tracked {
		t.Fatal("the repository is not tracked")
	}
	untracked := filepath.Join(repo, "scratch")
	if err := os.Mkdir(untracked, 0o755); err != nil {
		t.Fatal(err)
	}
	if local.State(untracked) != safety.Untracked {
		t.Fatal("an untracked directory is not untracked")
	}
	if !local.Reclaimable(kept) {
		t.Fatal("kept is not reclaimable")
	}
	git(t, repo, "worktree", "add", "-q", "--detach", "detached", "HEAD")
	if !local.Reclaimable(filepath.Join(repo, "detached")) {
		t.Fatal("a detached worktree whose commit is on a branch is not reclaimable")
	}

	filtered, keptFilter := oneWorktree(t)
	git(t, filtered, "config", "filter.indent.clean", "cat")
	if !local.Reclaimable(keptFilter) {
		t.Fatal("a worktree with a filter is not reclaimable")
	}
}

func leaveIndex(t *testing.T, bin, dir, index string, reads [][]string, check func([]string, []byte)) {
	t.Helper()
	original, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(index)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range reads {
		if err := os.WriteFile(index, original, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(index, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
		stdout, stderr, code, err := (Local{Bin: bin}).run(dir, args...)
		got, rerr := os.ReadFile(index)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if !bytes.Equal(original, got) {
			t.Errorf("%s rewrote the index (exit %d, err %v)\nstderr %s", strings.Join(args, " "), code, err, stderr)
		}
		if check != nil {
			check(args, stdout)
		}
	}
}

func setupTimeChanged(t *testing.T) (string, string) {
	t.Helper()
	dir := commitOne(t)
	past := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "src.txt"), past, past); err != nil {
		t.Fatal(err)
	}
	return dir, filepath.Join(dir, ".git", "index")
}

func setupRacy(t *testing.T) (string, string) {
	t.Helper()
	dir := commitOne(t)
	src := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(src, []byte("SRC\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mtime, ctime := fileTimes(t, src)
	index := filepath.Join(dir, ".git", "index")
	if err := matchCachedStat(index, "src.txt", mtime, ctime); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(index, mtime, mtime); err != nil {
		t.Fatal(err)
	}
	return dir, index
}

func setupConflict(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "src.txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("base\n")
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "--", "src.txt")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "checkout", "-q", "-b", "side")
	write("side\n")
	git(t, dir, "add", "--", "src.txt")
	git(t, dir, "commit", "-q", "-m", "side")
	git(t, dir, "checkout", "-q", "main")
	write("main\n")
	git(t, dir, "add", "--", "src.txt")
	git(t, dir, "commit", "-q", "-m", "main")
	cmd := exec.Command("git", "-C", dir, "merge", "--no-commit", "side")
	cmd.Env = append([]string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_NAME=Fixture",
		"GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=Fixture",
		"GIT_COMMITTER_EMAIL=fixture@example.invalid",
	}, withoutGit(os.Environ())...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("the merge did not conflict:\n%s", out)
	}
	return dir, filepath.Join(dir, ".git", "index")
}

func commitOne(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "src.txt"), []byte("src\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "--", "src.txt")
	git(t, dir, "commit", "-q", "-m", "base")
	return dir
}

func assertTimeChanged(t *testing.T, dir, index string) {
	t.Helper()
	src := filepath.Join(dir, "src.txt")
	mtime, _ := fileTimes(t, src)
	entry, ok := namedEntry(t, index, "src.txt")
	if !ok {
		t.Fatal("the index has no src.txt")
	}
	if entry.mtime.Equal(mtime) {
		t.Fatal("the file's time matches the index")
	}
	body, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(entry.oid, blobID(body)) {
		t.Fatal("the file content does not match the index")
	}
}

func assertRacy(t *testing.T, dir, index string) {
	t.Helper()
	src := filepath.Join(dir, "src.txt")
	mtime, _ := fileTimes(t, src)
	entry, ok := namedEntry(t, index, "src.txt")
	if !ok {
		t.Fatal("the index has no src.txt")
	}
	if !entry.mtime.Equal(mtime) {
		t.Fatal("the cached stat does not match the file")
	}
	info, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if info.ModTime().Unix() != mtime.Unix() {
		t.Fatal("the index was not written in the same second as the file")
	}
	body, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(entry.oid, blobID(body)) {
		t.Fatal("the file content matches the index, so the edit is not there")
	}
}

func assertConflict(t *testing.T, index string) {
	t.Helper()
	entries := mustEntries(t, index)
	for _, e := range entries {
		if e.name == "src.txt" && e.stage != 0 {
			return
		}
	}
	t.Fatal("the index has no conflict for src.txt")
}

type indexEntry struct {
	off   int
	mtime time.Time
	oid   []byte
	stage int
	name  string
}

func namedEntry(t *testing.T, index, name string) (indexEntry, bool) {
	t.Helper()
	for _, e := range mustEntries(t, index) {
		if e.name == name && e.stage == 0 {
			return e, true
		}
	}
	return indexEntry{}, false
}

func mustEntries(t *testing.T, index string) []indexEntry {
	t.Helper()
	data, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := indexEntries(data)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func indexEntries(data []byte) ([]indexEntry, error) {
	if len(data) < 12 || string(data[:4]) != "DIRC" {
		return nil, os.ErrInvalid
	}
	version := binary.BigEndian.Uint32(data[4:8])
	if version != 2 && version != 3 {
		return nil, os.ErrInvalid
	}
	n := binary.BigEndian.Uint32(data[8:12])
	off := 12
	var out []indexEntry
	for range n {
		if off+62 > len(data) {
			return nil, os.ErrInvalid
		}
		flags := binary.BigEndian.Uint16(data[off+60 : off+62])
		nameAt := off + 62
		if flags&0x4000 != 0 {
			nameAt += 2
		}
		namelen := int(flags & 0x0fff)
		if nameAt+namelen > len(data) {
			return nil, os.ErrInvalid
		}
		sec := int64(binary.BigEndian.Uint32(data[off+8 : off+12]))
		nsec := int64(binary.BigEndian.Uint32(data[off+12 : off+16]))
		out = append(out, indexEntry{
			off:   off,
			mtime: time.Unix(sec, nsec),
			oid:   append([]byte(nil), data[off+40:off+60]...),
			stage: int((flags & 0x3000) >> 12),
			name:  string(data[nameAt : nameAt+namelen]),
		})
		raw := (nameAt - off) + namelen + 1
		off += raw + (8-raw%8)%8
	}
	return out, nil
}

// matchCachedStat records the file's times in the index entry and leaves
// the blob id alone, so the stat matches and the content does not.
func matchCachedStat(index, name string, mtime, ctime time.Time) error {
	data, err := os.ReadFile(index)
	if err != nil {
		return err
	}
	entries, err := indexEntries(data)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.name != name {
			continue
		}
		putTime(data[e.off:], ctime)
		putTime(data[e.off+8:], mtime)
		sum := sha1.Sum(data[:len(data)-20])
		copy(data[len(data)-20:], sum[:])
		return os.WriteFile(index, data, 0o644)
	}
	return os.ErrNotExist
}

func putTime(b []byte, when time.Time) {
	binary.BigEndian.PutUint32(b, uint32(when.Unix()))
	nsec := when.Nanosecond()
	if nsec < 0 {
		nsec = 0
	}
	binary.BigEndian.PutUint32(b[4:], uint32(nsec))
}

func blobID(content []byte) []byte {
	sum := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(content))), content...))
	return sum[:]
}

type invocation struct {
	Args          []string `json:"args"`
	OptionalLocks string   `json:"optionalLocks"`
	IndexFile     string   `json:"indexFile"`
}

func readTails(t *testing.T, log string) [][]string {
	t.Helper()
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	var got [][]string
	seen := map[string]bool{}
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var inv invocation
		if err := json.Unmarshal(line, &inv); err != nil {
			t.Fatal(err)
		}
		if inv.OptionalLocks != "0" || inv.IndexFile != "" {
			t.Fatalf("read %q has optional locks %q and index file %q", inv.Args, inv.OptionalLocks, inv.IndexFile)
		}
		if !slices.Contains(inv.Args, "--no-optional-locks") {
			t.Fatalf("read %q does not pass --no-optional-locks", inv.Args)
		}
		tail := afterDir(inv.Args)
		if tail == nil {
			t.Fatalf("read %q has no -C directory", inv.Args)
		}
		tail = canonGitDir(tail)
		key := strings.Join(tail, "\x00")
		if seen[key] {
			continue
		}
		seen[key] = true
		got = append(got, tail)
	}
	if len(got) == 0 {
		t.Fatal("the adapter made no git read")
	}
	return got
}

// canonGitDir replaces the path after --git-dir. That path is the
// repository under test, and it is not part of the read.
func canonGitDir(args []string) []string {
	out := append([]string{}, args...)
	for i := 0; i+1 < len(out); i++ {
		if out[i] == "--git-dir" {
			out[i+1] = "<git-dir>"
		}
	}
	return out
}

func afterDir(args []string) []string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "-C" {
			return append([]string{}, args[i+2:]...)
		}
	}
	return nil
}

func readDiff(got, want [][]string) string {
	have := map[string][]string{}
	for _, args := range got {
		have[strings.Join(args, " ")] = args
	}
	need := map[string][]string{}
	for _, args := range want {
		need[strings.Join(args, " ")] = args
	}
	var lines []string
	for key := range need {
		if _, ok := have[key]; !ok {
			lines = append(lines, "missing "+key)
		}
	}
	for key := range have {
		if _, ok := need[key]; !ok {
			lines = append(lines, "extra "+key)
		}
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

func gitStandIn(t *testing.T, log string) string {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module gitstandin\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(standInSource(log, real)), 0o644); err != nil {
		t.Fatal(err)
	}
	name := "git"
	if runtime.GOOS == "windows" {
		name = "git.exe"
	}
	out := filepath.Join(dir, name)
	cmd := exec.Command("go", "build", "-o", out, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	if built, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the git stand-in: %v\n%s", err, built)
	}
	return out
}

func standInSource(log, real string) string {
	return `package main

import (
	"encoding/json"
	"os"
	"os/exec"
)

func main() {
	f, err := os.OpenFile(` + strconv.Quote(log) + `, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(2)
	}
	rec := struct {
		Args          []string ` + "`json:\"args\"`" + `
		OptionalLocks string   ` + "`json:\"optionalLocks\"`" + `
		IndexFile     string   ` + "`json:\"indexFile\"`" + `
	}{os.Args[1:], os.Getenv("GIT_OPTIONAL_LOCKS"), os.Getenv("GIT_INDEX_FILE")}
	b, err := json.Marshal(rec)
	if err != nil {
		os.Exit(2)
	}
	if _, err = f.Write(append(b, '\n')); err != nil {
		os.Exit(2)
	}
	if err = f.Close(); err != nil {
		os.Exit(2)
	}
	cmd := exec.Command(` + strconv.Quote(real) + `, os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	err = cmd.Run()
	if err == nil {
		os.Exit(0)
	}
	if e, ok := err.(*exec.ExitError); ok {
		if e.ExitCode() < 0 {
			os.Exit(1)
		}
		os.Exit(e.ExitCode())
	}
	os.Exit(1)
}
`
}
