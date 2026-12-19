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

func beginHistory(ctx context.Context, stderr io.Writer, directory, id, head string) *reviews.Store {
	root, _, err := capture.Locate(ctx, directory)
	var store *reviews.Store
	if err == nil {
		store, err = reviews.Open(root)
	}
	if err == nil {
		err = store.Begin(id, head, time.Now().UTC())
	}
	if err != nil {
		fmt.Fprintln(stderr, "diffuse review: history unavailable, result will not be saved:", err)
		return nil
	}
	return store
}

func finishHistory(store *reviews.Store, stderr io.Writer, id string, result engine.ReviewResult, pullRequestURL string) string {
	if store == nil {
		return ""
	}
	if err := store.Finish(id, result, pullRequestURL, time.Now().UTC()); err != nil {
		fmt.Fprintln(stderr, "diffuse review: cannot save result:", err)
		return ""
	}
	return id
}
