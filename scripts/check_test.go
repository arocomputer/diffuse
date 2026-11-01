package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissingLocalLinksFailWithoutFetchingExternalLinks(t *testing.T) {
	root := t.TempDir()
	doc := filepath.Join(root, "README.md")
	if err := os.WriteFile(doc, []byte("[external](https://example.invalid/not-fetched)\n[local](missing.md#future)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkLinks(root); err == nil {
		t.Fatal("accepted missing local documentation")
	}
	if err := os.WriteFile(filepath.Join(root, "missing.md"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkLinks(root); err != nil {
		t.Fatal(err)
	}
}

func TestToolchainPinDriftFails(t *testing.T) {
	root := t.TempDir()
	for name, text := range map[string]string{
		"go.mod":      "module example.invalid/fixture\n\ngo 1.27.3\n",
		".go-version": "1.27.3\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkPins(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".go-version"), []byte("1.27.2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkPins(root); err == nil {
		t.Fatal("accepted toolchain drift")
	}
}

func TestClassifyLicenseRecognizesPermissiveTextsAndRejectsOthers(t *testing.T) {
	for want, text := range map[string]string{
		"MIT":          "Permission is hereby granted, free of charge, to any person obtaining a copy",
		"Apache-2.0":   "Apache License\n Version 2.0, January 2004",
		"BSD-3-Clause": "Redistribution and use in source and binary forms, with or without\n... Neither the name of the copyright holder",
		"BSD-2-Clause": "Redistribution and use in source and binary forms, with or without",
		"ISC":          "Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted",
		"":             "GNU GENERAL PUBLIC LICENSE Version 3",
	} {
		if got := classifyLicense(text); got != want {
			t.Errorf("classifyLicense(%q) = %q, want %q", text, got, want)
		}
	}
	if allowedLicenses[""] {
		t.Fatal("an unrecognized license must not be allowed")
	}
}

func TestEveryBuiltDependencyHasAnAllowedLicense(t *testing.T) {
	if err := checkLicenses(".."); err != nil {
		t.Fatal(err)
	}
}

func TestLayeringIsReadFromTheREADMEAndEnforced(t *testing.T) {
	layers := readLayers("| `core` | owns | none |\n| `engine` | owns | `core`, `workspace` |\n| `cli` | owns | all of the above |\n")
	if len(layers["core"]) != 0 || layers["core"] == nil || len(layers["engine"]) != 2 || layers["cli"] != nil {
		t.Fatalf("parsed = %#v", layers)
	}
	actual := map[string][]string{"core": {}, "engine": {"core"}, "cli": {"core", "engine"}}
	if problems := layerProblems(layers, actual); len(problems) != 0 {
		t.Fatalf("a matching layout must pass: %v", problems)
	}
	actual["core"] = []string{"engine"}
	actual["newpkg"] = []string{}
	delete(actual, "engine")
	problems := strings.Join(layerProblems(layers, actual), "\n")
	for _, want := range []string{"src/core imports src/engine", "src/newpkg has no row", "lists engine, which is not a package"} {
		if !strings.Contains(problems, want) {
			t.Errorf("missing %q in:\n%s", want, problems)
		}
	}
}

func TestTheRealLayeringMatchesTheREADME(t *testing.T) {
	if err := checkLayers(".."); err != nil {
		t.Fatal(err)
	}
}

func TestReviewersMayShareFilesButNotEachOthersIdentifiers(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"sandbox.go":       "package agents\n\nfunc shared() {}\n",
		"diffuse_chat.go":  "package agents\n\nconst reminder = 1\n\nfunc loop() { shared(); helper() }\n\nfunc helper() {}\n",
		"vendor.go":        "package agents\n\nfunc run() { shared(); var reminder int; _ = reminder }\n",
		"claude_prompt.go": "package agents\n\nfunc prompt() int { helper(); return reminder }\n",
		"select.go":        "package agents\n\nfunc Open() { loop(); run(); prompt() }\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	problems, err := reviewerProblems(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude_prompt.go uses helper, which belongs to the diffuse reviewer", "claude_prompt.go uses reminder, which belongs to the diffuse reviewer"}
	if strings.Join(problems, "\n") != strings.Join(want, "\n") {
		t.Fatalf("problems = %q, want %q", problems, want)
	}
}

func TestTheRealReviewersAreIndependent(t *testing.T) {
	if err := checkReviewers(".."); err != nil {
		t.Fatal(err)
	}
}
