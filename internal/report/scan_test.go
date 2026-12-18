package report_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/report"
)

func TestTheTableWritesASizeInTheLargestUnitBelowIt(t *testing.T) {
	for size, want := range map[domain.Size]string{
		0:             "0 B",
		1023:          "1023 B",
		1024:          "1.0 KiB",
		86016:         "84.0 KiB",
		5 << 20:       "5.0 MiB",
		3<<30 + 1<<29: "3.5 GiB",
		2 << 40:       "2.0 TiB",
		2048 << 40:    "2048.0 TiB",
	} {
		var out strings.Builder
		result := scan.Result{Candidates: []domain.Candidate{{Path: "/p/node_modules", Size: size, Rule: domain.Rule{Kind: domain.Dependencies, Reason: "It comes back."}}}}
		if err := report.Scan(&out, result, report.Table); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "\n"+want+"  ") {
			t.Errorf("Size %d reads as\n%s\nwant %q", size, out.String(), want)
		}
	}
}

func TestBothFormatsNameWhatWasNotRead(t *testing.T) {
	result := scan.Result{
		Roots:      []domain.Root{"/p"},
		Unreadable: []scan.Unreadable{{Path: "/p/locked", Err: errors.New("permission denied")}},
	}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(table.String(), "/p/locked: permission denied") {
		t.Errorf("the table is\n%s\nwant /p/locked and why in it", table.String())
	}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Unreadable []struct{ Path, Error string }
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Unreadable) != 1 || got.Unreadable[0].Path != "/p/locked" || got.Unreadable[0].Error != "permission denied" {
		t.Errorf("unreadable = %+v, want /p/locked with its error", got.Unreadable)
	}
}

func TestBothFormatsNameALeftover(t *testing.T) {
	result := scan.Result{
		Roots:     []domain.Root{"/p"},
		Leftovers: []domain.Leftover{{Path: "/p/app/node_modules", Aside: "/p/app/.node_modules.aside.1"}},
	}
	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	text := table.String()
	if !strings.Contains(text, "Leftover, from a Clean that did not finish\n  /p/app/node_modules\n  aside /p/app/.node_modules.aside.1\n") {
		t.Errorf("the table is\n%s", text)
	}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Leftovers []struct{ Path, Aside string }
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Leftovers) != 1 || got.Leftovers[0].Path != "/p/app/node_modules" || got.Leftovers[0].Aside != "/p/app/.node_modules.aside.1" {
		t.Errorf("leftovers = %+v", got.Leftovers)
	}
}

func TestBothFormatsNamePathsGitCouldNotAnswer(t *testing.T) {
	result := scan.Result{Roots: []domain.Root{"/p"}, Unanswered: []string{"/p/app/node_modules"}}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	text := table.String()
	if !strings.Contains(text, "Git could not answer, so a path it might track is not a Candidate\n  /p/app/node_modules\n") {
		t.Errorf("the table is\n%s\nwant the path git could not answer about", text)
	}
	if !strings.Contains(text, "No Candidates.") {
		t.Errorf("the table is\n%s\nwant No Candidates.", text)
	}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Unanswered []struct{ Path, Error string }
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Unanswered) != 1 || got.Unanswered[0].Path != "/p/app/node_modules" || got.Unanswered[0].Error != "git could not answer" {
		t.Errorf("unanswered = %+v, want /p/app/node_modules", got.Unanswered)
	}
}

func TestTheTableGroupsCandidatesByProject(t *testing.T) {
	used := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rule := domain.Rule{Kind: domain.Dependencies, Reason: "It comes back."}
	build := domain.Rule{Kind: domain.BuildOutput, Reason: "A build makes it again."}
	result := scan.Result{Roots: []domain.Root{"/work"}, Candidates: []domain.Candidate{
		{Path: "/work/app/node_modules", Size: 2048, Project: "/work/app", LastUsed: used, Stale: true, Rule: rule},
		{Path: "/work/fresh/node_modules", Size: 1024, Project: "/work/fresh", LastUsed: used.Add(24 * time.Hour), Rule: rule},
		{Path: "/work/app/build", Size: 512, Project: "/work/app", LastUsed: used, Stale: true, Rule: build},
		{Path: "/work/loose", Size: 100, LastUsed: used, Stale: true, Rule: rule},
	}}

	var out strings.Builder
	if err := report.Scan(&out, result, report.Table); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	app := strings.Index(text, "\n/work/app\n")
	fresh := strings.Index(text, "\n/work/fresh\n")
	none := strings.Index(text, "\n(no Project)\n")
	if app < 0 || fresh < app || none < fresh {
		t.Fatalf("groups are out of order in\n%s", text)
	}
	if strings.Count(text, "\n/work/app\n") != 1 {
		t.Errorf("the Project /work/app is headed more than once in\n%s", text)
	}
	appRows := text[app:fresh]
	if !strings.Contains(appRows, "/work/app/node_modules") || !strings.Contains(appRows, "/work/app/build") || !strings.Contains(appRows, " stale ") {
		t.Errorf("the Stale Project's rows are\n%s", appRows)
	}
	freshRows := text[fresh:none]
	if strings.Contains(freshRows, " stale ") || !strings.Contains(freshRows, "2026-01-03 03:04:05Z") {
		t.Errorf("the fresh Project's rows are\n%s", freshRows)
	}
	if !strings.Contains(text[none:], "/work/loose") || !strings.Contains(text[none:], " stale ") {
		t.Errorf("the Candidate with no Project is\n%s", text[none:])
	}
}

