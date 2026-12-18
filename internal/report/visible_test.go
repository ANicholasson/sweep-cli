package report_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
	"github.com/ANicholasson/sweep-cli/internal/domain/plan"
	"github.com/ANicholasson/sweep-cli/internal/domain/scan"
	"github.com/ANicholasson/sweep-cli/internal/report"
)

func TestAControlCharacterIsShownAndTheJSONKeepsThePath(t *testing.T) {
	const raw = "\x1b[2J"
	path := "/work/" + raw + "\r\n\t/node_modules"
	project := "/work/" + raw
	result := scan.Result{
		Configuration: project,
		Roots:         []domain.Root{domain.Root(project)},
		Candidates: []domain.Candidate{{
			Path:     path,
			Size:     1024,
			Project:  project,
			LastUsed: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
			Rule:     domain.Rule{Kind: domain.Dependencies, Reason: "It comes back."},
		}},
		Unreadable: []scan.Unreadable{{Path: project + "/locked", Err: errors.New("open " + raw)}},
		Unanswered: []string{project + "/skipped"},
	}

	var table strings.Builder
	if err := report.Scan(&table, result, report.Table); err != nil {
		t.Fatal(err)
	}
	assertShown(t, table.String())

	var out strings.Builder
	if err := report.Scan(&out, result, report.JSON); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), raw) || strings.Contains(out.String(), "\x1b") {
		t.Fatalf("JSON sent a control byte: %q", out.String())
	}
	var got struct {
		Configuration string
		Roots         []string
		Candidates    []struct{ Path, Project string }
		Unreadable    []struct{ Path, Error string }
		Unanswered    []struct{ Path string }
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatal(err)
	}
	if got.Configuration != project || len(got.Roots) != 1 || got.Roots[0] != project {
		t.Fatalf("JSON roots = %+v, configuration %q, want the real path", got.Roots, got.Configuration)
	}
	if len(got.Candidates) != 1 || got.Candidates[0].Path != path || got.Candidates[0].Project != project {
		t.Fatalf("JSON candidate = %+v, want the real path", got.Candidates)
	}
	if len(got.Unreadable) != 1 || got.Unreadable[0].Path != project+"/locked" || !strings.Contains(got.Unreadable[0].Error, raw) {
		t.Fatalf("JSON unreadable = %+v, want the real path and its error", got.Unreadable)
	}
	if len(got.Unanswered) != 1 || got.Unanswered[0].Path != project+"/skipped" {
		t.Fatalf("JSON unanswered = %+v, want the real path", got.Unanswered)
	}

	var dry strings.Builder
	choices := []plan.Choice{{Candidate: result.Candidates[0], Picked: true, Reason: "Stale"}}
	if err := report.DryRun(&dry, result, choices, project+"/plan.json"); err != nil {
		t.Fatal(err)
	}
	assertShown(t, dry.String())

	var cleaned strings.Builder
	if err := report.Clean(&cleaned, clean.Result{
		Trashed: []clean.Item{{Path: path, Size: 1024}},
		Skipped: []clean.Skip{{Item: clean.Item{Path: project + "/kept", Size: 1}, Rule: clean.Git}},
		Failed: []clean.Failure{{
			Item: clean.Item{Path: project + "/stuck", Size: 1},
			Err:  errors.New("open " + raw + "\nrefused"),
		}},
	}, ""); err != nil {
		t.Fatal(err)
	}
	assertShown(t, cleaned.String())
	if strings.Contains(cleaned.String(), "\nrefused") {
		t.Fatalf("the failure's newline reached the report:\n%s", cleaned.String())
	}
}

func assertShown(t *testing.T, text string) {
	t.Helper()
	for _, raw := range []string{"\x1b", "\r", "\t"} {
		if strings.Contains(text, raw) {
			t.Fatalf("the report sent %q:\n%s", raw, text)
		}
	}
	for _, want := range []string{`\x1b[2J`, `\r`, `\n`, `\t`} {
		if !strings.Contains(text, want) {
			t.Fatalf("the report is missing %s:\n%s", want, text)
		}
	}
}
