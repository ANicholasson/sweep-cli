package scan_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/sweeptest"
)

func TestWithheldByNamesTheIgnorePath(t *testing.T) {
	keepSpelling(t, sweeptest.Top)
	files := sweeptest.NewFiles(nil)
	top := sweeptest.Top
	candidate := top + "/app/node_modules"
	for _, tc := range []struct {
		name, path, ignore, want string
	}{
		{name: "is", path: candidate, ignore: candidate, want: candidate},
		{name: "beneath", path: candidate + "/pkg", ignore: candidate, want: candidate},
		{name: "holds", path: candidate, ignore: candidate + "/keep", want: candidate + "/keep"},
		{name: "unrelated", path: top + "/other/node_modules", ignore: candidate, want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := scan.WithheldBy(files, tc.path, []string{tc.ignore})
			if tc.want == "" {
				if ok {
					t.Fatalf("withheld by %s", got)
				}
				return
			}
			if !ok || got != tc.want {
				t.Fatalf("withheld by %q, %v, want %s", got, ok, tc.want)
			}
		})
	}
}

func TestWithheldByFollowsALinkWhenTheSpellingMisses(t *testing.T) {
	// The spelling does not match. The check follows the Link and still
	// reports the Ignore path as the Configuration wrote it.
	keepSpelling(t, sweeptest.Top)
	real := sweeptest.Top + "/real/node_modules"
	linked := sweeptest.Top + "/link/node_modules"
	files := linkForm{form: map[string]string{real: real, linked: real}}
	got, ok := scan.WithheldBy(files, real, []string{linked})
	if !ok || got != linked {
		t.Fatalf("withheld by %q, %v, want the Ignore spelling %s", got, ok, linked)
	}
}

func TestInsideIgnoreDoesNotMatchAPathThatOnlyHoldsOne(t *testing.T) {
	keepSpelling(t, sweeptest.Top)
	files := sweeptest.NewFiles(nil)
	where := sweeptest.Top + "/app/plan.json"
	ignore := sweeptest.Top + "/app/node_modules"
	if got, ok := scan.InsideIgnore(files, where, []string{ignore}); ok {
		t.Fatalf("inside %s", got)
	}
	if got, ok := scan.InsideIgnore(files, ignore+"/plan.json", []string{ignore}); !ok || got != ignore {
		t.Fatalf("inside %q, %v, want %s", got, ok, ignore)
	}
}

// linkForm follows the Links the test recorded.
type linkForm struct {
	form map[string]string
}

func (linkForm) List(string) ([]scan.Entry, error) { return nil, errors.New("unused") }
func (linkForm) Space(string) (scan.Space, error)  { return scan.Space{}, errors.New("unused") }
func (linkForm) Modified(string) (time.Time, error) {
	return time.Time{}, errors.New("unused")
}

// keepSpelling skips when Abs would rewrite the fake's POSIX paths. The
// built binary covers those paths with the operating system's own spelling.
func keepSpelling(t *testing.T, path string) {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil || abs != path {
		t.Skip("Abs rewrites this spelling, and the binary test covers it")
	}
}

func (l linkForm) EachLink(p string) (string, error) {
	if full, ok := l.form[p]; ok {
		return full, nil
	}
	return "", errors.New("missing")
}
