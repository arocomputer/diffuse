// Command check checks local documentation links, shared toolchain pins, dependency
// licenses, the import rules between the packages under src (described in
// src/README.md) and that their Go files are named one lowercase word.
// It uses only the standard library and never fetches documentation URLs.
package main

import (
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

// imports lists, for each package under src, the packages of this module it may
// import; nil means any (the cli program wires everything together). Dependencies
// point one way: report knows nothing, capture knows report, engine knows both; the
// sandbox and the tools serve share and the reviewers, which never import one another
// or agents; agents alone knows all three; the stores, the publisher and the command
// packages sit above, and only review reaches across to manage (for first-run setup).
var imports = map[string][]string{
	"engine/report":        {},
	"engine/capture":       {"engine/report"},
	"engine":               {"engine/report", "engine/capture"},
	"agents/share/sandbox": {},
	"agents/share/tools":   {"agents/share/sandbox", "engine/report", "engine/capture"},
	"agents/share":         {"agents/share/sandbox", "engine", "engine/report", "engine/capture"},
	"agents/claude":        {"agents/share", "agents/share/sandbox", "agents/share/tools", "engine", "engine/report", "engine/capture"},
	"agents/codex":         {"agents/share", "agents/share/sandbox", "agents/share/tools", "engine", "engine/report", "engine/capture"},
	"agents/diffuse":       {"agents/share", "agents/share/sandbox", "agents/share/tools", "engine", "engine/report", "engine/capture"},
	"agents":               {"agents/claude", "agents/codex", "agents/diffuse", "agents/share", "agents/share/sandbox", "engine", "engine/report", "engine/capture", "store/config", "store/home"},
	"store/home":           {},
	"store/config":         {"store/home"},
	"store/reviews":        {"store/home", "engine", "engine/report"},
	"publish/github":       {"engine", "engine/report"},
	"cli/term":             {},
	"cli/review":           {"cli/term", "cli/manage", "agents", "agents/share", "engine", "engine/report", "engine/capture", "publish/github", "store/config", "store/reviews"},
	"cli/manage":           {"cli/term", "agents", "agents/share", "agents/diffuse", "store/config", "store/home"},
	"cli/complete":         {"agents", "store/config"},
	"cli":                  nil,
}

// importProblems compares the rules with the real import graph. actual maps each
// package under src to the module packages it imports; every package needs a rule,
// every rule a package, and no package may import beyond its rule.
func importProblems(rules, actual map[string][]string) []string {
	var problems []string
	for pkg, imported := range actual {
		allowed, known := rules[pkg]
		if !known {
			problems = append(problems, fmt.Sprintf("src/%s has no import rule in scripts/check/main.go", pkg))
			continue
		}
		if allowed == nil {
			continue
		}
		for _, imp := range imported {
			if !slices.Contains(allowed, imp) {
				problems = append(problems, fmt.Sprintf("src/%s imports src/%s, which the import rules do not allow", pkg, imp))
			}
		}
	}
	for pkg := range rules {
		if _, exists := actual[pkg]; !exists {
			problems = append(problems, fmt.Sprintf("the import rules list %s, which is not a package", pkg))
		}
	}
	sort.Strings(problems)
	return problems
}

// checkImports keeps the import graph under src the one src/README.md describes: the
// rules above, including that the reviewers (claude, codex, diffuse) import share, its
// sandbox and its tools and never one another, which the compiler then proves.
func checkImports(root string) error {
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
	if problems := importProblems(imports, actual); len(problems) > 0 {
		return fmt.Errorf("package imports differ from the rules in scripts/check/main.go:\n  %s", strings.Join(problems, "\n  "))
	}
	return nil
}

// nameProblems returns the Go files among names whose base name is not one lowercase
// word: an underscore is allowed only as the _test.go suffix.
func nameProblems(names []string) []string {
	var problems []string
	for _, name := range names {
		base := strings.TrimSuffix(filepath.Base(name), ".go")
		base = strings.TrimSuffix(base, "_test")
		if strings.ContainsAny(base, "_-") || strings.ToLower(base) != base {
			problems = append(problems, name)
		}
	}
	sort.Strings(problems)
	return problems
}

// checkNames keeps Go file names under src one lowercase word (plus _test.go), so the
// folder and the package say what a prefix used to.
func checkNames(root string) error {
	var names []string
	err := filepath.WalkDir(filepath.Join(root, "src"), func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(name, ".go") {
			names = append(names, name)
		}
		return err
	})
	if err != nil {
		return err
	}
	if problems := nameProblems(names); len(problems) > 0 {
		return fmt.Errorf("Go file names under src must be one lowercase word (plus _test.go):\n  %s", strings.Join(problems, "\n  "))
	}
	return nil
}

// main runs the check from the repository root supplied by ./x.
func main() {
	for _, check := range []func(string) error{checkLinks, checkPins, checkLicenses, checkImports, checkNames} {
		if err := check("."); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
