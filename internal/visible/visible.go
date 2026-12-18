// Package visible prints a control character as text. A path can hold
// one, and a terminal would act on it: move the cursor, clear the screen
// or change colours. Text shows the character instead, so a person can
// read the path. The JSON a script reads does not use Text. It keeps the
// real path, escaped as JSON requires.
package visible

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Text returns s with each control character written as a visible escape.
// A string that holds none is returned unchanged. A backslash is left as
// it is, so a Windows path is not rewritten. A byte that is not valid
// UTF-8 is written as \xHH, because a terminal can still act on it.
func Text(s string) string {
	if !needsEscape(s) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&b, `\x%02x`, s[i])
			i++
			continue
		}
		if unicode.IsControl(r) {
			writeControl(&b, r)
			i += size
			continue
		}
		b.WriteRune(r)
		i += size
	}
	return b.String()
}

func needsEscape(s string) bool {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || unicode.IsControl(r) {
			return true
		}
		i += size
	}
	return false
}

func writeControl(b *strings.Builder, r rune) {
	switch r {
	case '\a':
		b.WriteString(`\a`)
	case '\b':
		b.WriteString(`\b`)
	case '\f':
		b.WriteString(`\f`)
	case '\n':
		b.WriteString(`\n`)
	case '\r':
		b.WriteString(`\r`)
	case '\t':
		b.WriteString(`\t`)
	case '\v':
		b.WriteString(`\v`)
	default:
		if r < 0x80 {
			fmt.Fprintf(b, `\x%02x`, r)
			return
		}
		fmt.Fprintf(b, `\u%04x`, r)
	}
}
