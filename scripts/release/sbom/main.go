// Command sbom emits a CycloneDX inventory of the linked Go modules and embedded worker library.
package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"uuid"
)

//go:embed ai.version
var aiVersion string

type component struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	PURL    string `json:"purl"`
}

func dependencies(directory string) ([]component, error) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{if .Module}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Main}}{{end}}", "./src/cli")
	cmd.Dir = directory
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cannot list dependencies: %w", err)
	}
	seen := map[string]bool{}
	ai := strings.TrimSpace(aiVersion)
	components := []component{{Type: "library", Name: "@arocomputer/ai", Version: ai, PURL: "pkg:npm/%40arocomputer/ai@" + ai}}
	for _, line := range strings.Split(string(out), "\n") {
		path, rest, _ := strings.Cut(line, "|")
		version, main, _ := strings.Cut(rest, "|")
		if path == "" || main == "true" || seen[path] {
			continue
		}
		seen[path] = true
		components = append(components, component{Type: "library", Name: path, Version: version, PURL: "pkg:golang/" + path + "@" + version})
	}
	sort.Slice(components, func(i, j int) bool { return components[i].Name < components[j].Name })
	return components, nil
}

// GitHub's attestation action requires a serial number to recognize CycloneDX.
func document(version string, components []component) map[string]any {
	return map[string]any{
		"bomFormat": "CycloneDX", "specVersion": "1.5", "version": 1,
		"serialNumber": "urn:uuid:" + uuid.NewV4().String(),
		"metadata":     map[string]any{"component": component{Type: "application", Name: "github.com/arocomputer/diffuse", Version: version, PURL: "pkg:golang/github.com/arocomputer/diffuse@" + version}},
		"components":   components,
	}
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./scripts/release/sbom VERSION")
		os.Exit(2)
	}
	components, err := dependencies(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document(os.Args[1], components)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