func TestTheTablePutsWorktreesUnderOneHeading(t *testing.T) {
	used := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	worktree := domain.Rule{
		Kind:   domain.Worktree,
		Reason: "Nothing in it is uncommitted or untracked, and its commits are on a branch or a remote.",
		Where:  domain.LinkedWorktree{},
	}
	project := domain.Rule{Kind: domain.Dependencies, Reason: "It comes back.", Where: domain.InProject{Manifest: "package.json", Candidate: "node_modules"}}
	cache := domain.Rule{Kind: domain.Cache, Reason: "A later install fetches it.", Where: domain.InSharedCache{Linux: ".npm/_cacache"}}
	result := scan.Result{Candidates: []domain.Candidate{
		{Path: "/repos/one/kept", Size: 100, LastUsed: used, Rule: worktree},
		{Path: "/repos/app/node_modules", Size: 200, Project: "/repos/app", LastUsed: used, Rule: project},
		{Path: "/repos/two/kept", Size: 300, LastUsed: used, Rule: worktree},
		{Path: "/home/ada/.npm/_cacache", Size: 400, LastUsed: used, Rule: cache},
		{Path: "/repos/one/also", Size: 500, LastUsed: used, Rule: worktree},
	}}

	var out strings.Builder
	if err := report.Scan(&out, result, report.Table); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Count(text, "\n(no Project)\n") != 1 {
		t.Fatalf("(no Project) is not one heading in\n%s", text)
	}
	if strings.Count(text, "\n/repos/app\n") != 1 || strings.Count(text, "\nShared caches\n") != 1 {
		t.Fatalf("a Project or Shared caches is not one heading in\n%s", text)
	}
	none := strings.Index(text, "\n(no Project)\n")
	app := strings.Index(text, "\n/repos/app\n")
	shared := strings.Index(text, "\nShared caches\n")
	if none < 0 || app < none || shared < app {
		t.Fatalf("groups are out of order in\n%s", text)
	}
	section := text[none:app]
	for _, path := range []string{"/repos/one/kept", "/repos/two/kept", "/repos/one/also"} {
		if !strings.Contains(section, path) {
			t.Errorf("%s is not under (no Project)\n%s", path, section)
		}
	}
	if strings.Contains(section, "node_modules") || strings.Contains(section, "_cacache") {
		t.Errorf("another Candidate is under (no Project)\n%s", section)
	}
}

func TestJSONCarriesTheProjectLastUsedAndStale(t *testing.T) {
	used := time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("CET", 3600))
	result := scan.Result{Candidates: []domain.Candidate{{
		Path: "/p/node_modules", Size: 10, Ecosystem: "Node", Project: "/p",
		LastUsed: used, Stale: true,
		Rule: domain.Rule{Kind: domain.Dependencies, Reason: "It comes back."},
	}}}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Candidates []struct {
			Project  string
			LastUsed time.Time `json:"last_used"`
			Stale    bool
		}
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Candidates) != 1 || got.Candidates[0].Project != "/p" || !got.Candidates[0].Stale || !got.Candidates[0].LastUsed.Equal(used) {
		t.Errorf("candidates = %+v, want project /p, the same instant, and stale", got.Candidates)
	}
	if !strings.Contains(out.String(), `"last_used": "2026-01-02T02:04:05Z"`) {
		t.Errorf("last_used is not UTC in\n%s", out.String())
	}
}

