package review

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/store/reviews"
)

// history is the repository's review store as seen by one `review` run. Saving is
// best effort: a history failure is reported but never blocks or fails a review.
type history struct {
	store  *reviews.Store
	stderr io.Writer
	active bool
}

func openHistory(ctx context.Context, stderr io.Writer) *history {
	h := &history{stderr: stderr}
	root, _, err := capture.Locate(ctx, ".")
	if err == nil {
		h.store, err = reviews.Open(root)
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: history unavailable, result will not be saved:", err)
		h.store = nil
	}
	return h
}

func (h *history) begin(id, head string) bool {
	if h.store == nil {
		return false
	}
	if err := h.store.Begin(id, head, time.Now().UTC()); err != nil {
		fmt.Fprintln(h.stderr, "diffuse review: cannot save history:", err)
		return false
	}
	h.active = true
	return true
}

func (h *history) finish(id string, result engine.ReviewResult) {
	if h.active && h.store != nil {
		if err := h.store.Finish(id, result, time.Now().UTC()); err != nil {
			fmt.Fprintln(h.stderr, "diffuse review: cannot save result:", err)
			h.active = false
		}
	}
}

// recording reports whether this run's result is being saved.
func (h *history) recording() bool { return h.active }

// logPath is where the run's reviewer output was saved, or "" when nothing was.
func (h *history) logPath(id string, result engine.ReviewResult) string {
	if !h.active || result.Log == "" {
		return ""
	}
	return h.store.LogPath(id)
}
