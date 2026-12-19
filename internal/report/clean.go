package report

import (
	"bytes"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/ANicholasson/sweep-cli/internal/domain"
	"github.com/ANicholasson/sweep-cli/internal/domain/clean"
	"github.com/ANicholasson/sweep-cli/internal/visible"
)

// Clean writes what a Clean did. A Trash lists each moved Candidate under
// "Moved to trash" and says that space was moved to the trash, never
// reclaimed. A Delete lists each removed Candidate under "Deleted" and
// says that space was reclaimed. Each Skip is under "Skipped" with the
// Safety rule that kept it, and each Candidate that could not be moved
// or deleted is under "Failed". A control character in a path or an
// error is written as a visible escape.
func Clean(w io.Writer, result clean.Result) error {
	var out bytes.Buffer
	title, items, line := "Moved to trash", result.Trashed, "Moved to trash: %s\n"
	if result.How == clean.ToDelete {
		title, items, line = "Deleted", result.Deleted, "Reclaimed: %s\n"
	}
	writeItems(&out, title, items, func(item clean.Item) string {
		return visible.Text(item.Path)
	})
	writeSkipped(&out, result.Skipped)
	writeFailed(&out, result.Failed)
	writeLeftoverMoves(&out, "Put back", result.Restored)
	writeLeftoverMoves(&out, "Leftover", result.Left)
	writeNotReached(&out, result.NotReached)
	fmt.Fprintf(&out, line, amount(items))
	fmt.Fprintf(&out, "Skipped %s\n", amount(sizesOfSkips(result.Skipped)))
	fmt.Fprintf(&out, "Failed %s\n", amount(sizesOfFails(result.Failed)))
	_, err := w.Write(out.Bytes())
	return err
}

func writeItems(out *bytes.Buffer, title string, items []clean.Item, path func(clean.Item) string) {
	fmt.Fprintf(out, "%s\n", title)
	if len(items) == 0 {
		out.WriteString("Nothing.\n\n")
		return
	}
	columns := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(columns, "SIZE\tPATH")
	for _, item := range items {
		_, _ = fmt.Fprintf(columns, "%s\t%s\n", human(item.Size), path(item))
	}
	_ = columns.Flush()
	out.WriteString("\n")
}

func writeSkipped(out *bytes.Buffer, skips []clean.Skip) {
	out.WriteString("Skipped\n")
	if len(skips) == 0 {
		out.WriteString("Nothing.\n\n")
		return
	}
	columns := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(columns, "RULE\tSIZE\tPATH")
	for _, skip := range skips {
		_, _ = fmt.Fprintf(columns, "%s\t%s\t%s\n", skip.Rule, human(skip.Size), visible.Text(skip.Path))
	}
	_ = columns.Flush()
	out.WriteString("\n")
}

func writeLeftoverMoves(out *bytes.Buffer, title string, items []domain.Leftover) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(out, "%s\n", title)
	columns := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(columns, "PATH\tASIDE")
	for _, item := range items {
		_, _ = fmt.Fprintf(columns, "%s\t%s\n", visible.Text(item.Path), visible.Text(item.Aside))
	}
	_ = columns.Flush()
	out.WriteString("\n")
}

func writeNotReached(out *bytes.Buffer, items []clean.Item) {
	if len(items) == 0 {
		return
	}
	out.WriteString("Not reached\n")
	columns := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(columns, "SIZE\tPATH")
	for _, item := range items {
		_, _ = fmt.Fprintf(columns, "%s\t%s\n", human(item.Size), visible.Text(item.Path))
	}
	_ = columns.Flush()
	out.WriteString("\n")
}

func writeFailed(out *bytes.Buffer, fails []clean.Failure) {
	out.WriteString("Failed\n")
	if len(fails) == 0 {
		out.WriteString("Nothing.\n\n")
		return
	}
	columns := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(columns, "SIZE\tPATH\tERROR")
	for _, fail := range fails {
		_, _ = fmt.Fprintf(columns, "%s\t%s\t%s\n", human(fail.Size), visible.Text(fail.Path), oneLine(fail.Err))
	}
	_ = columns.Flush()
	out.WriteString("\n")
}

func oneLine(err error) string {
	if err == nil {
		return ""
	}
	return visible.Text(err.Error())
}

func amount(items []clean.Item) string {
	if len(items) == 0 {
		return "nothing"
	}
	var sum domain.Size
	for _, item := range items {
		sum += item.Size
	}
	return counted(len(items), "Candidate", "Candidates") + ", " + human(sum)
}

func sizesOfSkips(skips []clean.Skip) []clean.Item {
	out := make([]clean.Item, len(skips))
	for i, skip := range skips {
		out[i] = skip.Item
	}
	return out
}

func sizesOfFails(fails []clean.Failure) []clean.Item {
	out := make([]clean.Item, len(fails))
	for i, fail := range fails {
		out[i] = fail.Item
	}
	return out
}
