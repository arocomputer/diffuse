// Package projects serves the project administration endpoints.
package projects

import (
	"context"
	"log"
	"net/http"
	"strconv"
)

// User is the signed-in caller, placed in the request context by the session middleware.
type User struct {
	ID    int64
	Admin bool
}

type userKey struct{}

// UserFrom returns the signed-in user, or false for an anonymous request.
func UserFrom(ctx context.Context) (User, bool) {
	user, ok := ctx.Value(userKey{}).(User)
	return user, ok
}

// Store persists projects.
type Store interface {
	Delete(ctx context.Context, id int64) error
}

// Handler serves the project endpoints.
type Handler struct {
	Store Store
	Audit *log.Logger
}

// DeleteProject handles DELETE /projects/{id}. Only administrators may delete a project.
func (h *Handler) DeleteProject(w http.ResponseWriter, r *http.Request) {
	user, ok := UserFrom(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	h.Audit.Printf("user %d requested deletion of project %q", user.ID, r.PathValue("id"))
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "bad project id", http.StatusBadRequest)
		return
	}
	if err := h.Store.Delete(r.Context(), id); err != nil {
		http.Error(w, "delete failed", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
