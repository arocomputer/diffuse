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

func beginHistory(ctx context.Context, stderr io.Writer, id, head string) *reviews.Store {
	root, _, err := capture.Locate(ctx, ".")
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
	fmt.Fprintln(stderr, "Review ID:", id)
	return store
}

func finishHistory(store *reviews.Store, stderr io.Writer, id string, result engine.ReviewResult) reviewView {
	if store == nil {
		return reviewView{}
	}
	if err := store.Finish(id, result, time.Now().UTC()); err != nil {
		fmt.Fprintln(stderr, "diffuse review: cannot save result:", err)
		return reviewView{}
	}
	view := reviewView{ID: id}
	if result.Log != "" {
		view.Log = store.LogPath(id)
	}
	return view
}
