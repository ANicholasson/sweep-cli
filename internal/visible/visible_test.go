package visible_test

import (
	"strings"
	"testing"

	"github.com/ANicholasson/sweep-cli/internal/visible"
)

func TestTextLeavesAnOrdinaryPath(t *testing.T) {
	for _, s := range []string{"", "/work/app", `C:\work\app`, "Ａ甲", "nested/node_modules"} {
		if got := visible.Text(s); got != s {
			t.Errorf("Text(%q) = %q, want it unchanged", s, got)
		}
	}
}

func TestTextShowsAControlCharacter(t *testing.T) {
	const clear = "\x1b[2J"
	got := visible.Text("proj/" + clear)
	if strings.Contains(got, "\x1b") {
		t.Fatalf("Text sent the control byte: %q", got)
	}
	if got != `proj/\x1b[2J` {
		t.Fatalf("Text = %q, want the clear sequence as text", got)
	}
	if again := visible.Text(got); again != got {
		t.Fatalf("Text twice = %q, want %q", again, got)
	}
}

func TestTextShowsTheControlsThatRewriteALine(t *testing.T) {
	got := visible.Text("a\nb\r\tc\x7f\u009b\x9b")
	want := `a\nb\r\tc\x7f\u009b\x9b`
	if got != want {
		t.Fatalf("Text = %q, want %q", got, want)
	}
	for _, raw := range []string{"\n", "\r", "\t", "\x7f", "\u009b", "\x9b"} {
		if strings.Contains(got, raw) {
			t.Fatalf("Text = %q, still holds %q", got, raw)
		}
	}
}
