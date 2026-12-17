// Command providers regenerates src/store/config/table.go from the models.dev catalogue
// (https://models.dev, MIT licensed). Run it with `./x providers` when bumping a
// release. The curated list and each provider's default model are decided here, by
// hand: "newest tool-calling model" picks cheap, free or experimental models, so the
// catalogue is used to confirm each choice still exists and supports tool calls, and
// to report newer models for a person to consider.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"go/format"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"
)

// entry is one curated provider. Endpoint is empty to derive it from the catalogue's
// "api" base URL plus /chat/completions.
type entry struct {
	ID, Protocol, Endpoint, Name, Model string
	Local                               bool
}

// curated is the menu order. Defaults are mid-priced flagship models, not the cheapest
// tier and not the most expensive.
var curated = []entry{
	{ID: "anthropic", Protocol: "messages", Endpoint: "https://api.anthropic.com/v1/messages", Model: "claude-sonnet-5-5"},
	{ID: "openai", Protocol: "responses", Endpoint: "https://api.openai.com/v1/responses", Model: "gpt-6.1-sol"},
	{ID: "openrouter", Protocol: "chat", Model: "anthropic/claude-sonnet-5.5"},
	{ID: "opencode", Protocol: "chat", Model: "claude-sonnet-5-5"},
	{ID: "opencode-go", Protocol: "chat", Model: "kimi-k3.1-pro"},
	{ID: "google", Protocol: "chat", Endpoint: "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions", Model: "gemini-4-argon"},
	{ID: "xai", Name: "xAI", Protocol: "chat", Endpoint: "https://api.x.ai/v1/chat/completions", Model: "grok-4.7"},
	{ID: "deepseek", Protocol: "chat", Endpoint: "https://api.deepseek.com/chat/completions", Model: "deepseek-v4-pro"},
	{ID: "mistral", Protocol: "chat", Endpoint: "https://api.mistral.ai/v1/chat/completions", Model: "mistral-large-4"},
	{ID: "ollama", Protocol: "chat", Endpoint: "http://127.0.0.1:11434/v1/chat/completions", Name: "Ollama", Local: true},
	{ID: "lmstudio", Protocol: "chat", Local: true},
}

type catalogue map[string]struct {
	Name   string   `json:"name"`
	API    string   `json:"api"`
	Env    []string `json:"env"`
	Models map[string]struct {
		ID          string `json:"id"`
		ToolCall    bool   `json:"tool_call"`
		ReleaseDate string `json:"release_date"`
	} `json:"models"`
}

func main() {
	in := flag.String("in", "https://models.dev/api.json", "catalogue URL or file")
	out := flag.String("out", "src/store/config/table.go", "output file")
	flag.Parse()
	data, err := load(*in)
	if err != nil {
		fmt.Fprintln(os.Stderr, "providers:", err)
		os.Exit(1)
	}
	source, hints, err := generate(data, time.Now().UTC())
	if err != nil {
		fmt.Fprintln(os.Stderr, "providers:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, source, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "providers:", err)
		os.Exit(1)
	}
	for _, hint := range hints {
		fmt.Fprintln(os.Stderr, hint)
	}
}

func load(from string) ([]byte, error) {
	if !strings.HasPrefix(from, "https://") {
		return os.ReadFile(from)
	}
	client := &http.Client{Timeout: time.Minute}
	response, err := client.Get(from)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned HTTP %d", from, response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, 64<<20))
}

// generate renders the table and returns hints about newer models for a maintainer.
func generate(data []byte, now time.Time) ([]byte, []string, error) {
	var catalog catalogue
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, nil, fmt.Errorf("unreadable catalogue: %w", err)
	}
	var body bytes.Buffer
	var hints []string
	for _, e := range curated {
		source, known := catalog[e.ID]
		if !known && !e.Local {
			return nil, nil, fmt.Errorf("provider %q is not in the catalogue", e.ID)
		}
		name, keyEnv, endpoint := e.Name, "", e.Endpoint
		if name == "" {
			name = source.Name
		}
		if !e.Local && len(source.Env) > 0 {
			keyEnv = source.Env[0]
		}
		if endpoint == "" {
			if source.API == "" {
				return nil, nil, fmt.Errorf("provider %q has no endpoint and the catalogue has no api URL", e.ID)
			}
			endpoint = strings.TrimSuffix(source.API, "/") + "/chat/completions"
		}
		if e.Model != "" {
			chosen, ok := source.Models[e.Model]
			if !ok || !chosen.ToolCall {
				return nil, nil, fmt.Errorf("default model %q for %q is missing from the catalogue or cannot call tools", e.Model, e.ID)
			}
			var newer []string
			for _, m := range source.Models {
				if m.ToolCall && m.ReleaseDate > chosen.ReleaseDate {
					newer = append(newer, m.ID+" ("+m.ReleaseDate+")")
				}
			}
			sort.Strings(newer)
			if len(newer) > 0 {
				if len(newer) > 6 {
					newer = append(newer[:6], "…")
				}
				hints = append(hints, fmt.Sprintf("%s: default %s; released since: %s", e.ID, e.Model, strings.Join(newer, ", ")))
			}
		}
		fmt.Fprintf(&body, "\t{ID: %q, Name: %q, Protocol: %q, Endpoint: %q, KeyEnv: %q, Model: %q, Local: %t},\n", e.ID, name, e.Protocol, endpoint, keyEnv, e.Model, e.Local)
	}
	var file bytes.Buffer
	fmt.Fprintf(&file, "// Code generated by scripts/providers from the models.dev catalogue (MIT). DO NOT EDIT.\n\npackage config\n\n// Snapshot is the date the table was generated.\nconst Snapshot = %q\n\nvar all = []Provider{\n%s}\n", now.Format("2006-01-02"), body.String())
	formatted, err := format.Source(file.Bytes())
	return formatted, hints, err
}
