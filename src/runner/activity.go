package runner

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/arocomputer/diffuse/src/store/home"
)

// Activity is a best-effort local display snapshot. It never drives job decisions.
type Activity struct {
	Started, Updated, Resume time.Time
	Active                   *ReviewEvent
	Recent                   []ReviewEvent
	Hours                    map[int64]int
	Problems                 map[string]string
	ScanFailed               bool
}

// ReviewEvent describes an active job or a published result. Treat the PR title as untrusted.
type ReviewEvent struct {
	Repo, Title, Model, State string
	Number, Issues            int
	At                        time.Time
}

// ReadActivity accepts missing data from a new or older installation.
func ReadActivity(dir string) (Activity, error) {
	var a Activity
	data, err := home.ReadFile(filepath.Join(dir, "activity.json"), 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	if json.Unmarshal(data, &a) != nil {
		return Activity{}, errors.New("invalid activity snapshot")
	}
	return a, nil
}

func (w *runner) saveActivity() {
	w.activity.Updated = time.Now().UTC()
	if err := write(filepath.Join(w.dir, "activity.json"), w.activity); err != nil {
		w.log("Cannot save review activity")
	}
}

func (w *runner) published(state, model string, issues int) {
	a := &w.activity
	event := *a.Active
	event.State, event.Model, event.Issues, event.At = state, model, issues, time.Now().UTC()
	a.Recent = append([]ReviewEvent{event}, a.Recent[:min(2, len(a.Recent))]...)
	hour := event.At.Unix() / 3600
	if a.Hours == nil {
		a.Hours = map[int64]int{}
	}
	for h := range a.Hours {
		if h <= hour-24 || h > hour {
			delete(a.Hours, h)
		}
	}
	a.Hours[hour]++
}

// Unhealthy distinguishes an idle watcher missing polls from a long-running review.
func (a Activity) Unhealthy(now time.Time) bool {
	return a.ScanFailed || len(a.Problems) > 0 || a.Active == nil && !a.Updated.IsZero() && now.Sub(a.Updated) > 3*time.Minute
}
