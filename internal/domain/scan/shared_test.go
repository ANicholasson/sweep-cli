package scan_test

import (
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/sweeptest"
)

func cacheEcosystem(where domain.InSharedCache) domain.Ecosystem {
	return domain.Ecosystem{Name: "Node", Rules: []domain.Rule{{
		Kind:   domain.Cache,
		Reason: "npm downloads again whatever a later install needs.",
		Where:  where,
	}}}
}

func cacheWhere() domain.InSharedCache {
	return domain.InSharedCache{
		Linux:   ".npm/_cacache",
		MacOS:   ".npm/_cacache",
		Windows: "AppData/Local/npm-cache/_cacache",
	}
}

func cacheTreePath() string {
	if runtime.GOOS == "windows" {
		return "home/AppData/Local/npm-cache/_cacache/index-v5/a"
	}
	return "home/.npm/_cacache/index-v5/a"
}

func TestASharedCacheInsideHomeIsAddedAndTakenWhole(t *testing.T) {
	nested := "home/.npm/_cacache/pkg"
	if runtime.GOOS == "windows" {
		nested = "home/AppData/Local/npm-cache/_cacache/pkg"
	}
	files := sweeptest.NewFiles(sweeptest.Tree{
		cacheTreePath():                 sweeptest.File{Bytes: 32},
		nested + "/package.json":        sweeptest.File{Bytes: 1},
		nested + "/node_modules/a/x.js": sweeptest.File{Bytes: 1},
		"app/package.json":              sweeptest.File{Bytes: 1},
		"app/node_modules/a/x.js":       sweeptest.File{Bytes: 1},
	})
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/app"}, []domain.Ecosystem{cacheEcosystem(cacheWhere()), web}, scanNow, scan.Settings{
		StaleAfter:   domain.StaleAfter,
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})

	var cache, project string
	for _, c := range got.Candidates {
		switch c.Rule.Kind {
		case domain.Cache:
			cache = c.Path
			if c.Project != "" || c.Ecosystem != "Node" {
				t.Errorf("Shared cache = %+v, want no Project and Node", c)
			}
		case domain.Dependencies:
			project = c.Path
		default:
			t.Errorf("unexpected Candidate %s", c.Path)
		}
	}
	if project != sweeptest.Top+"/app/node_modules" {
		t.Errorf("project Candidate = %s, want app/node_modules", project)
	}
	want := sweeptest.Top + "/home/.npm/_cacache"
	if runtime.GOOS == "windows" {
		want = sweeptest.Top + "/home/AppData/Local/npm-cache/_cacache"
	}
	if cache != want {
		t.Errorf("Shared cache = %s, want %s", cache, want)
	}
	if len(got.Added) != 1 || string(got.Added[0]) != want {
		t.Errorf("added = %v, want %s", got.Added, want)
	}
	if len(got.Roots) != 2 || string(got.Roots[1]) != want {
		t.Errorf("roots = %v, want the caller's Root and then the Shared cache", got.Roots)
	}
}

func TestALocationOutsideHomeIsNotAdded(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"outside/cache/pack": sweeptest.File{Bytes: 8},
		"home/note":          sweeptest.File{Bytes: 1},
	})
	outside := cacheEcosystem(domain.InSharedCache{Linux: "../outside/cache", MacOS: "../outside/cache", Windows: "../outside/cache"})
	absolute := cacheEcosystem(domain.InSharedCache{Linux: "/outside/cache", MacOS: "/outside/cache", Windows: "/outside/cache"})
	for _, eco := range []domain.Ecosystem{outside, absolute} {
		got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/home"}, []domain.Ecosystem{eco}, scanNow, scan.Settings{
			Home:         sweeptest.Top + "/home",
			SharedCaches: true,
		})
		if len(got.Added) != 0 || len(got.Candidates) != 0 {
			t.Errorf("location %v added %v and found %+v, want nothing outside home", eco.Rules[0].Where, got.Added, got.Candidates)
		}
	}
}

func TestAPathTheAdapterNamesOutsideHomeIsNotAdded(t *testing.T) {
	// The binary cannot show this. A real listing of a directory names only
	// paths inside it. The fake names a directory that exists outside the
	// home, so the Scan's own check is what keeps it out. A missing path
	// would be left out by the measurement failing, which is not that check.
	files := sweeptest.NewFiles(sweeptest.Tree{
		"home/cache/pack":    sweeptest.File{Bytes: 8},
		"outside/cache/pack": sweeptest.File{Bytes: 8},
	})
	got := scan.Scan(redirect{files}, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top}, []domain.Ecosystem{
		cacheEcosystem(domain.InSharedCache{Linux: "cache", MacOS: "cache", Windows: "cache"}),
	}, scanNow, scan.Settings{Home: sweeptest.Top + "/home", SharedCaches: true})

	if len(got.Added) != 0 || len(got.Candidates) != 0 || len(got.Unreadable) != 0 {
		t.Errorf("added %v, candidates %+v, unreadable %v, want nothing and nothing unread", got.Added, got.Candidates, got.Unreadable)
	}
}

