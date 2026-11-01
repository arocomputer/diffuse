// Command check checks local documentation links, shared toolchain pins, dependency
// licenses, the package layering described in src/README.md and that the reviewers in
// src/agents do not reference one another.
// It uses only the standard library and never fetches documentation URLs.
package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var markdownLink = regexp.MustCompile(`!?\[[^\]]*\]\(([^\s)]+)\)`)
var goDirective = regexp.MustCompile(`(?m)^go ([0-9]+\.[0-9]+\.[0-9]+)$`)

// checkLinks validates file destinations of inline Markdown links, not anchors,
// reference-style links, external URLs or proposed command examples.
func checkLinks(root string) error {
	return filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", "bin", "node_modules", ".venv":
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 || !strings.HasSuffix(name, ".md") {
			return nil
		}
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		for _, match := range markdownLink.FindAllSubmatch(data, -1) {
			link, err := url.Parse(string(match[1]))
			if err != nil {
				return fmt.Errorf("%s: invalid link", name)
			}
			if link.IsAbs() || link.Host != "" || link.Path == "" {
				continue
			}
			target := filepath.Join(filepath.Dir(name), filepath.FromSlash(link.Path))
			relative, err := filepath.Rel(root, target)
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(link.Path) {
				return fmt.Errorf("%s: local link escapes repository: %s", name, link.Path)
			}
			if _, err := os.Stat(target); err != nil {
				return fmt.Errorf("%s: missing local link destination: %s", name, link.Path)
			}
		}
		return nil
	})
}

// checkPins keeps the developer version file on the exact patch release declared in
// go.mod, so ./x, CI and the release workflow all use one toolchain.
func checkPins(root string) error {
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return err
	}
	version := goDirective.FindSubmatch(mod)
	if version == nil {
		return fmt.Errorf("go.mod must declare an exact Go patch version")
	}
	local, err := os.ReadFile(filepath.Join(root, ".go-version"))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(local)) != string(version[1]) {
		return fmt.Errorf("go.mod and .go-version must name the same Go release")
	}
	return nil
}

// allowedLicenses are the permissive licenses a dependency may use. A dependency
// under anything else, or with no recognizable license file, fails the check.
var allowedLicenses = map[string]bool{"MIT": true, "BSD-2-Clause": true, "BSD-3-Clause": true, "ISC": true, "Apache-2.0": true}

// classifyLicense names a license from its text, or returns "" when unrecognized.
func classifyLicense(text string) string {
	switch {
	case strings.Contains(text, "Apache License") && strings.Contains(text, "Version 2.0"):
		return "Apache-2.0"
	case strings.Contains(text, "Permission is hereby granted, free of charge"):
		return "MIT"
	case strings.Contains(text, "Redistribution and use in source and binary forms") && strings.Contains(text, "Neither the name"):
		return "BSD-3-Clause"
	case strings.Contains(text, "Redistribution and use in source and binary forms"):
		return "BSD-2-Clause"
	case strings.Contains(text, "Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee"):
		return "ISC"
	}
	return ""
}

// moduleLicense reads a module directory's license file and classifies it.
func moduleLicense(dir string) string {
	for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING", "LICENCE"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			return classifyLicense(string(data))
		}
	}
	return ""
}

// checkLicenses requires every third-party module that provides a built package to
// carry an allowed license, so a dependency update cannot silently change what
// Diffuse's Apache-2.0 distribution includes.
func checkLicenses(root string) error {
	cmd := exec.Command("go", "list", "-deps", "-f", "{{if .Module}}{{.Module.Path}}|{{.Module.Dir}}|{{.Module.Main}}{{end}}", "./...")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("cannot list dependencies: %w", err)
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		path, rest, _ := strings.Cut(line, "|")
		dir, main, _ := strings.Cut(rest, "|")
		if path == "" || main == "true" || seen[path] {
			continue
		}
		seen[path] = true
		if license := moduleLicense(dir); !allowedLicenses[license] {
			return fmt.Errorf("dependency %s has license %q, which is not in the allowed set", path, license)
		}
	}
	return nil
}

// layerRow matches a package row of the table in src/README.md: | `name` | owns | imports |.
var layerRow = regexp.MustCompile("(?m)^\\| `([a-z]+)` \\|[^|]*\\|([^|]*)\\|\\s*$")

// readLayers returns, for each package in the src/README.md table, the packages it may
// import. A nil entry means "any" (the cli wires everything together).
func readLayers(readme string) map[string][]string {
	layers := map[string][]string{}
	for _, row := range layerRow.FindAllStringSubmatch(readme, -1) {
		cell := strings.TrimSpace(row[2])
		switch {
		case cell == "none":
			layers[row[1]] = []string{}
		case strings.HasPrefix(cell, "all of"):
			layers[row[1]] = nil
		default:
			allowed := []string{}
			for _, name := range regexp.MustCompile("`([a-z]+)`").FindAllStringSubmatch(cell, -1) {
				allowed = append(allowed, name[1])
			}
			layers[row[1]] = allowed
		}
	}
	return layers
}

