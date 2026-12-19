package watch

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/arocomputer/diffuse/src/cli/term"
	"github.com/arocomputer/diffuse/src/store/home"
)

type repo struct {
	ID    int64
	Name  string `json:"full_name"`
	Owner struct{ ID int64 }
}

type machine struct {
	Seed  []byte
	Repos []repo
}

var repository = regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9_.-]+$`)

func validName(name string) bool {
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
		if r.ID <= 0 || r.Owner.ID <= 0 || !validName(r.Name) {
			return machine{}, errors.New("invalid repository registration")
		}
	}
	return m, nil
}

func (m machine) connect(ctx context.Context, dir, name string, out io.Writer) error {
	token, err := credential(ctx)
	if err != nil {
		return err
	}
	var r repo
	if _, _, err = get(ctx, token, "/repos/"+name, "", &r); err != nil {
		return err
	}
	if r.ID <= 0 || r.Owner.ID <= 0 || !strings.EqualFold(r.Name, name) {
		return errors.New("invalid repository identity")
	}
	if m.Seed == nil {
		m.Seed = make([]byte, ed25519.SeedSize)
		rand.Read(m.Seed)
	}
	found := false
	for i, old := range m.Repos {
		if old.ID == r.ID {
			m.Repos[i] = r
			found = true
		}
	}
	if !found {
		m.Repos = append(m.Repos, r)
	}
	if err := write(filepath.Join(dir, "machine.key"), m); err != nil {
		return err
	}
	key := ed25519.NewKeyFromSeed(m.Seed)
	t := term.New(out)
	var verifyErr error
	if found {
		target, err := r.grant(ctx, key)
		if err == nil {
			if err := revoke(target.Token); err != nil {
				return err
			}
			t.OK("Verified", r.Name)
			return nil
		}
		verifyErr = err
	}
	public := key.Public().(ed25519.PublicKey)
	approval, _ := json.Marshal(map[string]string{r.Name: fmt.Sprintf("%d:%d:%s", r.Owner.ID, r.ID, encode(public))})
	t.OK("Registered locally", r.Name)
	t.Say("  Public approval for the Diffuse Agent operator")
	t.Say("  %s", approval)
	t.Say("  After approval, verify with %s", t.Code("diffuse connect github "+r.Name))
	return verifyErr
}
