package config

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"syscall"
	"time"

	"github.com/arocomputer/diffuse/src/store/home"
)

// Plan retains the host and registration across sign-outs. ID tokens and
// email addresses are unnecessary for a subsequent authorization.
type Plan struct {
	Host    string   `json:"host"`
	Client  string   `json:"client_id,omitempty"`
	Subject string   `json:"subject,omitempty"`
	Access  string   `json:"access_token,omitempty"`
	Refresh string   `json:"refresh_token,omitempty"`
	Expires int64    `json:"expires_at,omitempty"`
	Scopes  []string `json:"scopes,omitempty"`
	Models  []string `json:"models,omitempty"`
}

func readPlan(path string) (Plan, error) {
	saved, err := readAccounts(path)
	if err != nil {
		return Plan{}, err
	}
	return accountPlan(filepath.Dir(path), saved)
}

// accountPlan permits an interrupted migration only when the copies agree.
func accountPlan(dir string, saved accounts) (Plan, error) {
	old, err := legacyPlan(filepath.Join(dir, "chatgpt.key"))
	if err != nil {
		return Plan{}, err
	}
	if current := saved[ChatGPT].Session; current != nil {
		if old.Host != "" && !reflect.DeepEqual(*current, old) {
			return Plan{}, errors.New("conflicting ChatGPT registrations. Both files kept")
		}
		return *current, nil
	}
	return old, nil
}

func legacyPlan(path string) (Plan, error) {
	var p Plan
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	data, err := readPrivate(path, 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	if json.Unmarshal(data, &p, json.RejectUnknownMembers(true)) != nil || !p.valid() {
		return Plan{}, errors.New("invalid saved ChatGPT registration")
	}
	if len(p.Scopes) == 0 {
		p.Scopes = nil
	}
	if len(p.Models) == 0 {
		p.Models = nil
	}
	return p, nil
}

func (p Plan) valid() bool {
	if p.Host == "" || (p.Client == "") != (p.Subject == "") {
		return false
	}
	if p.Access == "" && p.Refresh == "" {
		return true
	}
	return p.Client != "" && ValidKey(p.Access) && ValidKey(p.Refresh) && p.Expires > 0 && slices.Contains(p.Scopes, "chatgpt.tokens.use.direct")
}

// PlanModels lists models visible at the last sign-in without refreshing a token.
func PlanModels() ([]Model, error) {
	dir, err := home.Dir()
	if err != nil {
		return nil, err
	}
	p, err := readPlan(filepath.Join(dir, "auth.json"))
	if err != nil || p.Access == "" {
		return nil, err
	}
	var models []Model
	for _, slug := range p.Models {
		id := ChatGPT + "/" + slug
		if HostedModelID(id) {
			models = append(models, Model{ID: id})
		}
	}
	return models, nil
}

func (s Settings) planCredential() (string, string, error) {
	path, err := s.KeyPath()
	if err != nil {
		return "", "", err
	}
	if path == "" {
		return "", "", errors.New("invalid ChatGPT destination")
	}
	p, err := readPlan(path)
	if err != nil {
		return "", "", err
	}
	if p.Access == "" {
		return "", "run 'diffuse login chatgpt' to sign in", nil
	}
	if p.Expires <= time.Now().UnixMilli() {
		return p.Access, "saved ChatGPT session, renewal required on next review", nil
	}
	return p.Access, "saved ChatGPT session", nil
}

// AuthorizePlan releases the account lock during browser approval. A stale
// browser tab must never replace a newer session or undo a sign-out.
func AuthorizePlan(ctx context.Context, authorize func(*Plan) error) error {
	var initial Plan
	if err := UpdatePlan(ctx, func(p *Plan) error {
		initial = *p
		return nil
	}); err != nil {
		return err
	}
	next := initial
	if err := authorize(&next); err != nil {
		return err
	}
	return UpdatePlan(ctx, func(p *Plan) error {
		if !reflect.DeepEqual(*p, initial) {
			return errors.New("ChatGPT session changed during sign-in. Start a new login to replace it")
		}
		*p = next
		return nil
	})
}

// UpdatePlan serializes changes to the saved session. A rotating refresh token must
// reach disk before another process reads it. Lock the directory because
// atomic writes replace the credential file's inode.
func UpdatePlan(ctx context.Context, update func(*Plan) error) error {
	s := Settings{Provider: ChatGPT, Endpoint: plan.Endpoint}
	path, err := s.LoginPath()
	if err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.New("timed out waiting for another ChatGPT session")
		case <-time.After(50 * time.Millisecond):
		}
	}
	saved, err := readAccounts(path)
	if err != nil {
		return err
	}
	p, err := accountPlan(filepath.Dir(path), saved)
	if err != nil {
		return err
	}
	save := func() error {
		if _, err := s.LoginPath(); err != nil {
			return err
		}
		if !p.valid() {
			return errors.New("invalid ChatGPT session")
		}
		data, err := json.Marshal(p)
		if err != nil || len(data) > 64<<10 {
			return errors.New("could not encode ChatGPT session within size limit")
		}
		saved[ChatGPT] = account{Session: &p}
		return writeAccounts(dir, path, saved)
	}
	old := filepath.Join(filepath.Dir(path), "chatgpt.key")
	if _, err := os.Lstat(old); err == nil {
		if _, err := writablePath(old); err != nil {
			return err
		}
		if err := save(); err != nil {
			return err
		}
		if err := os.Remove(old); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if p.Host == "" {
		var id [16]byte
		rand.Read(id[:])
		id[6] = id[6]&15 | 64
		id[8] = id[8]&63 | 128
		p.Host = fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
		if err := save(); err != nil {
			return err
		}
	}
	before := p
	if err := update(&p); err != nil {
		return err
	}
	if reflect.DeepEqual(before, p) {
		return nil
	}
	return save()
}

// MigrateAccounts shares the refresh lock. Fresh installations stay untouched.
func MigrateAccounts() error {
	dir, err := home.Dir()
	if err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(dir, "chatgpt.key")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return UpdatePlan(ctx, func(*Plan) error { return nil })
}
