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
