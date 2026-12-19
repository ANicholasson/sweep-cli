//go:build linux || darwin || windows

package trash

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
)

func TestRenameAsideRecordsTheAsideBeforeItCanBeLost(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	held, err := (Mover{}).RenameAside(dir, src)
	if err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || left[0].Path != src || left[0].Aside != held {
		t.Fatalf("records %+v, want %s and %s", left, src, held)
	}
	if _, err := os.Lstat(filepath.Join(dir, domain.RecordDir)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(held, domain.RecordDir) {
		t.Fatalf("the aside path is inside the record directory: %s", held)
	}

	if err := (Mover{}).MoveBack(dir, held, src); err != nil {
		t.Fatal(err)
	}
	left, err = Read([]string{dir})
	if err != nil || len(left) != 0 {
		t.Fatalf("record left after move back: %+v, %v", left, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, domain.RecordDir)); !os.IsNotExist(err) {
		t.Fatalf("the record directory is still there: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(src, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("moved back is %q, %v", got, err)
	}
}

func TestPutBackDoesNotReplaceAPathThatIsAlreadyThere(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(dir, src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := (Mover{}).PutBack(dir, readOne(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if result != clean.PutLeft {
		t.Fatalf("result %v, want the leftover to stay", result)
	}
	got, err := os.ReadFile(filepath.Join(src, "new.txt"))
	if err != nil || string(got) != "new\n" {
		t.Fatalf("the path that was already there is %q, %v", got, err)
	}
	got, err = os.ReadFile(filepath.Join(held, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the aside tree is %q, %v", got, err)
	}
	left, err := Read([]string{dir})
	if err != nil || len(left) != 1 {
		t.Fatalf("records %+v, %v", left, err)
	}
}

func TestPutBackOfARootMovesChildrenBack(t *testing.T) {
	dir := t.TempDir()
	cache := filepath.Join(dir, "cache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "other.txt"), []byte("other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(cache, cache)
	if err != nil {
		t.Fatal(err)
	}
	// A stop while children are moving leaves one name back in the Root.
	if err := os.Rename(filepath.Join(held, "keep.txt"), filepath.Join(cache, "keep.txt")); err != nil {
		t.Fatal(err)
	}

	result, err := (Mover{}).PutBack(cache, readOne(t, cache))
	if err != nil {
		t.Fatal(err)
	}
	if result != clean.PutRestored {
		t.Fatalf("result %v, want the children back", result)
	}
	for _, name := range []string{"keep.txt", "other.txt"} {
		if _, err := os.Lstat(filepath.Join(cache, name)); err != nil {
			t.Errorf("%s is not back in the Root: %v", name, err)
		}
	}
	if _, err := os.Lstat(held); !os.IsNotExist(err) {
		t.Fatalf("the aside directory is still there: %v", err)
	}
}

func TestARecordKeepsANewlineInsideAPath(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a\nb")
	aside := filepath.Join(root, "c\nd")
	if err := note(root, path, aside); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil || len(left) != 1 || left[0].Path != path || left[0].Aside != aside {
		t.Fatalf("records %+v, %v", left, err)
	}
}

func TestALinkRecordDirectoryIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	root := filepath.Join(dir, "root")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, domain.RecordDir)); err != nil {
		if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
			t.Skipf("this account may not make a symlink: %v", err)
		}
		t.Fatal(err)
	}
	src := filepath.Join(root, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := (Mover{}).RenameAside(root, src)
	if err == nil {
		t.Fatal("the record directory Link was followed")
	}
	entries, rerr := os.ReadDir(outside)
	if rerr != nil || len(entries) != 0 {
		t.Fatalf("the Link target holds %v, %v", entries, rerr)
	}
	if _, err := os.Lstat(src); err != nil {
		t.Fatal(err)
	}
}

func TestPutBackRefusesAPathOutsideTheRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "landed")
	_, err := (Mover{}).PutBack(root, domain.Leftover{Path: dest, Aside: outside})
	if err == nil {
		t.Fatal("a path outside the Root was restored")
	}
	if _, err := os.Lstat(filepath.Join(outside, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatalf("the outside tree was moved: %v", err)
	}
}

func TestPutBackClearsTheRecordWhereItWasFound(t *testing.T) {
	parent := t.TempDir()
	app := filepath.Join(parent, "app")
	src := filepath.Join(app, "node_modules")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(app, src)
	if err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{parent})
	if err != nil || len(left) != 1 || left[0].Dir != filepath.Join(app, domain.RecordDir) {
		t.Fatalf("records %+v, %v", left, err)
	}
	result, err := (Mover{}).PutBack(parent, left[0])
	if err != nil || result != clean.PutRestored {
		t.Fatalf("result %v, %v", result, err)
	}
	if _, err := os.Lstat(filepath.Join(src, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(held); !os.IsNotExist(err) {
		t.Fatalf("the aside name is still there: %v", err)
	}
	again, err := Read([]string{parent})
	if err != nil || len(again) != 0 {
		t.Fatalf("record left in the child: %+v, %v", again, err)
	}
}

func TestAStaleTempFileDoesNotBlockTheNextRecord(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, domain.RecordDir)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".tmp-1"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}

	held, err := (Mover{}).RenameAside(root, src)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, ".tmp-1"))
	if err != nil || string(got) != "partial" {
		t.Fatalf("the existing temp is %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(held, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil || len(left) != 1 || left[0].Path != src || left[0].Aside != held {
		t.Fatalf("records %+v, %v", left, err)
	}
}

func TestAStaleTempDoesNotBlockTheLastRecord(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, domain.RecordDir)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	dead := ".tmp-" + strconv.Itoa(deadPID(t)) + "-1"
	if err := os.WriteFile(filepath.Join(dir, dead), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".tmp-1"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(root, src)
	if err != nil {
		t.Fatal(err)
	}
	result, err := (Mover{}).PutBack(root, readOne(t, root))
	if err != nil || result != clean.PutRestored {
		t.Fatalf("result %v, %v", result, err)
	}
	if _, err := os.Lstat(filepath.Join(src, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(held); !os.IsNotExist(err) {
		t.Fatalf("the aside name is still there: %v", err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("the record directory is still there: %v", err)
	}
}

func TestALiveTempIsLeftWhenTheLastRecordGoes(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "node_modules")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, domain.RecordDir)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := ".tmp-" + strconv.Itoa(otherLivePID(t)) + "-1"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Mover{}).RenameAside(root, src); err != nil {
		t.Fatal(err)
	}
	result, err := (Mover{}).PutBack(root, readOne(t, root))
	if err != nil || result != clean.PutRestored {
		t.Fatalf("result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || string(got) != "partial" {
		t.Fatalf("the live temp is %q, %v", got, err)
	}
	again, err := Read([]string{root})
	if err != nil || len(again) != 0 {
		t.Fatalf("records %+v, %v", again, err)
	}
}

func deadPID(t *testing.T) int {
	t.Helper()
	for pid := 100000; pid < 101000; pid++ {
		if !processAlive(pid) {
			return pid
		}
	}
	t.Fatal("no dead pid")
	return 0
}

func otherLivePID(t *testing.T) int {
	t.Helper()
	self := os.Getpid()
	for _, pid := range []int{1, 4} {
		if pid != self && processAlive(pid) {
			return pid
		}
	}
	t.Fatal("no other live process")
	return 0
}

func TestANarrowerRootSeesTheRecordBesideTheCandidate(t *testing.T) {
	tree := t.TempDir()
	app := filepath.Join(tree, "app")
	src := filepath.Join(app, "node_modules")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	held, err := (Mover{}).RenameAside(tree, src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(tree, domain.RecordDir)); !os.IsNotExist(err) {
		t.Fatalf("the record was written in the broader Root: %v", err)
	}
	left, err := Read([]string{app})
	if err != nil || len(left) != 1 || left[0].Path != src || left[0].Aside != held {
		t.Fatalf("records %+v, %v", left, err)
	}
	if left[0].Dir != filepath.Join(app, domain.RecordDir) {
		t.Fatalf("record directory %s", left[0].Dir)
	}
}

func TestARecordNestedUnderAnAsideNameIsFound(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, ".parent.aside.1", "app", "node_modules")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(root, src)
	if err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil || len(left) != 1 || left[0].Path != src || left[0].Aside != held {
		t.Fatalf("records %+v, %v", left, err)
	}
	result, err := (Mover{}).PutBack(root, left[0])
	if err != nil || result != clean.PutRestored {
		t.Fatalf("result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(src, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the Candidate is %q, %v", got, err)
	}
}

func TestANestedRecordIsGoneAfterTheParentReturns(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "vendor")
	modules := filepath.Join(vendor, "app", "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Mover{}).RenameAside(root, modules); err != nil {
		t.Fatal(err)
	}
	if _, err := (Mover{}).RenameAside(root, vendor); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	var parent, nested domain.Leftover
	for _, item := range left {
		switch item.Path {
		case vendor:
			parent = item
		case modules:
			nested = item
		}
	}
	if parent.Path == "" || nested.Path == "" {
		t.Fatalf("records %+v", left)
	}
	result, err := (Mover{}).PutBack(root, parent)
	if err != nil || result != clean.PutRestored {
		t.Fatalf("parent result %v, %v", result, err)
	}
	result, err = (Mover{}).PutBack(root, nested)
	if err != nil || result != clean.PutRestored {
		t.Fatalf("nested result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(modules, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the nested tree is %q, %v", got, err)
	}
	again, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range again {
		if item.Path == modules {
			t.Fatalf("the record stayed after the Candidate was back: %+v", again)
		}
	}
}

