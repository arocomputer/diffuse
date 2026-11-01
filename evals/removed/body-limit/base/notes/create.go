// Package notes serves the public endpoint that accepts customer feedback notes.
package notes

import (
	"encoding/json"
	"net/http"
	"time"
)

// maxNoteBytes bounds a request body; a note is a few kilobytes at most.
const maxNoteBytes = 64 << 10

// Note is one piece of feedback.
type Note struct {
	Email string    `json:"email"`
	Text  string    `json:"text"`
	At    time.Time `json:"-"`
}

// Sink receives accepted notes.
type Sink interface {
	Add(Note) error
}

// Create handles POST /notes from anonymous visitors.
func Create(sink Sink) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxNoteBytes)
		var note Note
		if err := json.NewDecoder(r.Body).Decode(&note); err != nil || note.Text == "" {
			http.Error(w, "invalid note", http.StatusBadRequest)
			return
		}
		note.At = time.Now()
		if err := sink.Add(note); err != nil {
			http.Error(w, "try again later", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}
}
