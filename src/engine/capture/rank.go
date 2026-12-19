package capture

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

var declaration = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?(?:function|const|let|class|interface|type)\s+([a-zA-Z_$][\w$]*)`)

type subject struct {
	file, name string
	removed    bool
}

func (s *Source) subjects(ctx context.Context, lines []report.ChangedLine) []subject {
	var found []subject
	left := 2 << 20
	for len(lines) > 0 && len(found) < 12 && ctx.Err() == nil {
		name := lines[0].Path
		n := 1
		for n < len(lines) && lines[n].Path == name {
			n++
		}
		edits := lines[:n]
		lines = lines[n:]
		for _, removed := range []bool{false, true} {
			var rows []int
			for _, edit := range edits {
				if edit.Removed == removed {
					rows = append(rows, edit.Line)
				}
			}
			if len(rows) == 0 {
				continue
			}
			slices.Sort(rows)
			files := s.head
			if removed {
				files = s.base
			}
			data := files[name].Content
			if len(data) > 256<<10 || len(data) > left {
				continue
			}
			left -= len(data)
			add := func(id string) {
				if len(id) < 2 || len(id) > 128 || len(found) >= 12 {
					return
				}
				for _, r := range found {
					if r.file == name && r.name == id {
						return
					}
				}
				found = append(found, subject{name, id, removed})
			}
			switch path.Ext(name) {
			case ".go":
				fs := token.NewFileSet()
				f, err := parser.ParseFile(fs, name, data, parser.SkipObjectResolution)
				if err != nil {
					continue
				}
				touched := func(d ast.Node) bool {
					start, end := fs.PositionFor(d.Pos(), false).Line, fs.PositionFor(d.End(), false).Line
					at, _ := slices.BinarySearch(rows, start)
					return at < len(rows) && rows[at] <= end
				}
				for _, d := range f.Decls {
					if !touched(d) {
						continue
					}
					switch d := d.(type) {
					case *ast.FuncDecl:
						id := d.Name.Name
						if d.Recv != nil && len(d.Recv.List) > 0 {
							id = receiverName(d.Recv.List[0].Type) + "." + id
						}
						add(id)
					case *ast.GenDecl:
						for _, node := range d.Specs {
							if t, ok := node.(*ast.TypeSpec); ok && touched(t) {
								if iface, ok := t.Type.(*ast.InterfaceType); ok {
									for _, member := range iface.Methods.List {
										if len(member.Names) == 1 && touched(member) {
											add(t.Name.Name + "." + member.Names[0].Name)
										}
									}
								}
								add(t.Name.Name)
							}
						}
					}
				}
			case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts", ".py":
				id := ""
				var py pythonScope
				i := 0
				for raw := range bytes.Lines(data) {
					i++
					if path.Ext(name) == ".py" {
						id = py.binding(raw)
					} else if match := declaration.FindSubmatch(raw); match != nil {
						id = string(match[1])
					}
					if _, ok := slices.BinarySearch(rows, i); ok {
						add(id)
					}
				}
			}
		}
	}
	return found
}

type location struct {
	path           string
	line, priority int
	reason         string
}

// Rank returns navigation candidates only. Search remains authoritative for
// discovery when a symbol or file falls outside the local analysis budget.
func (s *Source) Rank(ctx context.Context, lines []report.ChangedLine) []string {
	var groups [][]location
	changed := map[string]bool{}
	for _, l := range lines {
		changed[l.Path] = true
	}
	subjects := s.subjects(ctx, lines)
	if len(subjects) == 0 {
		return nil
	}
	for _, sym := range subjects {
		files := s.head
		if sym.removed {
			files = maps.Clone(s.head)
			files[sym.file] = s.base[sym.file]
		}
		resolve, _ := references(files, sym.file+"#"+sym.name)
		id := sym.name
		if _, method, ok := strings.Cut(id, "."); ok {
			id = method
		}
		site := regexp.MustCompile(`(?:^|[^\pL\pN_$])` + regexp.QuoteMeta(id) + `(?:$|[^\pL\pN_$])`)
		var matches []location
		left := (8 << 20) / len(subjects)
		for _, e := range s.index["head"] {
			if ctx.Err() != nil {
				return nil
			}
			if changed[e.Path] || !e.Text || e.Bytes > 256<<10 {
				continue
			}
			data := s.head[e.Path].Content
			mayAlias := scriptStem(sym.file) != sym.file && scriptStem(e.Path) != e.Path && bytes.Contains(data, []byte("import"))
			if !mayAlias && !bytes.Contains(data, []byte(id)) {
				continue
			}
			if e.Bytes > left {
				continue
			}
			left -= e.Bytes
			var resolved lineMatcher
			if resolve != nil {
				resolved = resolve(e.Path, data)
			}
			test := strings.HasSuffix(e.Path, "_test.go") || strings.Contains(e.Path, ".test.") || strings.Contains(e.Path, ".spec.") || strings.HasPrefix(path.Base(e.Path), "test_") || strings.HasSuffix(e.Path, "_test.py")
			doc := slices.Contains([]string{".md", ".json", ".yaml", ".yml", ".toml", ".rst"}, path.Ext(e.Path))
			best := location{priority: 6}
			i := 0
			for row := range bytes.Lines(data) {
				i++
				bound := resolved != nil && resolved(i-1, row)
				if !bound && !site.Match(row) {
					continue
				}
				use := strings.TrimSpace(string(row))
				if strings.HasPrefix(use, "import ") || strings.HasPrefix(use, "from ") {
					continue
				}

				priority := 5
				switch {
				case doc:
					priority = 4
				case test:
					priority = 3
				case strings.HasPrefix(use, "func ") && strings.Contains(use, " "+id+"(") || strings.HasPrefix(use, "interface ") || strings.HasPrefix(use, "class "):
					if bound {
						priority = 1
					} else {
						priority = 5
					}
				case bound && strings.Contains(use, "("):
					priority = 0
				case bound || resolve == nil || strings.HasPrefix(e.Path, "@linked/"):
					priority = 2
				default:
					continue
				}
				if priority < best.priority {
					reason := []string{"caller", "implementation", "consumer", "test", "contract", "similar"}[priority]
					best = location{e.Path, i, priority, reason + " " + sym.name}
				}
				if priority == 0 {
					break
				}
			}
			if best.line != 0 {
				matches = append(matches, best)
			}
		}
		slices.SortStableFunc(matches, func(a, b location) int { return a.priority - b.priority })
		groups = append(groups, matches)
	}
	var hints []string
	seen := map[string]bool{}
	for round := 0; len(hints) < 48; round++ {
		more := false
		for _, group := range groups {
			if round >= len(group) {
				continue
			}
			more = true
			hit := group[round]
			if !seen[hit.path] && len(hints) < 48 {
				hints = append(hints, fmt.Sprintf("%s:%d · %s", hit.path, hit.line, hit.reason))
				seen[hit.path] = true
			}
		}
		if !more {
			break
		}
	}
	return hints
}
