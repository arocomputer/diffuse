package capture

import (
	"fmt"
	"strings"
	"testing"
)

// BenchmarkDiscovery exercises repeated path pages over one admitted tree.
func BenchmarkDiscovery(b *testing.B) {
	files := map[string]File{}
	data := []byte(strings.Repeat("line\n", 2000))
	for i := range 1500 {
		files[fmt.Sprintf("pkg/%04d.go", i)] = File{Content: data}
	}
	src := NewSource(Snapshot{Files: files})
	q := SearchQuery{Mode: "paths", Side: "head", Offset: 1400}
	b.ReportAllocs()
	for b.Loop() {
		result, err := src.Search(b.Context(), q)
		if err != nil || len(result.Paths) != 50 {
			b.Fatal(err)
		}
	}
}

// BenchmarkUnchangedTree measures freezing and indexing shared base/head bytes.
func BenchmarkUnchangedTree(b *testing.B) {
	files := map[string]File{}
	data := []byte(strings.Repeat("line\n", 2000))
	for i := range 500 {
		files[fmt.Sprintf("pkg/%04d.go", i)] = File{Content: data}
	}
	snapshot := Snapshot{Files: files, BaseFiles: files}
	b.ReportAllocs()
	for b.Loop() {
		if len(NewSource(snapshot).Manifest()) != 1000 {
			b.Fatal("lost paths")
		}
	}
}
