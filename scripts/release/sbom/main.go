// Command sbom prints a minimal CycloneDX 1.5 software bill of materials for the
// Go modules and embedded worker library shipped in the Diffuse binary.
//
// Usage: go run ./scripts/release/sbom VERSION > diffuse.cdx.json
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

type component struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	PURL    string `json:"purl"`
}

// dependencies lists the bundled provider and each linked non-main module, sorted.
func dependencies(directory string) ([]component, error) {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{if .Module}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Main}}{{end}}", "./src/cli")
	cmd.Dir = directory
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cannot list dependencies: %w", err)
	}
	seen := map[string]bool{}
	components := []component{{Type: "library", Name: "@arocomputer/ai", Version: "0.1.0", PURL: "pkg:npm/%40arocomputer/ai@0.1.0"}}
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
	document := map[string]any{
		"bomFormat": "CycloneDX", "specVersion": "1.5", "version": 1,
		"metadata":   map[string]any{"component": component{Type: "application", Name: "github.com/arocomputer/diffuse", Version: os.Args[1], PURL: "pkg:golang/github.com/arocomputer/diffuse@" + os.Args[1]}},
		"components": components,
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
