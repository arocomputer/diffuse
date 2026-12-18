package capture

import "testing"

func TestTypeScriptReferenceFollowsNamedImportAcrossTSX(t *testing.T) {
	s := NewSource(Snapshot{Files: map[string]File{
		"lib/index.ts": {Content: []byte("export const total = (n: number) => n * 2")},
		"app/cart.tsx": {Content: []byte("import {\n total as sum\n} from '../lib/index.js'\n// sum()\nconst sample='sum()'\nreturn <span>{sum(n)}</span>")},
		"app/other.ts": {Content: []byte("import {total} from './other'\ntotal(1)")},
	}})
	r, err := s.Search(t.Context(), SearchQuery{Side: "head", Mode: "references", Query: "lib/index.ts#total", Prefix: "app/"})
	if err != nil || len(r.Lines) != 2 || r.Lines[0].Line != 2 || r.Lines[1].Path != "app/cart.tsx" || r.Lines[1].Line != 6 {
		t.Fatal(r, err)
	}
}
