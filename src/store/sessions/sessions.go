// Package reviews stores private review records and tool logs by repository.
package sessions

import (
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/engine"
	"github.com/arocomputer/diffuse/src/engine/capture"
	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/home"
)

// State is a run's lifecycle position. Interrupted is derived, never stored: it is
// a running record whose process no longer exists.
type State string

const (
	Running     State = "running"
	Completed   State = "completed"
	Partial     State = "partial"
	Failed      State = "failed"
	Cancelled   State = "cancelled"
	Interrupted State = "interrupted"
)

var (
	ErrNotFound = errors.New("no matching review")
	// ErrAmbiguous reports an ID prefix that matches several records.
	ErrAmbiguous = errors.New("review ID prefix is ambiguous")
)

const minPrefix = 4
const maxRecordBytes = 4 << 20

var idPattern = regexp.MustCompile(`^[a-f0-9]{16}$`)

// Scope keeps local navigation and recheck defaults outside the model request.
// Path allowances must be explicit on each run.
type Scope struct {
	Repository string   `json:"repository,omitempty"`
	Branch     string   `json:"branch,omitempty"`
	Base       string   `json:"base,omitempty"`
	NoLocal    bool     `json:"no_local,omitempty"`
	Working    bool     `json:"working,omitempty"`
	Deny       []string `json:"deny,omitempty"`
	Thread     string   `json:"thread,omitempty"`
	Provider   string   `json:"provider,omitempty"`
	Automatic  bool     `json:"automatic,omitempty"`
}

