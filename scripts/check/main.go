// Command check validates documentation links, dependencies and source layout.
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

// checkLinks checks inline links to local files, ignoring URL fragments.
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

var allowedLicenses = map[string]bool{"MIT": true, "BSD-2-Clause": true, "BSD-3-Clause": true, "ISC": true, "Apache-2.0": true}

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

func moduleLicense(dir string) string {
	for _, name := range []string{"LICENSE", "LICENSE.md", "LICENSE.txt", "COPYING", "LICENCE"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			return classifyLicense(string(data))
		}
	}
	return ""
}

// checkLicenses verifies licenses for modules that supply built packages.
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

// imports defines the allowed dependencies between application packages.
var imports = map[string][]string{
	"engine/report":  {},
	"engine/capture": {"engine/report"},
	"engine":         {"engine/report", "engine/capture"},
	"harness/tools":  {"engine/report", "engine/capture", "store/home"},
	"harness":        {"harness/tools", "engine", "engine/report", "engine/capture", "store/config"},
	"store/home":     {},
	"store/config":   {"store/home"},
	"store/sessions": {"store/home", "engine", "engine/capture", "engine/report"},
	"publish/github": {"engine", "engine/report"},
	"cli/term":       {},
	"cli/review":     {"runner", "store/home", "cli/term", "cli/manage", "harness", "engine", "engine/report", "engine/capture", "publish/github", "store/config", "store/sessions"},
	"cli/manage":     {"engine/capture", "store/sessions", "runner", "cli/service", "cli/term", "harness", "store/config", "store/home"},
	"cli/watch":      {"cli/review", "cli/term", "store/home", "store/config", "runner", "cli/service"},
	"cli/service":    {"store/home"},
	"runner":         {"store/home", "engine", "engine/report", "publish/github"},
	"cli/complete":   {"store/config"},
	"cli":            nil,
}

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

var skillName = regexp.MustCompile(`(?m)^name: (.+)$`)
var agentDescription = regexp.MustCompile(`(?m)^description: .+$`)

func checkAgentFiles(root string) error {
	skills := filepath.Join(root, ".opencode", "skills")
	entries, err := os.ReadDir(skills)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(skills, entry.Name(), "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		name := skillName.FindSubmatch(data)
		if name == nil || strings.TrimSpace(string(name[1])) != entry.Name() {
			return fmt.Errorf("%s: name must match its folder", path)
		}
		if !agentDescription.Match(data) {
			return fmt.Errorf("%s: missing description", path)
		}
	}
	commands := filepath.Join(root, ".opencode", "commands")
	files, err := os.ReadDir(commands)
	if err != nil {
		return err
	}
	for _, entry := range files {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(commands, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !agentDescription.Match(data) {
			return fmt.Errorf("%s: missing description", path)
		}
	}
	return nil
}

func main() {
	for _, check := range []func(string) error{checkLinks, checkPins, checkLicenses, checkImports, checkNames, checkAgentFiles} {
		if err := check("."); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
