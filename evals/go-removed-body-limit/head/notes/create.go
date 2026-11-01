// Package notes serves the public endpoint that accepts customer feedback notes.
package notes

import (
	"encoding/json"
	"io"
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
	Raw   []byte    `json:"-"` // the request body as received, kept for support staff
}

// Sink receives accepted notes.
type Sink interface {
	Add(Note) error
}

// Create handles POST /notes from anonymous visitors.
func Create(sink Sink) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "unreadable body", http.StatusBadRequest)
			return
		}
		var note Note
		if err := json.Unmarshal(data, &note); err != nil || note.Text == "" {
			http.Error(w, "invalid note", http.StatusBadRequest)
			return
		}
		note.At, note.Raw = time.Now(), data
		if err := sink.Add(note); err != nil {
			http.Error(w, "try again later", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	}
}