func TestSharedCachesOffLooksOnlyBeneathTheGivenRoots(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		cacheTreePath():      sweeptest.File{Bytes: 8},
		"app/package.json":   sweeptest.File{Bytes: 1},
		"app/node_modules/x": sweeptest.File{Bytes: 1},
	})
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/app"}, []domain.Ecosystem{cacheEcosystem(cacheWhere()), web}, scanNow, scan.Settings{
		StaleAfter: domain.StaleAfter,
		Home:       sweeptest.Top + "/home",
	})
	if len(got.Added) != 0 || len(got.Candidates) != 1 || got.Candidates[0].Path != sweeptest.Top+"/app/node_modules" {
		t.Errorf("added %v, candidates %+v, want only the Candidate beneath the given Root", got.Added, got.Candidates)
	}
}

func TestAMissingSharedCacheIsNotAdded(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{"home/note": sweeptest.File{Bytes: 1}})
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/home"}, []domain.Ecosystem{cacheEcosystem(cacheWhere())}, scanNow, scan.Settings{
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})
	if len(got.Added) != 0 || len(got.Candidates) != 0 || len(got.Unreadable) != 0 {
		t.Errorf("added %v, candidates %d, unreadable %v, want nothing and no error", got.Added, len(got.Candidates), got.Unreadable)
	}
}

type redirect struct{ scan.Files }

func (r redirect) List(dir string) ([]scan.Entry, error) {
	entries, err := r.Files.List(dir)
	if err != nil {
		return nil, err
	}
	if dir != sweeptest.Top+"/home" {
		return entries, nil
	}
	for i := range entries {
		if entries[i].Name == "cache" {
			entries[i].Path = sweeptest.Top + "/outside/cache"
		}
	}
	return entries, nil
}

func TestAnotherSpellingOfASharedCacheIsStillListed(t *testing.T) {
	rel := "home/.npm/_cacache"
	if runtime.GOOS == "windows" {
		rel = "home/AppData/Local/npm-cache/_cacache"
	}
	files := sweeptest.NewFiles(sweeptest.Tree{
		rel + "/a":          sweeptest.File{Bytes: 8},
		"via/" + rel + "/a": sweeptest.File{Bytes: 8},
	})
	// The directory reached through via is a different path and the same file.
	got := scan.Scan(aliasSpace{files, sweeptest.Top + "/via/" + rel, sweeptest.Top + "/" + rel}, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/via"}, []domain.Ecosystem{cacheEcosystem(cacheWhere())}, scanNow, scan.Settings{
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})
	want := sweeptest.Top + "/via/" + rel
	if len(got.Candidates) != 1 || got.Candidates[0].Path != want || got.Candidates[0].Rule.Kind != domain.Cache {
		t.Errorf("candidates = %+v, want %s once", got.Candidates, want)
	}
}

// aliasSpace reports from as the same file as to. The paths otherwise differ.
type aliasSpace struct {
	scan.Files
	from, to string
}

func (a aliasSpace) Space(p string) (scan.Space, error) {
	if p == a.from {
		p = a.to
	}
	return a.Files.Space(p)
}

func TestAnIgnoredUnreadableCacheParentIsNotReported(t *testing.T) {
	parent := "home/.npm"
	if runtime.GOOS == "windows" {
		parent = "home/AppData/Local/npm-cache"
	}
	files := sweeptest.NewFiles(sweeptest.Tree{
		cacheTreePath():      sweeptest.File{Bytes: 8},
		"app/package.json":   sweeptest.File{Bytes: 1},
		"app/node_modules/a": sweeptest.File{Bytes: 1},
	})
	files.Unreadable(parent, errors.New("permission denied"))
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/app"}, []domain.Ecosystem{cacheEcosystem(cacheWhere()), web}, scanNow, scan.Settings{
		StaleAfter:   domain.StaleAfter,
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
		Ignore:       []string{sweeptest.Top + "/" + parent},
	})
	if len(got.Unreadable) != 0 || len(got.Added) != 0 {
		t.Errorf("unreadable = %+v, added = %v, want neither", got.Unreadable, got.Added)
	}
	if len(got.Candidates) != 1 || got.Candidates[0].Path != sweeptest.Top+"/app/node_modules" {
		t.Errorf("candidates = %+v, want the Project Candidate only", got.Candidates)
	}
}

