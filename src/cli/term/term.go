// Package term handles prompts, terminal styling and safe display of untrusted text.
// Pipes, logs and dumb terminals receive plain output.
package term

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/term"
)

var Interactive = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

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

type Term struct {
	out        io.Writer
	tty, color bool
}

func New(out io.Writer) *Term {
	file, ok := out.(*os.File)
	tty := ok && term.IsTerminal(int(file.Fd())) && os.Getenv("TERM") != "dumb"
	return With(out, tty, tty && os.Getenv("NO_COLOR") == "")
}

func With(out io.Writer, tty, color bool) *Term { return &Term{out: out, tty: tty, color: color} }

func (t *Term) Colored() bool { return t.color }

// Width prefers a positive COLUMNS value and returns zero if the terminal size is unknown.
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

func (t *Term) Heading(title string) { fmt.Fprintf(t.out, "\n%s%s\n\n", indent, t.Bold(title)) }

func (t *Term) Say(format string, args ...any) {
	fmt.Fprintf(t.out, "%s%s\n", indent, fmt.Sprintf(format, args...))
}

func (t *Term) Blank() { fmt.Fprintln(t.out) }

func (t *Term) step(kind, label, detail string) {
	line := fmt.Sprintf("%s%s %s", indent, t.mark(kind), label)
	if detail != "" {
		line += "  " + t.Dim(detail)
	}
	fmt.Fprintln(t.out, line)
}

func (t *Term) OK(label, detail string)   { t.step("ok", label, detail) }
func (t *Term) Fail(label, detail string) { t.step("fail", label, detail) }
func (t *Term) Warn(label, detail string) { t.step("warn", label, detail) }

// Prompt prints a question and leaves the cursor after it.
func (t *Term) Prompt(question string) {
	fmt.Fprintf(t.out, "%s%s %s ", indent, t.mark("ask"), question)
}

// Text escapes control characters, invalid UTF-8 and backslashes in untrusted terminal output.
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

// Password disables echo before showing the prompt and restores terminal
// settings on Enter, Ctrl-C or EOF.
func Password(in *os.File, out io.Writer, prompt string) (string, error) {
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer term.Restore(fd, state)
	rw := struct {
		io.Reader
		io.Writer
	}{in, out}
	return term.NewTerminal(rw, "").ReadPassword(prompt)
}