func TestTheTableAndJSONSayWhenASizeIsHeldElsewhere(t *testing.T) {
	used := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rule := domain.Rule{Kind: domain.Dependencies, Reason: "It comes back."}
	result := scan.Result{Roots: []domain.Root{"/work"}, Candidates: []domain.Candidate{
		{Path: "/work/shared/node_modules", Size: 2048, Project: "/work/shared", LastUsed: used, Rule: rule, HeldElsewhere: true},
		{Path: "/work/inner/node_modules", Size: 1024, Project: "/work/inner", LastUsed: used, Rule: rule},
	}}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	text := table.String()
	const heading = "Held elsewhere, so this Size may be more than a Clean gets back\n"
	at := strings.Index(text, "\n"+heading)
	if at < 0 {
		t.Fatalf("the table is\n%s\nwant the held-elsewhere section", text)
	}
	section := text[at+1:]
	end := strings.Index(section, "\n\n")
	if end < 0 {
		end = len(section)
	}
	section = section[:end]
	if !strings.Contains(section, "\n  /work/shared/node_modules") || strings.Contains(section, "/work/inner/node_modules") {
		t.Errorf("the section is\n%s\nwant only the Candidate whose Size is held elsewhere", section)
	}
	if strings.Count(text, heading) != 1 {
		t.Errorf("the heading appears %d times in\n%s", strings.Count(text, heading), text)
	}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Candidates []struct {
			Path          string
			HeldElsewhere bool `json:"held_elsewhere"`
		}
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Candidates) != 2 || !got.Candidates[0].HeldElsewhere || got.Candidates[1].HeldElsewhere {
		t.Errorf("candidates = %+v, want held elsewhere only on /work/shared/node_modules", got.Candidates)
	}
}

func TestDockerDataIsOneLineAndNotACandidate(t *testing.T) {
	result := scan.Result{
		Roots: []domain.Root{"/work"},
		Candidates: []domain.Candidate{{
			Path: "/work/app/node_modules",
			Size: 2048,
			Rule: domain.Rule{Kind: domain.Dependencies, Reason: "An install puts it back."},
		}},
		DockerData: domain.Reported(1536),
	}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	got := table.String()
	const line = "Docker data  1.5 KiB  reported only\n"
	if !strings.Contains(got, "\n\n"+line) {
		t.Fatalf("table is\n%s\nwant %q on its own line", got, line)
	}
	if strings.Count(got, "reported only") != 1 || strings.Count(got, "Docker data") != 1 {
		t.Fatalf("table is\n%s\nwant Docker data marked once", got)
	}
	before, _, _ := strings.Cut(got, "\n\nDocker data")
	if strings.Contains(before, "Docker data") || !strings.Contains(before, "/work/app/node_modules") {
		t.Fatalf("the Candidate table is\n%s", before)
	}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Candidates []struct {
			Path   string
			Kind   string
			Reason string
		}
		DockerData struct {
			Size *int64
			Mark string
		}
	}
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Candidates) != 1 || doc.Candidates[0].Kind != "Dependencies" || doc.Candidates[0].Reason != "An install puts it back." {
		t.Errorf("candidates = %+v, want the node_modules only", doc.Candidates)
	}
	if doc.DockerData.Size == nil || *doc.DockerData.Size != 1536 || doc.DockerData.Mark != "reported only" {
		t.Errorf("dockerData = %+v, want size 1536 marked reported only", doc.DockerData)
	}
}

func TestDockerDataUnreadHasNoSizeAndTheScanStillReportsIt(t *testing.T) {
	result := scan.Result{DockerData: domain.Unread("docker is not running")}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(table.String(), "\n\nDocker data  docker is not running\n") {
		t.Fatalf("table is\n%s\nwant the unread line", table.String())
	}
	if strings.Contains(table.String(), "reported only") {
		t.Fatalf("table is\n%s\nwant no reported-only mark without a size", table.String())
	}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		DockerData struct {
			Size *int64
			Mark string
		}
	}
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.DockerData.Size != nil || doc.DockerData.Mark != "docker is not running" {
		t.Errorf("dockerData = %+v, want no size and the reason", doc.DockerData)
	}
}

func TestAZeroDockerDataSizeIsReported(t *testing.T) {
	result := scan.Result{DockerData: domain.Reported(0)}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(table.String(), "\n\nDocker data  0 B  reported only\n") {
		t.Fatalf("table is\n%s\nwant a zero size marked reported only", table.String())
	}

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		DockerData struct {
			Size *int64
			Mark string
		}
	}
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.DockerData.Size == nil || *doc.DockerData.Size != 0 || doc.DockerData.Mark != "reported only" {
		t.Errorf("dockerData = %+v, want size 0 marked reported only", doc.DockerData)
	}
}

func TestTheReportNamesTheConfigurationFile(t *testing.T) {
	result := scan.Result{Roots: []domain.Root{"/work"}, Configuration: "/config/sweep/config.toml"}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(table.String(), "Configuration\n  /config/sweep/config.toml\n") {
		t.Errorf("the table is\n%s\nwant the file that was read", table.String())
	}

	result.Configuration = ""
	table.Reset()
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(table.String(), "Configuration\n  none\n") {
		t.Errorf("the table is\n%s\nwant none when no file was read", table.String())
	}

	var out strings.Builder
	result.Configuration = "/config/sweep/config.toml"
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Configuration string
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Configuration != result.Configuration {
		t.Errorf("configuration = %q, want %s", got.Configuration, result.Configuration)
	}

	out.Reset()
	result.Configuration = ""
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"configuration": ""`) {
		t.Errorf("JSON is\n%s\nwant an empty configuration", out.String())
	}
}
