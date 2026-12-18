package config

import (
	"os"
	"strings"
	"testing"
)

func TestCatalogFiltersAndKeepsLastGoodRefresh(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DIFFUSE_HOME", dir)
	const text = `"modalities":{"input":["text"],"output":["text"]}`
	data := `{"openrouter":{"api":"https://example.invalid","models":{
 "a/b":{"id":"a/b","tool_call":true,"reasoning":true,"limit":{"context":4000},` + text + `},
 "old":{"id":"old","tool_call":true,"status":"deprecated",` + text + `},
 "plain":{"id":"plain","tool_call":false,` + text + `},
 "bad\\nname":{"id":"bad\\nname","tool_call":true,` + text + `},
 "line\nbreak":{"id":"line\nbreak","tool_call":true,` + text + `},
 "vision":{"id":"vision","tool_call":true,"modalities":{"input":["text"],"output":["image"]}}
 }},"unknown":{"models":{"other":{"id":"other","tool_call":true,` + text + `}}}}`
	if n, err := saveCatalog(strings.NewReader(data)); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	for _, bad := range []string{"{}", data + "!"} {
		if _, err := saveCatalog(strings.NewReader(bad)); err == nil {
			t.Fatal("accepted invalid refresh")
		}
	}
	models, err := CachedModels()
	if err != nil || len(models) != 1 || models[0] != (Model{ID: "openrouter/a/b", Context: 4000, Reasoning: true}) {
		t.Fatal("lost cache", err)
	}
	path, _ := cachePath()
	cache, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(cache), "example.invalid") {
		t.Fatal("persisted catalog destination")
	}
}