type Record struct {
	Scope          Scope                `json:"scope,omitzero"`
	Excerpts       capture.Excerpts     `json:"excerpts,omitempty"`
	PullRequestURL string               `json:"pull_request_url,omitempty"`
	ID             string               `json:"id"`
	State          State                `json:"state"`
	PID            int                  `json:"pid,omitempty"`
	HeadSHA        string               `json:"head_sha"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
	Result         *engine.ReviewResult `json:"result,omitempty"`
}

func (r Record) Effective() State {
	if r.State == Running && !alive(r.PID) {
		return Interrupted
	}
	return r.State
}

func alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

type Store struct{ dir string }

// Open returns the store for the repository rooted at root, keyed by its resolved path.
func Open(root string) (*Store, error) {
	base, err := home.Dir()
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}

	sessions := filepath.Join(base, "sessions")
	if _, err := os.Lstat(sessions); errors.Is(err, os.ErrNotExist) {
		if old, err := os.Lstat(filepath.Join(base, "reviews")); err == nil && old.IsDir() {
			sessions = filepath.Join(base, "reviews")
		}
	}
	return &Store{dir: filepath.Join(sessions, home.CheckoutKey(resolved))}, nil
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *Store) LogPath(id string) string { return filepath.Join(s.dir, id+".log") }

func (s *Store) write(r Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(data) > maxRecordBytes && r.Excerpts != nil {
		r.Excerpts = nil
		return s.write(r)
	}
	if len(data) > maxRecordBytes {
		return errors.New("review exceeds history size limit")
	}
	return home.WriteFile(s.path(r.ID), data)
}

// Lock the directory because atomic renames replace the individual files and their inodes.
func (s *Store) lock() (*os.File, error) {
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return nil, err
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		dir.Close()
		return nil, err
	}
	return dir, nil
}

// Begin claims the ID until Finish or process exit. A duplicate may still review without saving.
func (s *Store) Begin(id, headSHA string, scope Scope, now time.Time) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid review ID")
	}
	lock, err := s.lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	previous, err := s.read(id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if previous.Effective() == Running {
		return errors.New("a matching review is already running")
	}
	if err := os.Remove(s.LogPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.write(Record{ID: id, Scope: scope, State: Running, PID: os.Getpid(), HeadSHA: headSHA, CreatedAt: now, UpdatedAt: now})
}

// Finish accepts one result from the process that claimed this ID.
func (s *Store) Finish(id string, result engine.ReviewResult, pullRequestURL string, now time.Time) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid review ID")
	}
	lock, err := s.lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	record, err := s.read(id)
	if err != nil {
		return err
	}
	if record.State != Running || record.PID != os.Getpid() {
		return errors.New("no matching active review in this process")
	}
	record.Excerpts = result.Excerpts
	record.PullRequestURL = pullRequestURL
	record.State, record.PID, record.UpdatedAt, record.Result = State(result.Report.Outcome), 0, now, &result
	var logErr error
	if result.Log != "" {
		logErr = home.WriteFile(s.LogPath(id), []byte(result.Log))
	}
	if err := s.write(record); err != nil {
		return err
	}
	s.trim()
	return logErr
}

// read treats unknown severity labels in saved records as unrated.
func (s *Store) read(id string) (Record, error) {
	data, err := home.ReadFile(s.path(id), maxRecordBytes)
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	var record Record
	if json.Unmarshal(data, &record) != nil || record.ID != id {
		return Record{}, errors.New("saved review is unreadable")
	}
	if record.Result != nil {
		record.Result.Excerpts = record.Excerpts
		for i, finding := range record.Result.Report.Findings {
			switch finding.Severity {
			case report.P0, report.P1, report.P2:
			default:
				record.Result.Report.Findings[i].Severity = ""
			}
		}
	}
	return record, nil
}

// Get returns a record by full ID or by a unique prefix of at least four characters.
func (s *Store) Get(prefix string) (Record, error) {
	if idPattern.MatchString(prefix) {
		return s.read(prefix)
	}
	if len(prefix) < minPrefix || strings.Trim(prefix, "0123456789abcdef") != "" {
		return Record{}, ErrNotFound
	}
	all, err := s.List(0)
	if err != nil {
		return Record{}, err
	}
	var matches []Record
	for _, record := range all {
		if strings.HasPrefix(record.ID, prefix) {
			matches = append(matches, record)
		}
	}
	switch len(matches) {
	case 0:
		return Record{}, ErrNotFound
	case 1:
		return matches[0], nil
	}
	return Record{}, ErrAmbiguous
}

// Metadata visits list entries across checkouts. Get loads the full result
// when the user opens a review. Finding count is preserved without the bodies.
func Metadata(visit func(Store, Record)) error {
	base, err := home.Dir()
	if err != nil {
		return err
	}
	root := filepath.Join(base, "sessions")
	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		if !dir.IsDir() || !idPattern.MatchString(dir.Name()) {
			continue
		}
		store := Store{dir: filepath.Join(root, dir.Name())}
		if err := store.each(store.metadata, func(r Record) { visit(store, r) }); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) each(read func(string) (Record, error), visit func(Record)) error {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if ok && idPattern.MatchString(id) {
			if record, err := read(id); err == nil {
				visit(record)
			}
		}
	}
	return nil
}

// List returns records newest first; limit 0 means all. Unreadable files are skipped.
func (s *Store) List(limit int) ([]Record, error) {
	var all []Record
	if err := s.each(s.read, func(r Record) { all = append(all, r) }); err != nil {
		return nil, err
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].UpdatedAt.Equal(all[j].UpdatedAt) {
			return all[i].UpdatedAt.After(all[j].UpdatedAt)
		}
		return all[i].ID < all[j].ID
	})
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all, nil
}

// Latest returns the newest record whose head commit starts with head.
func (s *Store) Latest(head string) (Record, error) {
	all, err := s.List(0)
	if err != nil {
		return Record{}, err
	}
	for _, record := range all {
		if head != "" && strings.HasPrefix(record.HeadSHA, head) {
			return record, nil
		}
	}
	return Record{}, ErrNotFound
}

const retain = 50

// Running reviews need their records for Finish, even outside the retention window.
func (s *Store) trim() {
	all, err := s.List(0)
	if err != nil || len(all) <= retain {
		return
	}
	for _, record := range all[retain:] {
		if record.Effective() != Running {
			os.Remove(s.path(record.ID))
			os.Remove(s.LogPath(record.ID))
		}
	}
}

var metadataOnly = jsonv2.WithUnmarshalers(jsonv2.JoinUnmarshalers(
	jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, _ *capture.Excerpts) error { return d.SkipValue() }),
	jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, _ *report.Finding) error { return d.SkipValue() }),
	jsonv2.UnmarshalFromFunc(func(d *jsontext.Decoder, _ *engine.Verification) error { return d.SkipValue() }),
))

func (s Store) metadata(id string) (Record, error) {
	f, err := home.OpenFile(s.path(id), maxRecordBytes)
	if err != nil {
		return Record{}, err
	}
	defer f.Close()
	var r Record
	if err := jsonv2.UnmarshalRead(io.LimitReader(f, maxRecordBytes+1), &r, metadataOnly); err != nil || r.ID != id {
		return Record{}, ErrNotFound
	}
	return r, nil
}
