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
	if err := checkLicenses("../.."); err != nil {
		t.Fatal(err)
	}
}

func TestImportRulesAreEnforcedBothWays(t *testing.T) {
	rules := map[string][]string{"core": {}, "engine": {"core", "workspace"}, "cli": nil}
	actual := map[string][]string{"core": {}, "engine": {"core"}, "cli": {"core", "engine"}}
	if problems := importProblems(rules, actual); len(problems) != 0 {
		t.Fatalf("a matching layout must pass: %v", problems)
	}
	actual["core"] = []string{"engine"}
	actual["newpkg"] = []string{}
	delete(actual, "engine")
	problems := strings.Join(importProblems(rules, actual), "\n")
	for _, want := range []string{"src/core imports src/engine", "src/newpkg has no import rule", "list engine, which is not a package"} {
		if !strings.Contains(problems, want) {
			t.Errorf("missing %q in:\n%s", want, problems)
		}
	}
}

func TestTheRealImportsFollowTheRules(t *testing.T) {
	if err := checkImports("../.."); err != nil {
		t.Fatal(err)
	}
}

func TestFileNamesAreOneLowercaseWord(t *testing.T) {
	problems := nameProblems([]string{"src/a/review.go", "src/a/review_test.go", "src/a/cmd_review.go", "src/a/Review.go", "src/a/tools-json.go"})
	if strings.Join(problems, " ") != "src/a/Review.go src/a/cmd_review.go src/a/tools-json.go" {
		t.Fatalf("problems = %v", problems)
	}
	if err := checkNames("../.."); err != nil {
		t.Fatal(err)
	}
}

func TestAgentFilesNameTheirFrontMatter(t *testing.T) {
	root := t.TempDir()
	skill := filepath.Join(root, ".opencode", "skills", "check")
	if err := os.MkdirAll(skill, 0700); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(skill, "SKILL.md")
	if err := os.WriteFile(page, []byte("---\nname: check\ndescription: Check things.\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	commands := filepath.Join(root, ".opencode", "commands")
	if err := os.MkdirAll(commands, 0700); err != nil {
		t.Fatal(err)
	}
	command := filepath.Join(commands, "review.md")
	if err := os.WriteFile(command, []byte("---\ndescription: Review things.\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkAgentFiles(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("---\nname: other\ndescription: Check things.\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkAgentFiles(root); err == nil {
		t.Fatal("accepted a skill whose name differs from its folder")
	}
	if err := os.WriteFile(page, []byte("---\nname: check\ndescription: Check things.\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(command, []byte("---\nname: review\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkAgentFiles(root); err == nil {
		t.Fatal("accepted a command without a description")
	}
}
