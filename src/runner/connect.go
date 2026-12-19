package runner

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/arocomputer/diffuse/src/store/home"
)

type repo struct {
	ID       int64
	Name     string `json:"full_name"`
	Owner    struct{ ID int64 }
	Approval *approval `json:"approval,omitempty"`
}

type machine struct {
	Seed  []byte
	Repos []repo
}

var repository = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`)

// ValidName accepts owner/repository paths with no traversal components.
func ValidName(name string) bool {
	_, slug, _ := strings.Cut(name, "/")
	return repository.MatchString(name) && slug != "." && slug != ".."
}

func load(dir string) (machine, error) {
	var m machine
	data, err := home.ReadFile(filepath.Join(dir, "machine.key"), 1<<20)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return m, err
	}
	if json.Unmarshal(data, &m) != nil || len(m.Seed) != ed25519.SeedSize {
		return machine{}, errors.New("invalid machine registration")
	}
	for _, r := range m.Repos {
		if r.ID <= 0 || r.Owner.ID <= 0 || !ValidName(r.Name) {
			return machine{}, errors.New("invalid repository registration")
		}
	}
	return m, nil
}

// Repositories lists local selections without exposing signing material.
func Repositories(dir string) ([]string, error) {
	m, err := load(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, r := range m.Repos {
		names = append(names, r.Name)
	}
	return names, nil
}

// Disconnect forgets one repository while preserving review history.
func Disconnect(dir, name string) error {
	m, err := load(dir)
	if err != nil {
		return err
	}
	for i, r := range m.Repos {
		if strings.EqualFold(name, r.Name) {
			m.Repos = append(m.Repos[:i], m.Repos[i+1:]...)
			return write(filepath.Join(dir, "machine.key"), m)
		}
	}
	return errors.New("repository is not connected")
}

// Connect verifies the identity at GitHub before saving a repository selection.
func Connect(ctx context.Context, dir, name string, approve bool) (string, error) {
	if !ValidName(name) {
		return "", errors.New("expected OWNER/REPO")
	}
	m, err := load(dir)
	if err != nil {
		return "", err
	}
	token, err := credential(ctx)
	if err != nil {
		return "", err
	}
	var result struct {
		ID          int64
		Name        string `json:"full_name"`
		Owner       struct{ ID int64 }
		Permissions struct{ Admin bool }
	}
	if _, _, err = get(ctx, token, "/repos/"+name, "", &result); err != nil {
		return "", err
	}
	r := repo{ID: result.ID, Name: result.Name, Owner: result.Owner}
	if r.ID <= 0 || r.Owner.ID <= 0 || !strings.EqualFold(r.Name, name) {
		return "", errors.New("invalid repository identity")
	}
	if m.Seed == nil {
		m.Seed = make([]byte, ed25519.SeedSize)
		rand.Read(m.Seed)
	}
	index := -1
	for i, old := range m.Repos {
		if old.ID == r.ID {
			index = i
			if old.Name == r.Name && old.Owner.ID == r.Owner.ID {
				r.Approval = old.Approval
			}
		} else if strings.EqualFold(old.Name, r.Name) {
			return "", errors.New("repository was replaced, disconnect the old repository first")
		}
	}
	key := ed25519.NewKeyFromSeed(m.Seed)
	target, err := r.grant(ctx, key)
	if errors.Is(err, ErrUnapproved) && approve && result.Permissions.Admin {
		r.Approval, err = r.approve(ctx, token, key)
		if err == nil {
			target, err = r.grant(ctx, key)
		}
	}
	path := filepath.Join(dir, "machine.key")
	if err != nil {
		if writeErr := write(path, m); writeErr != nil {
			return "", writeErr
		}
		public := key.Public().(ed25519.PublicKey)
		pin, _ := json.Marshal(map[string]string{r.Name: fmt.Sprintf("%d:%d:%s", r.Owner.ID, r.ID, encode(public))})
		return string(pin), err
	}
	if err := revoke(target.Token); err != nil {
		return "", err
	}
	if index < 0 {
		m.Repos = append(m.Repos, r)
	} else {
		m.Repos[index] = r
	}
	return "", write(path, m)
}

// CheckAccess verifies each repository with the local account and exercises
// the App exchange without enrolling, fetching source or publishing.
func CheckAccess(ctx context.Context, dir string) error {
	m, err := load(dir)
	if err != nil || len(m.Repos) == 0 {
		return err
	}
	token, err := credential(ctx)
	if err != nil {
		return err
	}
	key := ed25519.NewKeyFromSeed(m.Seed)
	for _, r := range m.Repos {
		var current repo
		if _, _, err := get(ctx, token, "/repos/"+r.Name, "", &current); err != nil {
			return fmt.Errorf("%s · %w", r.Name, err)
		}
		if current.ID != r.ID || current.Owner.ID != r.Owner.ID || !strings.EqualFold(current.Name, r.Name) {
			return fmt.Errorf("%s changed identity. Reconnect the repository", r.Name)
		}
		target, err := r.grant(ctx, key)
		if err != nil {
			return fmt.Errorf("%s · %w", r.Name, err)
		}
		if err := revoke(target.Token); err != nil {
			return fmt.Errorf("%s · %w", r.Name, err)
		}
	}
	return nil
}