func TestASplitCacheListsEachEntryAndNotItself(t *testing.T) {
	old := scanNow.Add(-60 * 24 * time.Hour)
	fresh := scanNow.Add(-24 * time.Hour)
	files := sweeptest.NewFiles(sweeptest.Tree{
		"home/cache/blue/weight":                sweeptest.File{Bytes: 8, Modified: old},
		"home/cache/blue/pkg/package.json":      sweeptest.File{Bytes: 1, Modified: old},
		"home/cache/blue/pkg/node_modules/a.js": sweeptest.File{Bytes: 1, Modified: old},
		"home/cache/red/weight":                 sweeptest.File{Bytes: 8, Modified: fresh},
		"home/cache/note":                       sweeptest.File{Bytes: 8, Modified: old},
		"home/cache/note-again":                 sweeptest.HardLink{To: "home/cache/note"},
		"home/cache/out":                        sweeptest.Link{To: "outside/app"},
		"outside/app/package.json":              sweeptest.File{Bytes: 1},
		"outside/app/node_modules/a.js":         sweeptest.File{Bytes: 1},
		"app/package.json":                      sweeptest.File{Bytes: 1, Modified: fresh},
		"app/node_modules/a.js":                 sweeptest.File{Bytes: 1},
	})
	where := splitWhere()
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/app"}, []domain.Ecosystem{cacheEcosystem(where), web}, scanNow, scan.Settings{
		StaleAfter:   domain.StaleAfter,
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})

	cache := sweeptest.Top + "/home/cache"
	if len(got.Added) != 1 || string(got.Added[0]) != cache {
		t.Fatalf("added = %v, want %s", got.Added, cache)
	}
	want := []string{
		sweeptest.Top + "/app/node_modules",
		cache + "/blue",
		cache + "/note",
		cache + "/red",
	}
	if len(got.Candidates) != len(want) {
		t.Fatalf("candidates = %v, want %v", pathsOf(got.Candidates), want)
	}
	for i, c := range got.Candidates {
		if c.Path != want[i] {
			t.Errorf("candidate %d = %s, want %s", i, c.Path, want[i])
		}
	}
	blue, note, red := got.Candidates[1], got.Candidates[2], got.Candidates[3]
	if blue.Project != "" || blue.Ecosystem != "Node" || !blue.Rule.SharedCache() || blue.Rule.Kind != domain.Cache {
		t.Errorf("blue = %+v, want a Node Shared cache with no Project", blue)
	}
	if !blue.Stale || blue.LastUsed != old {
		t.Errorf("blue Last used = %s, Stale = %v, want %s and stale", blue.LastUsed, blue.Stale, old)
	}
	if red.Stale || red.LastUsed != fresh {
		t.Errorf("red Last used = %s, Stale = %v, want %s and not stale", red.LastUsed, red.Stale, fresh)
	}
	if note.Size != 512 || !note.HeldElsewhere {
		t.Errorf("note Size = %d, held = %v, want 512 and held elsewhere", note.Size, note.HeldElsewhere)
	}
	if blue.Size != 4096*3+512*3 || red.Size != 4096+512 {
		t.Errorf("blue Size = %d, red Size = %d", blue.Size, red.Size)
	}
	if len(got.Unreadable) != 0 || len(got.Unanswered) != 0 {
		t.Errorf("unreadable %v, unanswered %v, want neither", got.Unreadable, got.Unanswered)
	}
}

func TestATrackedOrIgnoredSplitEntryIsLeftOut(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"home/cache/kept/a":    sweeptest.File{Bytes: 8},
		"home/cache/tracked/a": sweeptest.File{Bytes: 8},
		"home/cache/skip/a":    sweeptest.File{Bytes: 8},
	})
	git := sweeptest.NewGit(sweeptest.Top, sweeptest.Work{
		Repo:    "home/cache",
		Files:   []string{"home/cache/kept/a", "home/cache/tracked/a", "home/cache/skip/a"},
		Tracked: []string{"home/cache/tracked/a"},
	})
	got := scan.Scan(files, git, sweeptest.Docker{}, nil, []domain.Ecosystem{cacheEcosystem(splitWhere())}, scanNow, scan.Settings{
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
		Ignore:       []string{sweeptest.Top + "/home/cache/skip"},
	})
	if len(got.Candidates) != 1 || got.Candidates[0].Path != sweeptest.Top+"/home/cache/kept" {
		t.Errorf("candidates = %v, want only kept", pathsOf(got.Candidates))
	}
	if len(got.Unreadable) != 0 {
		t.Errorf("unreadable = %v, want none", got.Unreadable)
	}
}

