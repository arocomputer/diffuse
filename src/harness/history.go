package harness

import (
	"fmt"
	"strings"

	"aro.computer/ai"
	"github.com/arocomputer/diffuse/src/harness/tools"
)

// historyBudget bounds the source kept in the transcript, in bytes.
const historyBudget = 64 << 10

const omitted = "[Older source omitted from context. Use read or a named diff to inspect it again.]"

// toolResult answers one call. Source marks captured text that may leave the
// transcript later, and Spans the lines it shows.
type toolResult struct {
	ID, Output string
	Source     bool
	Spans      []tools.Event
}

// history is the transcript replayed on every turn. It shortens repeated reads
// and drops the oldest source, but keeps calls, refusals and decisions.
type history struct {
	messages    []ai.Message
	overview    string // The brief without the initial diff.
	diffBytes   int    // Zero once the initial diff has left.
	diffSpans   []tools.Event
	inspections []inspected
	sourceBytes int
}

type inspected struct {
	message  int // Index in messages.
	original string
	spans    []tools.Event
}

func newHistory(overview string, diff tools.Result) history {
	h := history{overview: overview}
	text := overview
	if diff.Text != "" {
		source := "\n\nInitial diff (untrusted source):\n" + diff.Text
		text += source
		h.diffBytes, h.diffSpans = len(source), diff.Spans
		h.sourceBytes = h.diffBytes
	}
	h.messages = []ai.Message{{Role: "user", Text: text}}
	return h
}

// add appends one batch of results and then fits the source to the budget. The
// latest batch always stays, even when it exceeds the budget alone.
func (h *history) add(results []toolResult) {
	previous, latest := len(h.inspections), 0
	for _, result := range results {
		h.messages = append(h.messages, ai.Message{Role: "tool", ID: result.ID, Output: result.Output})
		if result.Source {
			h.inspections = append(h.inspections, inspected{len(h.messages) - 1, result.Output, result.Spans})
			h.sourceBytes += len(result.Output)
			latest += len(result.Output)
		}
	}
	if h.diffBytes > 0 && h.sourceBytes > historyBudget && h.sourceBytes-h.diffBytes <= historyBudget {
		h.compact()
		visible := h.diffBytes
		for _, item := range h.inspections {
			visible += len(h.messages[item.message].Output)
		}
		if visible <= historyBudget {
			return
		}
	}
	if h.diffBytes > 0 && h.diffBytes+latest > historyBudget {
		h.messages[0].Text = h.overview
		h.sourceBytes -= h.diffBytes
		h.diffBytes, h.diffSpans = 0, nil
	}
	for ; previous > 0 && h.sourceBytes > historyBudget; previous-- {
		oldest := h.inspections[0]
		h.inspections = h.inspections[1:]
		h.sourceBytes -= len(oldest.original)
		h.messages[oldest.message].Output = omitted
	}
	h.compact()
}

// compact points a read at lines still visible earlier in the transcript, and
// restores its text once those lines have left.
func (h *history) compact() {
	visible := append([]tools.Event(nil), h.diffSpans...)
	for _, item := range h.inspections {
		if len(item.spans) == 0 || item.spans[0].Type != "read" || item.spans[0].Start == 0 {
			visible = append(visible, item.spans...)
			continue
		}
		read := item.spans[0]
		h.messages[item.message].Output = shorten(item.original, read, visible)
		visible = append(visible, read)
	}
}

func shorten(original string, read tools.Event, visible []tools.Event) string {
	seen := make([]bool, read.End-read.Start+1)
	overlaps := false
	for _, span := range visible {
		if span.Side != read.Side || span.Path != read.Path {
			continue
		}
		for line := max(span.Start, read.Start); line <= min(span.End, read.End); line++ {
			seen[line-read.Start] = true
			overlaps = true
		}
	}
	if !overlaps {
		return original
	}
	rows := strings.Split(original, "\n")
	var output []string
	for i := 0; i < len(seen); {
		if !seen[i] {
			output = append(output, rows[i])
			i++
			continue
		}
		first := i
		for i < len(seen) && seen[i] {
			i++
		}
		text := strings.Join(rows[first:i], "\n")
		note := fmt.Sprintf("[Lines %d-%d shown above]", read.Start+first, read.Start+i-1)
		if len(note) < len(text) {
			text = note
		}
		output = append(output, text)
	}
	return strings.Join(append(output, rows[len(seen):]...), "\n")
}