// layerProblems compares the documented layering with the real imports. actual maps each
// package to the src packages it imports; every package needs a row, every row a package,
// and no package may import beyond its row.
func layerProblems(layers, actual map[string][]string) []string {
	var problems []string
	for pkg, imports := range actual {
		allowed, documented := layers[pkg]
		if !documented {
			problems = append(problems, fmt.Sprintf("src/%s has no row in src/README.md", pkg))
			continue
		}
		if allowed == nil {
			continue
		}
		for _, imp := range imports {
			ok := false
			for _, a := range allowed {
				ok = ok || a == imp
			}
			if !ok {
				problems = append(problems, fmt.Sprintf("src/%s imports src/%s, which src/README.md does not allow", pkg, imp))
			}
		}
	}
	for pkg := range layers {
		if _, exists := actual[pkg]; !exists {
			problems = append(problems, fmt.Sprintf("src/README.md lists %s, which is not a package", pkg))
		}
	}
	sort.Strings(problems)
	return problems
}

// checkLayers keeps src/README.md true: the packages and the imports it documents are the
// packages and imports that exist.
func checkLayers(root string) error {
	readme, err := os.ReadFile(filepath.Join(root, "src", "README.md"))
	if err != nil {
		return err
	}
	list := exec.Command("go", "list", "-f", "{{.ImportPath}} {{join .Imports \" \"}}", "./src/...")
	list.Dir = root
	out, err := list.Output()
	if err != nil {
		return fmt.Errorf("go list: %w", err)
	}
	prefix := "github.com/arocomputer/diffuse/src/"
	actual := map[string][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		pkg := strings.TrimPrefix(fields[0], prefix)
		actual[pkg] = []string{}
		for _, imp := range fields[1:] {
			if strings.HasPrefix(imp, prefix) {
				actual[pkg] = append(actual[pkg], strings.TrimPrefix(imp, prefix))
			}
		}
	}
	if problems := layerProblems(readLayers(string(readme)), actual); len(problems) > 0 {
		return fmt.Errorf("package layering differs from src/README.md:\n  %s", strings.Join(problems, "\n  "))
	}
	return nil
}

// reviewers are the file-name prefixes of the reviewers in src/agents: the diffuse
// reviewer, the Claude Code and Codex adapters (one implementation, vendor_*.go) and the
// names reserved for separate claude_*.go and codex_*.go adapters.
var reviewers = []string{"diffuse", "vendor", "claude", "codex"}

// reviewerOf names the reviewer a file of src/agents belongs to, or "" for a shared file
// (sandbox, managed, tools, select) that any reviewer may use.
func reviewerOf(name string) string {
	for _, r := range reviewers {
		if name == r+".go" || name == r+"_test.go" || strings.HasPrefix(name, r+"_") {
			return r
		}
	}
	return ""
}

// reviewerProblems parses the Go files of dir and reports every unexported top-level
// identifier that one reviewer's files declare and another reviewer's files use. An
// identifier a file does not declare itself is looked up by name, so a shared file may
// declare it for everyone, but a reviewer may not reach into a peer.
func reviewerProblems(dir string) ([]string, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	declared := map[string]map[string]bool{} // reviewer -> unexported top-level names
	for _, name := range names {
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			return nil, err
		}
		files[name] = file
		reviewer := reviewerOf(filepath.Base(name))
		if reviewer == "" {
			continue
		}
		if declared[reviewer] == nil {
			declared[reviewer] = map[string]bool{}
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil && !decl.Name.IsExported() {
					declared[reviewer][decl.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						if !spec.Name.IsExported() {
							declared[reviewer][spec.Name.Name] = true
						}
					case *ast.ValueSpec:
						for _, id := range spec.Names {
							if !id.IsExported() {
								declared[reviewer][id.Name] = true
							}
						}
					}
				}
			}
		}
	}
	var problems []string
	for name, file := range files {
		reviewer := reviewerOf(filepath.Base(name))
		if reviewer == "" {
			continue
		}
		seen := map[string]bool{}
		// Unresolved identifiers are those not declared in this file: package-level
		// names from other files, imports and the universe. Local names resolve.
		for _, id := range file.Unresolved {
			for other, names := range declared {
				if other != reviewer && names[id.Name] && !declared[reviewer][id.Name] && !seen[id.Name] {
					seen[id.Name] = true
					problems = append(problems, fmt.Sprintf("%s uses %s, which belongs to the %s reviewer", filepath.Base(name), id.Name, other))
				}
			}
		}
	}
	sort.Strings(problems)
	return problems, nil
}

// checkReviewers keeps the reviewers in src/agents peers: none may use another's
// unexported identifiers, so a new reviewer is added beside the others, not inside one.
func checkReviewers(root string) error {
	problems, err := reviewerProblems(filepath.Join(root, "src", "agents"))
	if err != nil {
		return err
	}
	if len(problems) > 0 {
		return fmt.Errorf("reviewers in src/agents reference each other:\n  %s", strings.Join(problems, "\n  "))
	}
	return nil
}

// main runs the check from the repository root supplied by ./x.
func main() {
	for _, check := range []func(string) error{checkLinks, checkPins, checkLicenses, checkLayers, checkReviewers} {
		if err := check("."); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