func TestAnUnreadableSplitEntryIsReportedAndTheOthersStay(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"home/cache/blue/a": sweeptest.File{Bytes: 8},
		"home/cache/red/a":  sweeptest.File{Bytes: 8},
	})
	files.Unreadable("home/cache/blue", errors.New("permission denied"))
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, nil, []domain.Ecosystem{cacheEcosystem(splitWhere())}, scanNow, scan.Settings{
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})
	if len(got.Candidates) != 1 || got.Candidates[0].Path != sweeptest.Top+"/home/cache/red" {
		t.Errorf("candidates = %v, want red", pathsOf(got.Candidates))
	}
	if len(got.Unreadable) != 1 || got.Unreadable[0].Path != sweeptest.Top+"/home/cache/blue" {
		t.Errorf("unreadable = %+v, want blue", got.Unreadable)
	}
}

func TestAnEmptySplitCacheAddsTheRootAndNoCandidate(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{"home/cache": sweeptest.Dir{}})
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, nil, []domain.Ecosystem{cacheEcosystem(splitWhere())}, scanNow, scan.Settings{
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})
	want := sweeptest.Top + "/home/cache"
	if len(got.Added) != 1 || string(got.Added[0]) != want || len(got.Candidates) != 0 || len(got.Unreadable) != 0 {
		t.Errorf("added %v, candidates %v, unreadable %v, want the Root and nothing else", got.Added, pathsOf(got.Candidates), got.Unreadable)
	}
}

func TestGitThatCannotAnswerLeavesASplitEntryOut(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{"home/cache/blue/a": sweeptest.File{Bytes: 8}})
	git := sweeptest.NewGit(sweeptest.Top, sweeptest.Work{Broken: true})
	got := scan.Scan(files, git, sweeptest.Docker{}, nil, []domain.Ecosystem{cacheEcosystem(splitWhere())}, scanNow, scan.Settings{
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})
	if len(got.Candidates) != 0 || len(got.Unanswered) != 1 || got.Unanswered[0] != sweeptest.Top+"/home/cache/blue" {
		t.Errorf("candidates %v, unanswered %v, want blue unanswered and not a Candidate", pathsOf(got.Candidates), got.Unanswered)
	}
}

func TestAPrefixKeepsOnlyMatchingDirectories(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"home/cache/models--fake--one/a":   sweeptest.File{Bytes: 8},
		"home/cache/datasets--fake--set/a": sweeptest.File{Bytes: 8},
		"home/cache/.locks/a":              sweeptest.File{Bytes: 8},
		"home/cache/version.txt":           sweeptest.File{Bytes: 4},
		"home/cache/models--note":          sweeptest.File{Bytes: 4},
	})
	where := splitWhere()
	where.Prefix = "models--"
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, nil, []domain.Ecosystem{cacheEcosystem(where)}, scanNow, scan.Settings{
		Home:         sweeptest.Top + "/home",
		SharedCaches: true,
	})
	want := sweeptest.Top + "/home/cache/models--fake--one"
	if len(got.Candidates) != 1 || got.Candidates[0].Path != want {
		t.Fatalf("candidates = %v, want %s", pathsOf(got.Candidates), want)
	}
}

func splitWhere() domain.InSharedCache {
	return domain.InSharedCache{Linux: "cache", MacOS: "cache", Windows: "cache", Split: true}
}

func pathsOf(candidates []domain.Candidate) []string {
	out := make([]string, len(candidates))
	for i, c := range candidates {
		out[i] = c.Path
	}
	return out
}

func TestAnUnreadableStepOnTheWayIsReportedAndNotAdded(t *testing.T) {
	files := sweeptest.NewFiles(sweeptest.Tree{
		"home/locked/cache/pack": sweeptest.File{Bytes: 1},
		"app/note":               sweeptest.File{Bytes: 1},
	})
	files.Unreadable("home/locked", errors.New("permission denied"))
	got := scan.Scan(files, sweeptest.Git{}, sweeptest.Docker{}, []domain.Root{sweeptest.Top + "/app"}, []domain.Ecosystem{
		cacheEcosystem(domain.InSharedCache{Linux: "locked/cache", MacOS: "locked/cache", Windows: "locked/cache"}),
	}, scanNow, scan.Settings{Home: sweeptest.Top + "/home", SharedCaches: true})
	if len(got.Added) != 0 || len(got.Candidates) != 0 {
		t.Errorf("added %v, candidates %+v, want nothing", got.Added, got.Candidates)
	}
	if len(got.Unreadable) != 1 || got.Unreadable[0].Path != sweeptest.Top+"/home/locked" {
		t.Errorf("unreadable = %+v, want the locked directory", got.Unreadable)
	}
}
