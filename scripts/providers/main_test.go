package main

import (
	"strings"
	"testing"
	"time"
)

// fixture builds a minimal catalogue containing every curated provider and model.
func fixture(mutate func(map[string]string)) []byte {
	models := map[string]string{}
	for _, e := range curated {
		if e.Model != "" {
			models[e.ID] = e.Model
		}
	}
	if mutate != nil {
		mutate(models)
	}
	var b strings.Builder
	b.WriteString("{")
	first := true
	for _, e := range curated {
		if e.Local && e.ID == "ollama" {
			continue
		}
		if !first {
			b.WriteString(",")
		}
		first = false
		b.WriteString(`"` + e.ID + `":{"name":"` + strings.ToUpper(e.ID) + `","api":"https://api.` + e.ID + `.example/v1","env":["` + strings.ToUpper(strings.ReplaceAll(e.ID, "-", "_")) + `_API_KEY"],"models":{`)
		if m := models[e.ID]; m != "" {
			b.WriteString(`"` + m + `":{"id":"` + m + `","tool_call":true,"release_date":"2026-01-01"},"newer":{"id":"newer","tool_call":true,"release_date":"2026-06-01"}`)
		}
		b.WriteString("}}")
	}
	b.WriteString("}")
	return []byte(b.String())
}

func TestGenerateRendersTheCuratedListAndHintsAtNewerModels(t *testing.T) {
	source, hints, err := generate(fixture(nil), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)
	for _, want := range []string{"DO NOT EDIT", `Snapshot = "2026-11-01"`, `ID: "anthropic"`, `Endpoint: "https://api.anthropic.com/v1/messages"`, `Endpoint: "https://api.openrouter.example/v1/chat/completions"`, `ID: "ollama", Name: "Ollama"`, "Local: true"} {
		if !strings.Contains(text, want) {
			t.Errorf("generated source lacks %q", want)
		}
	}
	if len(hints) == 0 || !strings.Contains(strings.Join(hints, "\n"), "newer (2026-06-01)") {
		t.Fatalf("hints = %v", hints)
	}
}

func TestGenerateFailsWhenACuratedChoiceDisappearsOrCannotCallTools(t *testing.T) {
	missing := strings.Replace(string(fixture(nil)), `"claude-sonnet-5-5":{"id":"claude-sonnet-5-5","tool_call":true`, `"claude-sonnet-5-5":{"id":"claude-sonnet-5-5","tool_call":false`, 1)
	if _, _, err := generate([]byte(missing), time.Now()); err == nil || !strings.Contains(err.Error(), "cannot call tools") {
		t.Fatalf("a default that cannot call tools must fail: %v", err)
	}
	absent := strings.Replace(string(fixture(nil)), `"openai":{`, `"not-openai":{`, 1)
	if _, _, err := generate([]byte(absent), time.Now()); err == nil || !strings.Contains(err.Error(), "not in the catalogue") {
		t.Fatalf("a missing provider must fail: %v", err)
	}
	if _, _, err := generate([]byte("not json"), time.Now()); err == nil {
		t.Fatal("garbage must fail")
	}
}
