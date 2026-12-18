package capture

import "testing"

func TestGoReferencesDistinguishAliasesAndShadowing(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"go.mod":   {Content: []byte("module example.org/review\n")},
		"lib/a.go": {Content: []byte("package mathlib\nfunc Sum() {}\n")},
		"lib/b.go": {Content: []byte("package mathlib\nfunc run(){ Sum() }\nfunc shadow(Sum func()){ Sum() }\n")},
		"main.go":  {Content: []byte("package main\nimport l \"example.org/review/lib\"\n//line other.go:700\nfunc run(){ l.Sum() }\nfunc shadow(l Other){ l.Sum() }\n")},
		"other.go": {Content: []byte("package main\nimport l \"other.org/lib\"\nfunc other(){ l.Sum() }\n")},
	}})
	r, err := s.Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: "lib/a.go#Sum"})
	if err != nil || len(r.Lines) != 3 || r.Lines[0].Line != 2 || r.Lines[1].Path != "lib/b.go" || r.Lines[1].Line != 2 || r.Lines[2].Path != "main.go" || r.Lines[2].Line != 4 {
		t.Fatalf("references: %+v %v", r, err)
	}
}

func TestPythonReferencesFollowImportedNameOnSelectedRevision(t *testing.T) {
	s := NewSource(Snapshot{BaseFiles: map[string]File{
		"app/math.py":  {Content: []byte("def average(items):\n    return sum(items)/len(items)\n")},
		"app/use.py":   {Content: []byte("from .math import average as mean\nprint(mean(values))\n")},
		"app/other.py": {Content: []byte("from other import average\nprint(average(values))\n")},
	}})
	q := SearchQuery{Side: "base", Mode: "references", Query: "app/math.py#average", Prefix: "app/u", Context: 1}
	r, err := s.Search(t.Context(), q)
	if err != nil || len(r.Lines) != 2 || !r.Lines[1].Match || r.Lines[1].Path != "app/use.py" {
		t.Fatalf("references: %+v %v", r, err)
	}
	q.Side = "head"
	if _, err := s.Search(t.Context(), q); err == nil {
		t.Fatal("used base declaration on head")
	}
}

func TestGoReferencesFindCallsThroughLocalBindings(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"go.mod":   {Content: []byte("module example.org/review\n")},
		"lib/a.go": {Content: []byte("package lib\nfunc Sum() {}\n")},
		"use.go": {Content: []byte(`package caller
import l "example.org/review/lib"
func run() {
	lookup := l.Sum
	{
		lookup := other
		lookup()
	}
	lookup()
}
func change() {
	lookup := l.Sum
	lookup = other
	lookup()
}
`)},
	}})
	r, err := s.Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: "lib/a.go#Sum", Prefix: "use.go"})
	if err != nil || len(r.Lines) != 3 || r.Lines[0].Line != 4 || r.Lines[1].Line != 9 || r.Lines[2].Line != 12 {
		t.Fatalf("references: %+v %v", r, err)
	}
}

func TestGoReferencesStopAtAddressOfLocalBinding(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"index.go": {Content: []byte("package filters\nfunc position() {}\n")},
		"use.go": {Content: []byte(`package filters
func run() {
	var lookup = position
	lookup()
	replace(&lookup)
	lookup()
}
`)},
	}})
	r, err := s.Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: "index.go#position", Prefix: "use.go"})
	if err != nil || len(r.Lines) != 2 || r.Lines[0].Line != 3 || r.Lines[1].Line != 4 {
		t.Fatalf("references: %+v %v", r, err)
	}
}

func TestGoMethodReferencesIncludeInterfaceCallsAndImplementations(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"index.go": {Content: []byte("package x\ntype Index interface{ Find() int }\n")},
		"impl.go":  {Content: []byte("package x\ntype Tree[T any] struct{}\nfunc(t *Tree[T]) Find()int{return 0}\n")},
		"use.go":   {Content: []byte("package x\nfunc Find(){}\nfunc run(i Index)int{return i.Find()}\n")},
	}})
	for _, q := range []string{"index.go#Index.Find", "impl.go#Tree.Find"} {
		r, err := s.Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: q})
		if err != nil || len(r.Lines) != 3 || r.Lines[2].Line != 3 {
			t.Fatalf("%s: %+v %v", q, r, err)
		}
	}
}

func TestGoReferenceThroughForwarder(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"lib.go": {Content: []byte("package x\nfunc result() int{return -1}\nfunc Find()int{return result()}\n")},
		"use.go": {Content: []byte("package x\nfunc run()bool{return Find()>=0}\n")},
	}})
	r, err := s.Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: "lib.go#result", Prefix: "use.go"})
	if err != nil || len(r.Lines) != 1 || r.Lines[0].Line != 2 {
		t.Fatal(r, err)
	}
}
