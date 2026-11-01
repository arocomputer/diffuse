package capture

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestMaterializeThenLoadSourceRoundTripsManifestReadAndSearch(t *testing.T) {
	source := NewSource(Snapshot{
		Files:     map[string]File{"dir/a.go": {Mode: "100755", Content: []byte("head\r\nline two\n")}, "b.bin": {Mode: "100644", Content: []byte("x\x00y")}},
		BaseFiles: map[string]File{"dir/a.go": {Mode: "100644", Content: []byte("base\n")}, "gone.go": {Mode: "100644", Content: []byte("old\n")}},
	})
	directory := t.TempDir()
	if err := source.Materialize(directory); err != nil {
		t.Fatal(err)
	}
	request := report.Request{ChangedFiles: []string{"dir/a.go", "gone.go"}, Lines: []report.ChangedLine{{Path: "dir/a.go", Line: 1, Text: "head\r"}}, ExcludedFiles: []string{".env"}, Instructions: "focus", Guidance: "conventions", Reported: []string{"dir/a.go:1 Old defect"}}
	exclusions := []Exclusion{{Path: ".env", Reason: "sensitive path"}}
	if err := WriteChange(directory, request, exclusions); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSource(directory)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded.Manifest(), source.Manifest()) {
		t.Fatalf("manifest differs: %+v vs %+v", loaded.Manifest(), source.Manifest())
	}
	ctx := context.Background()
	for _, side := range []string{"base", "head"} {
		for _, name := range []string{"dir/a.go", "gone.go"} {
			a, errA := source.Read(ctx, side, name, 1, 200)
			b, errB := loaded.Read(ctx, side, name, 1, 200)
			if !reflect.DeepEqual(a, b) || (errA == nil) != (errB == nil) {
				t.Fatalf("%s %s: %+v %v vs %+v %v", side, name, a, errA, b, errB)
			}
		}
		a, _ := source.Search(ctx, side, "line", "")
		b, _ := loaded.Search(ctx, side, "line", "")
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("%s search: %+v vs %+v", side, a, b)
		}
	}
	loadedRequest, loadedExclusions, err := LoadChange(directory)
	if err != nil || !reflect.DeepEqual(loadedRequest, request) || !reflect.DeepEqual(loadedExclusions, exclusions) {
		t.Fatalf("change: %+v %+v %v", loadedRequest, loadedExclusions, err)
	}
}

func TestLoadSourceRefusesSymlinksSpecialFilesAndOversizedFiles(t *testing.T) {
	ctx := context.Background()
	for name, plant := range map[string]func(dir string) error{
		"symlink": func(dir string) error { return os.Symlink("/etc/hostname", filepath.Join(dir, "head", "link")) },
		"fifo":    func(dir string) error { return syscall.Mkfifo(filepath.Join(dir, "head", "fifo"), 0o600) },
		"oversized": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "head", "big"), make([]byte, maxFileBytes+1), 0o600)
		},
		"side link": func(dir string) error {
			os.RemoveAll(filepath.Join(dir, "base"))
			return os.Symlink(dir, filepath.Join(dir, "base"))
		},
	} {
		t.Run(name, func(t *testing.T) {
			directory := t.TempDir()
			if err := NewSource(Snapshot{Files: map[string]File{"a": {Mode: "100644", Content: []byte("x\n")}}}).Materialize(directory); err != nil {
				t.Fatal(err)
			}
			if err := plant(directory); err != nil {
				t.Fatal(err)
			}
			if loaded, err := LoadSource(directory); err == nil {
				read, _ := loaded.Read(ctx, "head", "a", 1, 1)
				t.Fatalf("loaded a directory with a %s: %+v", name, read)
			}
		})
	}
	if _, _, err := LoadChange(t.TempDir()); err == nil || !strings.Contains(err.Error(), "change.json") {
		t.Fatal("a missing change.json was accepted", err)
	}
}
