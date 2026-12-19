package config

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/arocomputer/diffuse/src/store/home"
)

const maxAuthBytes = 1 << 20

type account struct {
	Key     string `json:"api_key,omitempty"`
	Session *Plan  `json:"session,omitempty"`
	legacy  bool
}
type accounts map[string]account

var invalidAuth = errors.New("invalid auth.json. Check the file format and permissions before changing saved keys")
var migrateFirst = errors.New("found an older key file. Run 'diffuse login --migrate' first")

func readPrivate(path string, limit int64) ([]byte, error) {
	if err := privateHome(path); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || !private(info) || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, errors.New("credential storage requires a private regular file owned by you (0600, no links)")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("credential file too large")
	}
	return data, nil
}

func readAccounts(path string) (accounts, error) {
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return accounts{}, nil
	} else if err != nil {
		return nil, err
	}
	data, err := readPrivate(path, maxAuthBytes)
	if err != nil {
		return nil, err
	}
	var entries map[string]jsontext.Value
	if json.Unmarshal(data, &entries) != nil || entries == nil {
		return nil, invalidAuth
	}
	saved := accounts{}
	for id, raw := range entries {
		if id == ChatGPT {
			var entry struct {
				Session Plan `json:"session"`
			}
			if len(raw) > 128<<10 || json.Unmarshal(raw, &entry, json.RejectUnknownMembers(true)) != nil || !entry.Session.valid() {
				return nil, invalidAuth
			}
			saved[id] = account{Session: &entry.Session}
			continue
		}
		var entry map[string]string
		if json.Unmarshal(raw, &entry) != nil {
			return nil, invalidAuth
		}
		a := account{Key: entry["api_key"]}
		if len(entry) == 2 && entry["type"] == "api" {
			a = account{Key: entry["key"], legacy: true}
		} else if len(entry) != 1 {
			return nil, invalidAuth
		}
		if p, ok := Find(id); !ok || p.Local || !ValidKey(a.Key) {
			return nil, invalidAuth
		}
		saved[id] = a
	}
	return saved, nil
}

// SavedProviders lists stored provider IDs without returning credential values.
func SavedProviders() ([]string, error) {
	dir, err := home.Dir()
	if err != nil {
		return nil, err
	}
	saved, err := readAccounts(filepath.Join(dir, "auth.json"))
	if err != nil {
		return nil, err
	}
	p, err := accountPlan(dir, saved)
	if err != nil {
		return nil, err
	}
	delete(saved, ChatGPT)
	if p.Access != "" {
		saved[ChatGPT] = account{}
	}
	return slices.Sorted(maps.Keys(saved)), nil
}

// Lock the directory because atomic replacement changes auth.json's inode.
func updateAccounts(path string, change func(accounts) error) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	saved, err := readAccounts(path)
	if err != nil {
		return err
	}
	before := maps.Clone(saved)
	for id, a := range saved {
		if a.legacy {
			a.legacy = false
			saved[id] = a
		}
	}
	if err := change(saved); err != nil {
		return err
	}
	if maps.Equal(before, saved) {
		return nil
	}
	return writeAccounts(dir, path, saved)
}

// writeAccounts requires the exclusive home lock through read-back.
func writeAccounts(dir *os.File, path string, saved accounts) error {
	if len(saved) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(saved, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil || len(data) >= maxAuthBytes {
		return invalidAuth
	}
	if err := home.WriteFile(path, append(data, '\n')); err != nil {
		return err
	}
	if err := dir.Sync(); err != nil {
		return err
	}
	verified, err := readAccounts(path)
	if err != nil {
		return err
	}
	check, err := json.Marshal(verified, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil || !bytes.Equal(check, data) {
		return errors.New("could not verify saved credentials")
	}
	return nil
}

func legacyPath(path, id string) string { return filepath.Join(filepath.Dir(path), "auth-"+id+".key") }

// MigrateKeys normalizes auth.json and removes older files only after verification.
func MigrateKeys() error {
	dir, err := home.Dir()
	if err != nil {
		return err
	}
	path, err := writablePath(filepath.Join(dir, "auth.json"))
	if err != nil {
		return err
	}
	originals := map[string]string{}
	err = updateAccounts(path, func(saved accounts) error {
		for _, p := range All() {
			if p.Local || p.ID == ChatGPT {
				continue
			}
			old := legacyPath(path, p.ID)
			data, err := readPrivate(old, maxKeyBytes)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			key := string(data)
			if !ValidKey(key) {
				return fmt.Errorf("invalid saved key for %s", p.ID)
			}
			if prior, ok := saved[p.ID]; ok && prior.Key != key {
				return fmt.Errorf("conflicting saved keys for %s. Both files kept", p.ID)
			}
			saved[p.ID] = account{Key: key}
			originals[old] = key
		}
		return nil
	})
	if err != nil {
		return err
	}
	for old, key := range originals {
		data, err := readPrivate(old, maxKeyBytes)
		if err != nil || string(data) != key {
			return errors.New("old key changed during migration. Check the saved keys")
		}
		if err := os.Remove(old); err != nil {
			return err
		}
	}
	return nil
}
