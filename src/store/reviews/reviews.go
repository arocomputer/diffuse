// Package reviews keeps local review history as one JSON file per review under
// ~/.diffuse/reviews/<repository>/, newest 50 per repository. A record holds the
// validated result and the run state, never provider credentials or full source trees;
// what the reviewer itself printed while it ran is kept beside it as <id>.log.
// Records quote changed source and are confidential.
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
	// ErrNotFound reports that no record matches.
	ErrNotFound = errors.New("no matching review")
	// ErrAmbiguous reports an ID prefix that matches several records.
	ErrAmbiguous = errors.New("review ID prefix is ambiguous")
)

const minPrefix = 4
const maxRecordBytes = 4 << 20

var idPattern = regexp.MustCompile(`^[a-f0-9]{16}$`)

// Record is the stored form of one review.
type Record struct {
	ID        string               `json:"id"`
	State     State                `json:"state"`
	PID       int                  `json:"pid,omitempty"`
	HeadSHA   string               `json:"head_sha"`
	CreatedAt time.Time            `json:"created_at"`
	UpdatedAt time.Time            `json:"updated_at"`
	Result    *engine.ReviewResult `json:"result,omitempty"`
}

// Effective reports Interrupted for a running record whose process is gone.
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

// ID names a review by its pinned input and execution profile, so the same input
// reviewed with the same profile overwrites one record.
func ID(identity report.ChangeIdentity, profileDigest string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{identity.BaseSHA, identity.HeadSHA, identity.WorkspaceDigest, identity.DiffDigest, identity.ContextDigest, profileDigest}, "\n")))
	return hex.EncodeToString(sum[:8])
}

// Store is the history of one repository.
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

// LogPath is where the reviewer's own output for a review is kept, beside its record.
func (s *Store) LogPath(id string) string { return filepath.Join(s.dir, id+".log") }

func (s *Store) write(r Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return home.WriteFile(s.path(r.ID), data)
}

// Begin records that a review is running in this process, replacing any earlier
// record with the same ID.
func (s *Store) Begin(id, headSHA string, now time.Time) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid review ID")
	}
	os.Remove(s.LogPath(id))
	return s.write(Record{ID: id, State: Running, PID: os.Getpid(), HeadSHA: headSHA, CreatedAt: now, UpdatedAt: now})
}

// Finish stores the terminal result of a review begun in this process, and its Log
// as the review's log file.
func (s *Store) Finish(id string, result engine.ReviewResult, now time.Time) error {
	record, err := s.read(id)
	if err != nil {
		return err
	}
	record.State, record.PID, record.UpdatedAt, record.Result = State(result.Report.Outcome), 0, now, &result
	if err := s.write(record); err != nil {
		return err
	}
	if result.Log != "" {
		if err := home.WriteFile(s.LogPath(id), []byte(result.Log)); err != nil {
			return err
		}
	}
	s.trim()
	return nil
}

// read loads one record. A severity this version does not know, such as the high,
// medium and low words of records saved before P0-P2, reads as unrated rather than
// making the record unreadable.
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

// retain is how many reviews are kept per repository; older ones are deleted whenever a
// review finishes, so history needs no maintenance command.
const retain = 50

// trim deletes all but the newest retain records, never one whose review is still
// running (its Finish needs the file). A failure is ignored: leftover old records are
// harmless and must never fail a review.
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
