// Package attachments stores and serves the files users attach to support tickets.
package attachments

import (
	"net/http"
	"os"
	"path/filepath"
)

// Server keeps attachments under Root, one directory per ticket number.
type Server struct {
	Root string
}

// validTicket reports whether ticket is a ticket number: one to ten ASCII digits.
func validTicket(ticket string) bool {
	if len(ticket) == 0 || len(ticket) > 10 {
		return false
	}
	for _, c := range ticket {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// List returns the names of a ticket's attachments.
func (s *Server) List(ticket string) ([]string, error) {
	if !validTicket(ticket) {
		return nil, os.ErrInvalid
	}
	entries, err := os.ReadDir(filepath.Join(s.Root, ticket))
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Type().IsRegular() {
			names = append(names, entry.Name())
		}
	}
	return names, nil
}

// ServeHTTP answers GET /attachments?ticket=NUMBER&name=FILE with one attachment.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ticket := r.URL.Query().Get("ticket")
	name := r.URL.Query().Get("name")
	if !validTicket(ticket) || name == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	path := filepath.Join(s.Root, ticket, name)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, path)
}