func TestARecordUnderAnAsideNamedParentIsFound(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, ".cache.aside.1")
	src := filepath.Join(parent, "node_modules")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	held, err := (Mover{}).RenameAside(root, src)
	if err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil || len(left) != 1 || left[0].Path != src || left[0].Aside != held {
		t.Fatalf("records %+v, %v", left, err)
	}
	if left[0].Dir != filepath.Join(parent, domain.RecordDir) {
		t.Fatalf("record directory %s", left[0].Dir)
	}
}

func TestANestedLeftoverInsideAnAsideIsRestored(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "vendor")
	modules := filepath.Join(vendor, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Mover{}).RenameAside(root, modules); err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(root, vendor)
	if err != nil {
		t.Fatal(err)
	}

	left, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	var nested domain.Leftover
	found := false
	for _, item := range left {
		if item.Path == modules {
			nested = item
			found = true
		}
	}
	if !found {
		t.Fatalf("the nested record was not found: %+v", left)
	}
	result, err := (Mover{}).PutBack(root, nested)
	if err != nil || result != clean.PutRestored {
		t.Fatalf("result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(held, "node_modules", "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the nested tree is %q, %v", got, err)
	}
	if _, err := os.Lstat(held); err != nil {
		t.Fatalf("the parent aside is gone: %v", err)
	}
	again, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range again {
		if item.Path == modules {
			t.Fatalf("the nested record was dropped without a restore: %+v", again)
		}
	}
	var parent domain.Leftover
	for _, item := range again {
		if item.Path == vendor {
			parent = item
		}
	}
	result, err = (Mover{}).PutBack(root, parent)
	if err != nil || result != clean.PutRestored {
		t.Fatalf("parent result %v, %v", result, err)
	}
	got, err = os.ReadFile(filepath.Join(modules, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("after the parent is back the nested tree is %q, %v", got, err)
	}
}

func TestACarriedAsideStaysWhenTheOriginalPathWasRecreated(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "vendor")
	modules := filepath.Join(vendor, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nestedHeld, err := (Mover{}).RenameAside(root, modules)
	if err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(root, vendor)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "new.txt"), []byte("new\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	var nested domain.Leftover
	for _, item := range left {
		if item.Path == modules {
			nested = item
		}
	}
	if nested.Path == "" {
		t.Fatalf("the nested record was not found: %+v", left)
	}
	result, err := (Mover{}).PutBack(root, nested)
	if err != nil || result != clean.PutRestored {
		t.Fatalf("result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(held, "node_modules", "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the carried tree is %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(held, filepath.Base(nestedHeld))); !os.IsNotExist(err) {
		t.Fatalf("the carried aside is still beside the record: %v", err)
	}
	got, err = os.ReadFile(filepath.Join(modules, "new.txt"))
	if err != nil || string(got) != "new\n" {
		t.Fatalf("the recreated path is %q, %v", got, err)
	}
}

func TestARestoredNestedTreeIsNotCleared(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "vendor")
	modules := filepath.Join(vendor, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nestedHeld, err := (Mover{}).RenameAside(root, modules)
	if err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(root, vendor)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(held, filepath.Base(nestedHeld)), filepath.Join(held, "node_modules")); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	var parent, nested domain.Leftover
	for _, item := range left {
		switch item.Path {
		case vendor:
			parent = item
		case modules:
			nested = item
		}
	}
	if parent.Path == "" || nested.Path == "" {
		t.Fatalf("records %+v", left)
	}
	result, err := (Mover{}).PutBack(root, parent)
	if err != nil || result != clean.PutRestored {
		t.Fatalf("parent result %v, %v", result, err)
	}
	result, err = (Mover{}).PutBack(root, nested)
	if err != nil || result != clean.PutRestored {
		t.Fatalf("nested result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(modules, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the nested tree is %q, %v", got, err)
	}
}

func TestAnOwnRootRecordBeforeTheAsideIsNotRestored(t *testing.T) {
	top := t.TempDir()
	cache := filepath.Join(top, ".cache.aside.1")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aside := filepath.Join(cache, ".cache.aside.1.aside.1")
	if err := note(cache, cache, aside); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{top})
	if err != nil || len(left) != 1 || left[0].Path != cache {
		t.Fatalf("records %+v, %v", left, err)
	}
	result, err := (Mover{}).PutBack(top, left[0])
	if err != nil || result != clean.PutCleared {
		t.Fatalf("result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(cache, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the Root is %q, %v", got, err)
	}
	again, err := Read([]string{top})
	if err != nil || len(again) != 0 {
		t.Fatalf("the record stayed: %+v, %v", again, err)
	}
}

