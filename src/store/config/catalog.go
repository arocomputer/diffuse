package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/arocomputer/diffuse/src/store/home"
)

// Model contains display metadata for a tool-capable text model. Only the
// built-in provider table can determine where to send a request.
type Model struct {
	ID        string `json:"id"`
	Context   int    `json:"context,omitempty"`
	Reasoning bool   `json:"reasoning,omitempty"`
}

var modelName = regexp.MustCompile(`^[A-Za-z0-9_@+~.:-][A-Za-z0-9_@+~./:-]{0,199}$`)

// HostedModelID accepts provider/model identifiers that are safe to display in the picker.
func HostedModelID(id string) bool {
	provider, model, ok := strings.Cut(id, "/")
	p, known := Find(provider)
	return ok && known && !p.Local && modelName.MatchString(model)
}

func cachePath() (string, error) {
	dir, err := home.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "data", "cache", "models.json"), nil
}

// CachedModels returns the last successful refresh without network access.
func CachedModels() ([]Model, error) {
	path, err := cachePath()
	if err != nil {
		return nil, err
	}
	data, err := readPrivate(path, 4<<20)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Model
	if json.Unmarshal(data, &entries) != nil || len(entries) == 0 {
		return nil, errors.New("invalid model cache")
	}
	for _, m := range entries {
		if !HostedModelID(m.ID) || m.Context < 0 {
			return nil, errors.New("invalid cached model")
		}
	}
	return entries, nil
}

// RefreshModels replaces the local catalog only after parsing the complete response.
func RefreshModels() (int, error) {
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Get("https://models.dev/api.json")
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return 0, fmt.Errorf("models.dev returned HTTP %d", res.StatusCode)
	}
	return saveCatalog(res.Body)
}

func saveCatalog(r io.Reader) (int, error) {
	const limit = 32 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(data) > limit {
		return 0, errors.New("could not read models.dev catalog")
	}
	var catalog map[string]struct {
		Models map[string]struct {
			ID        string `json:"id"`
			Status    string `json:"status"`
			Tools     bool   `json:"tool_call"`
			Reasoning bool   `json:"reasoning"`
			Limit     struct {
				Context int `json:"context"`
			} `json:"limit"`
			Modalities struct {
				Input  []string `json:"input"`
				Output []string `json:"output"`
			} `json:"modalities"`
		} `json:"models"`
	}
	if json.Unmarshal(data, &catalog) != nil {
		return 0, errors.New("invalid models.dev catalog")
	}
	var entries []Model
	for _, p := range All() {
		if p.Local || p.ID == ChatGPT {
			continue
		}
		source := p.ID
		if source == Claude {
			source = "anthropic"
		}
		for id, m := range catalog[source].Models {
			full := p.ID + "/" + id
			text := slices.Contains(m.Modalities.Input, "text") && slices.Contains(m.Modalities.Output, "text")
			if !text || !m.Tools || m.Status == "deprecated" {
				continue
			}
			if id != m.ID || !HostedModelID(full) || m.Limit.Context < 0 {
				continue
			}
			entries = append(entries, Model{ID: full, Context: m.Limit.Context, Reasoning: m.Reasoning})
		}
	}
	if len(entries) == 0 {
		return 0, errors.New("no compatible models found")
	}
	slices.SortFunc(entries, func(a, b Model) int { return strings.Compare(a.ID, b.ID) })
	data, err = json.Marshal(entries)
	if err != nil || len(data) > 4<<20 {
		return 0, errors.New("invalid model cache size")
	}
	path, err := cachePath()
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return 0, err
	}
	if err := privateHome(path); err != nil {
		return 0, err
	}
	if err := home.WriteFile(path, data); err != nil {
		return 0, err
	}
	return len(entries), nil
}
