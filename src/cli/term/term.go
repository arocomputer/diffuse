// Package term is the terminal as the commands see it: a heading, check-marked steps,
// a download bar, quiet quoting of a vendor tool's own output and the arrow-key list
// (select.go). Color and live redraw are used only when the output is a terminal
// (golang.org/x/term reads its size), NO_COLOR is unset and TERM is not "dumb";
// anywhere else (a pipe, CI, a log file) the same information prints as plain, stable
// lines. It also holds what every command needs to know about the person at the
// terminal (Interactive, Input) and about text it did not write (Text). It imports
// nothing from this module.
package term

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"
)

// Interactive reports whether a person can answer prompts: stdin is a terminal, not a
// pipe, a file or /dev/null (a character device too, but nobody is behind it). Tests
// replace it.
var Interactive = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// Input is where prompts read answers; tests replace it.
var Input io.Reader = os.Stdin

const (
	indent = "  "
	reset  = "\x1b[0m"
	bold   = "\x1b[1m"
	dim    = "\x1b[2m"
	red    = "\x1b[31m"
	green  = "\x1b[32m"
	yellow = "\x1b[33m"
	blue   = "\x1b[34m"
	cyan   = "\x1b[36m"
)

// Term writes styled output to one stream.
type Term struct {
	out        io.Writer
	tty, color bool
}

// New detects the capabilities of out.
func New(out io.Writer) *Term {
	file, ok := out.(*os.File)
	tty := false
	if ok {
		if info, err := file.Stat(); err == nil {
			tty = info.Mode()&os.ModeCharDevice != 0
		}
	}
	plain := os.Getenv("TERM") == "dumb"
	return &Term{out: out, tty: tty && !plain, color: tty && !plain && os.Getenv("NO_COLOR") == ""}
}

// With builds a Term with fixed capabilities, for tests.
func With(out io.Writer, tty, color bool) *Term { return &Term{out: out, tty: tty, color: color} }

// Colored reports whether styles are drawn: a terminal with NO_COLOR unset.
func (t *Term) Colored() bool { return t.color }

// Width returns the column count to lay text out for: COLUMNS when it is set to a
// positive number, else the terminal's size, else 0 when neither is known.
func (t *Term) Width() int {
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 {
		return n
	}
	if file, ok := t.out.(*os.File); ok && t.tty {
		if w, _, err := term.GetSize(int(file.Fd())); err == nil && w > 0 {
			return w
		}
	}
	return 0
}

func (t *Term) style(code, text string) string {
	if !t.color {
		return text
	}
	return code + text + reset
}

// Bold, Dim, Code, Red, Yellow and Blue style a fragment; they return it unchanged
// without color.
func (t *Term) Bold(s string) string   { return t.style(bold, s) }
func (t *Term) Dim(s string) string    { return t.style(dim, s) }
func (t *Term) Code(s string) string   { return t.style(cyan, s) }
func (t *Term) Red(s string) string    { return t.style(red, s) }
func (t *Term) Yellow(s string) string { return t.style(yellow, s) }
func (t *Term) Blue(s string) string   { return t.style(blue, s) }

func (t *Term) mark(kind string) string {
	if t.tty {
		switch kind {
		case "ok":
			return t.style(green, "✔")
		case "fail":
			return t.style(red, "✖")
		case "warn":
			return t.style(yellow, "!")
		case "ask":
			return t.style(cyan, "❯")
		}
		return "•"
	}
	return map[string]string{"ok": "ok", "fail": "FAIL", "warn": "warn", "ask": ">"}[kind]
}

// Heading prints a bold title with space around it.
func (t *Term) Heading(title string) { fmt.Fprintf(t.out, "\n%s%s\n\n", indent, t.Bold(title)) }

// Say prints one indented line.
func (t *Term) Say(format string, args ...any) {
	fmt.Fprintf(t.out, "%s%s\n", indent, fmt.Sprintf(format, args...))
}

// Blank prints an empty line.
func (t *Term) Blank() { fmt.Fprintln(t.out) }

func (t *Term) step(kind, label, detail string) {
	line := fmt.Sprintf("%s%s %s", indent, t.mark(kind), label)
	if detail != "" {
		line += "  " + t.Dim(detail)
	}
	fmt.Fprintln(t.out, line)
}

// OK, Fail, Warn and Ask print a marked step with an optional quiet detail.
func (t *Term) OK(label, detail string)   { t.step("ok", label, detail) }
func (t *Term) Fail(label, detail string) { t.step("fail", label, detail) }
func (t *Term) Warn(label, detail string) { t.step("warn", label, detail) }
func (t *Term) Ask(label, detail string)  { t.step("ask", label, detail) }

// Prompt prints a question and leaves the cursor after it.
func (t *Term) Prompt(question string) {
	fmt.Fprintf(t.out, "%s%s %s ", indent, t.mark("ask"), question)
}

// Quote prints lines from another tool, indented and quiet, skipping blank ones.
func (t *Term) Quote(text string) {
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if strings.TrimSpace(line) != "" {
			fmt.Fprintf(t.out, "%s    %s\n", indent, t.Dim(line))
		}
	}
}

// Progress is a one-line download indicator that becomes a check-marked step.
type Progress struct {
	t             *Term
	active, final string
	last          time.Time
	started       bool
}

// Progress starts an indicator. active labels the bar ("Downloading X"); final labels
// the check-marked line that replaces it ("X").
func (t *Term) Progress(active, final string) *Progress {
	return &Progress{t: t, active: active, final: final}
}

// Update redraws the bar when attached to a terminal, at most ten times a second.
func (p *Progress) Update(done, total int64) {
	if !p.t.tty || total <= 0 {
		return
	}
	if now := time.Now(); now.Sub(p.last) < 100*time.Millisecond && done < total {
		return
	}
	p.last, p.started = time.Now(), true
	fraction := float64(done) / float64(total)
	if fraction > 1 {
		fraction = 1
	}
	const width = 24
	filled := int(fraction * width)
	bar := strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
	fmt.Fprintf(p.t.out, "\r\x1b[K%s↓ %s  %s  %3.0f%%  %s / %s", indent, p.active, p.t.style(cyan, bar), fraction*100, Megabytes(done), Megabytes(total))
}

// Done replaces the bar with a check-marked line carrying detail.
func (p *Progress) Done(detail string) {
	if p.started {
		fmt.Fprint(p.t.out, "\r\x1b[K")
	}
	p.t.OK(p.final, detail)
}

// Fail replaces the bar with a failed line.
func (p *Progress) Fail(detail string) {
	if p.started {
		fmt.Fprint(p.t.out, "\r\x1b[K")
	}
	p.t.Fail(p.final, detail)
}

// Megabytes formats a byte count for a step's detail and the download bar.
func Megabytes(n int64) string { return fmt.Sprintf("%d MB", (n+500_000)/1_000_000) }

// Text makes model and source data safe to print: control, format (bidi, zero-width),
// separator and invalid-UTF-8 content is escaped, a tab becomes four spaces, and a
// backslash is doubled so escapes stay unambiguous. Printable non-ASCII text is kept
// readable.
func Text(text string) string {
	var out strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&out, `\x%02x`, text[i])
		case r == '\\':
			out.WriteString(`\\`)
		case r == '\t':
			out.WriteString("    ")
		case unicode.IsPrint(r):
			out.WriteRune(r)
		default:
			quoted := strconv.QuoteRuneToASCII(r)
			out.WriteString(quoted[1 : len(quoted)-1])
		}
		i += size
	}
	return out.String()
}
