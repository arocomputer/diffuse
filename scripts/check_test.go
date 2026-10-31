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
		"Dockerfile":  "FROM golang:1.27.3-trixie@sha256:" + strings.Repeat("a", 64) + " AS build\n",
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
