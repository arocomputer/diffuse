// Package term handles prompts, terminal styling and safe display of untrusted text.
// Pipes, logs and dumb terminals receive plain output.
package term

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

var Interactive = func() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

var Input io.Reader = os.Stdin

type Term struct {
	out                 io.Writer
	tty, color          bool
	accent, add, remove lipgloss.Style
}

func New(out io.Writer) *Term {
	file, ok := out.(*os.File)
	tty := ok && term.IsTerminal(int(file.Fd())) && os.Getenv("TERM") != "dumb"
	return With(out, tty, tty && os.Getenv("NO_COLOR") == "")
}

func With(out io.Writer, tty, color bool) *Term {
	t := &Term{out: out, tty: tty, color: color}
	if color {
		t.setPalette()
	}
	return t
}

func (t *Term) Colored() bool { return t.color }

// Interactive reports whether this output supports terminal layout.
func (t *Term) Interactive() bool { return t.tty }

// Width respects a narrower COLUMNS setting and returns zero if neither size is known.
func (t *Term) Width() int {
	width, _ := t.Size()
	return width
}

// Size returns the available display cells and rows, or zero when unknown.
func (t *Term) Size() (width, height int) {
	if file, ok := t.out.(*os.File); ok && t.tty {
		width, height, _ = term.GetSize(int(file.Fd()))
	}
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 && (width == 0 || n < width) {
		width = n
	}
	return width, height
}

// Header adds the product name to a screen title and stays silent in pipes.
func (t *Term) Header(title string) {
	if t.tty {
		t.Heading("Diffuse " + title)
	}
}

func (t *Term) Heading(title string) { fmt.Fprintf(t.out, "\n%s%s\n\n", indent, t.Bold(title)) }

func (t *Term) Say(format string, args ...any) {
	fmt.Fprintf(t.out, "%s%s\n", indent, fmt.Sprintf(format, args...))
}

func (t *Term) Blank() { fmt.Fprintln(t.out) }

func (t *Term) step(kind, label, detail string) {
	gap := " "
	if t.tty {
		gap = "  "
	}
	line := indent + t.mark(kind) + gap + label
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

// CallbackURL masks pasted input while the browser can still complete sign-in.
func CallbackURL(ctx context.Context, in *os.File, out io.Writer) (string, error) {
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return "", err
	}
	defer term.Restore(fd, state)
	return readCallback(ctx, in, out)
}

func readCallback(ctx context.Context, in *os.File, out io.Writer) (string, error) {
	const prompt = "Paste callback URL: "
	const limit = 8192
	defer fmt.Fprint(out, "\r\n")
	fmt.Fprint(out, prompt)
	var address []byte
	var chunk [512]byte
	for ctx.Err() == nil {
		if !waitReadable(int(in.Fd()), 100*time.Millisecond) {
			continue
		}
		n, err := in.Read(chunk[:])
		if err != nil {
			return "", ErrCancelled
		}
		end := bytes.IndexAny(chunk[:n], "\r\n")
		if end >= 0 {
			n = end
		}
		for _, key := range chunk[:n] {
			switch key {
			case 3, 4:
				return "", ErrCancelled
			case 8, 127:
				address = address[:max(0, len(address)-1)]
			case 21:
				address = address[:0]
			default:
				if key >= ' ' && len(address) <= limit {
					address = append(address, key)
				}
			}
		}
		fmt.Fprintf(out, "\r%s%-16s %d bytes   ", prompt, strings.Repeat("#", min(len(address), 16)), len(address))
		if end >= 0 {
			if len(address) > limit {
				return "", fmt.Errorf("callback URL too long")
			}
			return string(address), nil
		}
	}
	return "", ctx.Err()
}

func waitReadable(fd int, d time.Duration) bool {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	n, err := unix.Poll(fds, int(d.Milliseconds()))
	return err == nil && n > 0
}

// Age formats a recent event or elapsed interval for compact terminal lists.
func Age(d time.Duration) string {
	switch {
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
	case d >= time.Minute:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%ds", max(0, int(d.Seconds())))
	}
}
