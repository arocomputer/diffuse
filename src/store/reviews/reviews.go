// Package reviews stores private review records and tool logs by repository.
package reviews

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

type Record struct {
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
	key := sha256.Sum256([]byte(resolved))
	return &Store{dir: filepath.Join(base, "reviews", hex.EncodeToString(key[:8]))}, nil
}

func (s *Store) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *Store) LogPath(id string) string { return filepath.Join(s.dir, id+".log") }

func (s *Store) write(r Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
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
func (s *Store) Begin(id, headSHA string, now time.Time) error {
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
		return fmt.Errorf("review %s is already running", id)
	}
	if err := os.Remove(s.LogPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return s.write(Record{ID: id, State: Running, PID: os.Getpid(), HeadSHA: headSHA, CreatedAt: now, UpdatedAt: now})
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
		return fmt.Errorf("no active review %s in this process", id)
	}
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
	file, err := os.Open(s.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	defer file.Close()
	var record Record
	decoder := json.NewDecoder(io.LimitReader(file, maxRecordBytes))
	if err := decoder.Decode(&record); err != nil || record.ID != id {
		return Record{}, fmt.Errorf("review record %s is unreadable", id)
	}
	if record.Result != nil {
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

// List returns records newest first; limit 0 means all. Unreadable files are skipped.
func (s *Store) List(limit int) ([]Record, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []Record
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !idPattern.MatchString(id) {
			continue
		}
		if record, err := s.read(id); err == nil {
			all = append(all, record)
		}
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