func TestAGoneNestedAsideClearsTheRecord(t *testing.T) {
	root := t.TempDir()
	vendor := filepath.Join(root, "vendor")
	modules := filepath.Join(vendor, "node_modules")
	if err := os.MkdirAll(modules, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(modules, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nestedHeld, err := (Mover{}).RenameAside(root, modules)
	if err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(root, vendor)
	if err != nil {
		t.Fatal(err)
	}
	carried := filepath.Join(held, filepath.Base(nestedHeld))
	if err := os.RemoveAll(carried); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	var nested domain.Leftover
	for _, item := range left {
		if item.Path == modules {
			nested = item
		}
	}
	if nested.Path == "" {
		t.Fatalf("the nested record was not found: %+v", left)
	}
	result, err := (Mover{}).PutBack(root, nested)
	if err != nil || result != clean.PutCleared {
		t.Fatalf("result %v, %v", result, err)
	}
	again, err := Read([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range again {
		if item.Path == modules {
			t.Fatalf("a gone aside left its record: %+v", again)
		}
	}
}

func TestARecordUnderAnAsideNamedParentClearsWhenTheAsideIsGone(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, ".cache.aside.1")
	src := filepath.Join(parent, "node_modules")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	held, err := (Mover{}).RenameAside(root, src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(held, src); err != nil {
		t.Fatal(err)
	}
	left := readOne(t, root)
	result, err := (Mover{}).PutBack(root, left)
	if err != nil || result != clean.PutCleared {
		t.Fatalf("result %v, %v", result, err)
	}
	again, err := Read([]string{root})
	if err != nil || len(again) != 0 {
		t.Fatalf("the record stayed: %+v, %v", again, err)
	}
	got, err := os.ReadFile(filepath.Join(src, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the Candidate is %q, %v", got, err)
	}
}

func TestARelocatedRootComesBackAsThatRoot(t *testing.T) {
	top := t.TempDir()
	cache := filepath.Join(top, "cache")
	if err := os.Mkdir(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Mover{}).RenameAside(cache, cache); err != nil {
		t.Fatal(err)
	}
	ancestor := filepath.Join(top, ".parent.aside.1")
	if err := os.Mkdir(ancestor, 0o755); err != nil {
		t.Fatal(err)
	}
	relocated := filepath.Join(ancestor, "cache")
	if err := os.Rename(cache, relocated); err != nil {
		t.Fatal(err)
	}
	left, err := Read([]string{relocated})
	if err != nil || len(left) != 1 || left[0].Path != cache {
		t.Fatalf("records %+v, %v", left, err)
	}
	result, err := (Mover{}).PutBack(top, left[0])
	if err != nil || result != clean.PutRestored {
		t.Fatalf("result %v, %v", result, err)
	}
	got, err := os.ReadFile(filepath.Join(relocated, "keep.txt"))
	if err != nil || string(got) != "keep\n" {
		t.Fatalf("the Root is %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(relocated, "cache")); !os.IsNotExist(err) {
		t.Fatalf("the Root was put back as a child of itself: %v", err)
	}
}

func TestRenameAsideWhenTheRootIsNotWritable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("only an account that is not root can be refused a directory by its mode")
	}
	root := t.TempDir()
	app := filepath.Join(root, "app")
	src := filepath.Join(app, "node_modules")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "keep.txt"), []byte("keep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(root, 0o755) })

	held, err := (Mover{}).RenameAside(root, src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(held, "keep.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(src); !os.IsNotExist(err) {
		t.Fatalf("node_modules stayed: %v", err)
	}
}

func TestADifferentAsideIsNotForgotten(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "node_modules")
	aside := filepath.Join(root, ".node_modules.aside.1")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := note(root, path, aside); err != nil {
		t.Fatal(err)
	}
	err := note(root, path, filepath.Join(root, ".node_modules.aside.2"))
	if err == nil {
		t.Fatal("a second record replaced the first")
	}
	left, rerr := Read([]string{root})
	if rerr != nil || len(left) != 1 || left[0].Aside != aside {
		t.Fatalf("records %+v, %v", left, rerr)
	}
}

func readOne(t *testing.T, root string) domain.Leftover {
	t.Helper()
	left, err := Read([]string{root})
	if err != nil || len(left) != 1 {
		t.Fatalf("records %+v, %v", left, err)
	}
	return left[0]
}
