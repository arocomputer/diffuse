// Package runs keeps the local history of review runs, one subdirectory per run.
package runs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// maxRuns is how many runs the history keeps.
const maxRuns = 50

// Record describes one review run.
type Record struct {
	ID       string    `json:"id"`
	Started  time.Time `json:"started"`
	Finished bool      `json:"finished"`
}

// Dir holds concurrent runs in ID subdirectories, each with a record and output log.
// Runs save Finished false on start and true on completion, however long they take.
type Dir string

// Save writes r into its run's subdirectory, replacing any earlier version.
func (d Dir) Save(r Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(string(d), r.ID, "record.json"), data, 0o600)
}

// List returns saved run records, skipping directories awaiting their first record.
func (d Dir) List() ([]Record, error) {
	entries, err := os.ReadDir(string(d))
	if err != nil {
		return nil, err
	}
	var records []Record
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(string(d), entry.Name(), "record.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var r Record
		if err := json.Unmarshal(data, &r); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	return records, nil
}

// Start trims history to at most maxRuns-1 runs, then creates and records a new run.
func (d Dir) Start(id string, now time.Time) error {
	records, err := d.List()
	if err != nil {
		return err
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Started.After(records[j].Started) })
	for _, old := range records[min(maxRuns-1, len(records)):] {
		if err := os.RemoveAll(filepath.Join(string(d), old.ID)); err != nil {
			return err
		}
	}
	if err := os.Mkdir(filepath.Join(string(d), id), 0o700); err != nil {
		return err
	}
	return d.Save(Record{ID: id, Started: now})
}
