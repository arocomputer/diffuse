// Package runs keeps the local history of review runs, one subdirectory per run.
package runs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Record describes one review run.
type Record struct {
	ID       string    `json:"id"`
	Started  time.Time `json:"started"`
	Finished bool      `json:"finished"`
}

// Dir holds one subdirectory per run, named by its ID. Several runs can be in progress
// at once, and a long one can outlast many short ones. A run writes its record with
// Finished false when it starts, appends its output to a log in its subdirectory while
// it works, and rewrites the record with Finished true when it ends.
type Dir string

// Save writes r into its run's subdirectory, replacing any earlier version.
func (d Dir) Save(r Record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(string(d), r.ID, "record.json"), data, 0o600)
}

// List returns the record of every run in the directory.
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
