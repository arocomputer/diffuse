package capture

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/arocomputer/diffuse/src/engine/report"
)

func TestRankTracesEmptyResultContract(t *testing.T) {
	for _, normalize := range []string{"", "if rows==nil {rows=[]int{}};"} {
		files := map[string]File{
			"api/search.go":       {Content: []byte("package api\nfunc Search() []int {\n return nil\n}")},
			"api/handler.go":      {Content: []byte("package api\nfunc Serve(){\nrows:=Search()\n" + normalize + "encode(rows)\n}")},
			"api/handler_test.go": {Content: []byte("package api\nfunc TestEmpty(){assert(Search())}")},
			"docs/api.md":         {Content: []byte("Search must always return an array.")},
			"other/run.go":        {Content: []byte("package other\nfunc run(){Search()}")},
		}
		for i := range 300 {
			files[fmt.Sprintf("docs/noise%d.md", i)] = File{Content: []byte("unrelated")}
		}
		s := NewSource(Snapshot{Files: files})
		got := s.Rank(t.Context(), []report.ChangedLine{{Path: "api/search.go", Line: 3}})
		if len(got) != 3 || !strings.HasPrefix(got[0], "api/handler.go:3") || !strings.Contains(got[1], "test") || !strings.Contains(got[2], "docs/api.md") {
			t.Fatal(got)
		}
	}
}

func TestReferencesAcrossLanguageBoundaries(t *testing.T) {
	cases := []struct {
		query, path string
		source      map[string]string
		want        []int
	}{
		{"lib.ts#price", "use.js", map[string]string{
			"lib.ts":   "export default function price() {}",
			"index.js": "export {default as quote} from './lib.js'",
			"use.js":   "import {quote as cost} from './index'\ncost()\n// cost()\nfunction inner(cost) { cost() }\ncost()",
		}, []int{1, 2, 5}},
		{"pkg/item.py#Item.save", "pkg/api/use.py", map[string]string{
			"pkg/item.py":    "class Item:\n    def save(self): pass",
			"pkg/api/use.py": "from ..item import Item as Row\nrow = Row()\nrow.save()\nrow = other\nrow.save()",
		}, []int{3}},
		{"item.go#Item.Save", "use.go", map[string]string{
			"item.go": "package api\ntype Item struct{}\nfunc (s Item) Save(){}",
			"use.go":  "package api\ntype Other struct{}\nfunc ignored(x Other){ x.Save() }\nfunc retain(x Item){ x.Save() }",
		}, []int{4}},
		{"api/types.go#Response", "client.go", map[string]string{
			"go.mod":       "module example",
			"api/types.go": "package api\ntype Response struct{}",
			"client.go":    "package client\nimport a \"example/api\"\nfunc parse(input a.Response) {}",
		}, []int{3}},
	}
	for _, tc := range cases {
		files := map[string]File{}
		for p, src := range tc.source {
			files[p] = File{Content: []byte(src)}
		}
		got, err := NewSource(Snapshot{Files: files}).Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: tc.query, Prefix: tc.path})
		if err != nil {
			t.Fatal(err)
		}
		var lines []int
		for _, l := range got.Lines {
			lines = append(lines, l.Line)
		}
		if !slices.Equal(lines, tc.want) {
			t.Errorf("%s: %v", tc.query, got)
		}
	}
}

func TestRankFollowsChangedMethods(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"api.go":   {Content: []byte("package api\ntype Reader interface {\n Read() error\n}")},
		"impl.go":  {Content: []byte("package api\nfunc (r Disk) Read() error { return nil }")},
		"items.py": {Content: []byte("class Other: pass\nclass Item:\n    def save(self):\n        return self.id")},
		"use.py":   {Content: []byte("from items import Item as Row\nx = Row()\nx.save()")},
	}})
	got := s.Rank(t.Context(), []report.ChangedLine{{Path: "api.go", Line: 3}, {Path: "items.py", Line: 4}})
	if !slices.Contains(got, "impl.go:2 · implementation Reader.Read") || !slices.Contains(got, "use.py:3 · caller Item.save") {
		t.Fatal(got)
	}
	if _, err := s.Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: "items.py#Other.save"}); err == nil {
		t.Fatal("accepted a method from a different class")
	}
}
