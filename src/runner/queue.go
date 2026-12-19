package runner

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/publish/github"
	"github.com/arocomputer/diffuse/src/store/home"
)

type job struct {
	Head, Base, Branch string
	Published          bool
	Attempts           int
	Retry              time.Time
	Pending            *engine.ReviewResult `json:",omitempty"`
}

func write(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return home.WriteFile(name, b)
}

func loadJob(path string, p github.Pull) (job, error) {
	var j job
	data, err := home.ReadFile(path, 64<<20)
	if err == nil {
		if err := json.Unmarshal(data, &j); err != nil {
			return job{}, errors.New("invalid job state")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return job{}, err
	}
	if j.Head != p.Head.SHA || j.Branch != p.Base.Ref || (!j.Published && j.Base != p.Base.SHA) {
		j = job{Head: p.Head.SHA, Base: p.Base.SHA, Branch: p.Base.Ref}
	}
	return j, nil
}

type runner struct {
	review Review
	dir    string
	key    ed25519.PrivateKey
	log    func(string, ...any)
}

func (r repo) current(ctx context.Context, token string, p github.Pull) error {
	var now github.Pull
	_, _, err := get(ctx, token, fmt.Sprintf("/repos/%s/pulls/%d", r.Name, p.Number), "", &now)
	if err != nil {
		return err
	}
	if !now.Eligible(r.ID) || now.Number != p.Number || now.Head.SHA != p.Head.SHA || now.Base.SHA != p.Base.SHA || now.Base.Ref != p.Base.Ref {
		return errChanged
	}
	return nil
}

const maxAttempts = 3

var errIncomplete = errors.New("incomplete review")
var errChanged = errors.New("pull request changed")

func (w runner) process(ctx context.Context, r repo, p github.Pull, token, path string, j *job) error {
	if err := r.current(ctx, token, p); err != nil {
		return err
	}
	target, err := r.grant(ctx, w.key)
	if err != nil {
		return err
	}
	defer func() {
		if err := revoke(target.Token); err != nil {
			w.log("%v", err)
		}
	}()
	target.Number = p.Number
	target.HeadSHA = p.Head.SHA
	target.BaseSHA = p.Base.SHA
	target.BaseRef = p.Base.Ref
	target.Title = p.Title
	target.HeadRef = p.Head.Ref
	if j.Pending == nil {
		w.log("%s#%d  Reviewing %.8s", r.Name, p.Number, j.Head)
		dir := filepath.Join(w.dir, "git", fmt.Sprint(r.ID))
		work, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-work.Done():
					return
				case <-ticker.C:
					if errors.Is(r.current(work, token, p), errChanged) {
						cancel()
						return
					}
				}
			}
		}()
		fetching, finish := context.WithTimeout(work, 5*time.Minute)
		err = fetch(fetching, dir, token, r.Name, j.Base, j.Head)
		finish()
		if err != nil {
			return err
		}
		if err := r.current(work, token, p); err != nil {
			return err
		}
		result, err := w.review(work, dir, j.Base, target)
		if work.Err() != nil {
			return errChanged
		}
		if err != nil {
			j.Attempts++
			return err
		}
		if result.Report.Outcome == report.Failed || result.Report.Outcome == report.Cancelled {
			j.Attempts++
			if j.Attempts < maxAttempts {
				return errIncomplete
			}
		}
		if result.Report.Identity.HeadSHA != j.Head {
			return errors.New("review identity mismatch")
		}
		j.Pending = &result
		if err := write(path, j); err != nil {
			return err
		}
	}
	if err := r.current(ctx, token, p); err != nil {
		return err
	}
	publish, finish := context.WithTimeout(ctx, 2*time.Minute)
	defer finish()
	published, err := github.Publish(publish, target, *j.Pending)
	if err != nil {
		return err
	}
	if !published.CheckRun {
		return errors.New("GitHub did not accept the review check")
	}
	outcome := j.Pending.Report.Outcome
	j.Pending = nil
	j.Published = true
	if outcome == report.Failed || outcome == report.Cancelled {
		return errIncomplete
	}
	w.log("%s#%d  Published %.8s (%s)", r.Name, p.Number, j.Head, outcome)
	return nil
}

func (w runner) visit(ctx context.Context, r repo, p github.Pull, token string, manual bool) error {
	path := filepath.Join(w.dir, "jobs", fmt.Sprintf("%d-%d.json", r.ID, p.Number))
	j, err := loadJob(path, p)
	if err != nil {
		return err
	}
	if manual && j.Attempts >= maxAttempts && j.Pending == nil {
		j = job{Head: p.Head.SHA, Base: p.Base.SHA, Branch: p.Base.Ref}
	}
	if j.Published || !manual && (time.Now().Before(j.Retry) || j.Pending == nil && j.Attempts >= maxAttempts) {
		return nil
	}
	err = w.process(ctx, r, p, token, path, &j)
	if ctx.Err() != nil || errors.Is(err, errChanged) {
		return ctx.Err()
	}
	if err != nil {
		j.Retry = time.Now().Add(5 * time.Minute)
		if j.Pending == nil && j.Attempts >= maxAttempts {
			w.log("%s#%d  Review failed three times. Retry with diffuse start --once.", r.Name, p.Number)
		}
	}
	return errors.Join(err, write(path, j))
}

func (w runner) sweep(ctx context.Context, repos []repo, cache map[int64][]page, once bool) error {
	token, err := credential(ctx)
	if err != nil {
		w.log("%v", err)
		return err
	}
	var last error
	var limit limited
	for _, r := range repos {
		if ctx.Err() != nil {
			return nil
		}
		pages, err := r.scan(ctx, token, cache[r.ID])
		if err != nil {
			if errors.As(err, &limit) {
				return limit
			}
			w.log("%s  %v", r.Name, err)
			last = err
			continue
		}
		cache[r.ID] = pages
		for _, page := range pages {
			for _, p := range page.pulls {
				if ctx.Err() != nil {
					return nil
				}
				if !p.Eligible(r.ID) || (!once && time.Since(p.UpdatedAt) < 15*time.Second) {
					continue
				}
				if err := w.visit(ctx, r, p, token, once); err != nil {
					if errors.As(err, &limit) {
						return limit
					}
					w.log("%s#%d  %v", r.Name, p.Number, err)
					last = err
				}
			}
		}
	}
	return last
}

func (w runner) loop(ctx context.Context, repos []repo, once bool) error {
	cache := make(map[int64][]page)
	for {
		err := w.sweep(ctx, repos, cache, once)
		if once {
			return err
		}
		delay := time.Minute
		var limit limited
		if errors.As(err, &limit) {
			delay = max(delay, time.Until(limit.until))
			w.log("%v", limit)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(delay):
		}
	}
}

// Review evaluates one pinned pull request. Publication belongs to the runner.
type Review func(context.Context, string, string, github.Target) (engine.ReviewResult, error)

// Run processes configured repositories serially until cancellation or a single sweep.
// The caller holds the machine lock for the duration.
func Run(ctx context.Context, dir string, once bool, review Review, log func(string, ...any)) error {
	m, err := load(dir)
	if err != nil {
		return err
	}
	if len(m.Repos) == 0 {
		return errors.New("run diffuse setup first")
	}
	w := runner{dir: dir, key: ed25519.NewKeyFromSeed(m.Seed), log: log, review: review}
	for _, r := range m.Repos {
		log("Watching %s", r.Name)
	}
	defer log("Stopped")
	return w.loop(ctx, m.Repos, once)
}
