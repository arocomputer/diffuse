package sessions

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/arocomputer/diffuse/src/engine/report"
	"github.com/arocomputer/diffuse/src/store/home"
)

type note struct {
	Key string `json:"key"`
	report.Feedback
}

func (s *Store) notes() ([]note, error) {
	data, err := home.ReadFile(filepath.Join(s.dir, "feedback.json"), 128<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var notes []note
	if json.Unmarshal(data, &notes) != nil || len(notes) > 32 {
		return nil, fmt.Errorf("invalid local feedback")
	}
	return notes, nil
}

// Feedback returns only the operator's decisions and explanations, newest first.
func (s *Store) Feedback() ([]report.Feedback, error) {
	notes, err := s.notes()
	if err != nil {
		return nil, err
	}
	var out []report.Feedback
	for _, n := range notes {
		out = append(out, n.Feedback)
	}
	return out, nil
}

// SetFeedback replaces the decision for one finding. Clearing removes the note.
func (s *Store) SetFeedback(f report.Finding, decision, reason string) error {
	key := report.Fingerprint(f) + fmt.Sprint(":", f.Line)
	entry := note{key, report.Feedback{Path: f.Path, Decision: decision, Reason: reason}}
	if decision != "clear" && !entry.Valid() {
		return fmt.Errorf("use accept or dismiss with a one-line reason of at most 500 bytes")
	}
	lock, err := s.lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	notes, err := s.notes()
	if err != nil {
		return err
	}
	notes = slices.DeleteFunc(notes, func(n note) bool { return n.Key == key })
	if decision != "clear" {
		notes = append([]note{entry}, notes...)
	}
	data, err := json.Marshal(notes[:min(32, len(notes))])
	if err != nil {
		return err
	}
	return home.WriteFile(filepath.Join(s.dir, "feedback.json"), data)
}
