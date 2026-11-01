// Command check checks local documentation links and shared toolchain pins.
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
	"strings"
)

var markdownLink = regexp.MustCompile(`!?\[[^\]]*\]\(([^\s)]+)\)`)
var goDirective = regexp.MustCompile(`(?m)^go ([0-9]+\.[0-9]+\.[0-9]+)$`)
var goBuilder = regexp.MustCompile(`(?m)^FROM golang:([0-9]+\.[0-9]+\.[0-9]+)-[^@ ]+@sha256:[a-f0-9]{64} AS build$`)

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

// checkPins keeps the developer version file and native image builder on the
// exact patch release declared in go.mod, avoiding separate CI/local toolchains.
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
	docker, err := os.ReadFile(filepath.Join(root, "Dockerfile"))
	if err != nil {
		return err
	}
	image := goBuilder.FindSubmatch(docker)
	if strings.TrimSpace(string(local)) != string(version[1]) || image == nil || string(image[1]) != string(version[1]) {
		return fmt.Errorf("go.mod, .go-version and the digest-pinned Go builder must agree")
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

// main runs the check from the repository root supplied by ./x.
func main() {
	for _, check := range []func(string) error{checkLinks, checkPins, checkLicenses} {
		if err := check("."); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
