package capture

import (
	"context"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strings"

	"github.com/arocomputer/diffuse/src/engine/report"
)

const (
	leadBudget = 3 << 10
	maxLead    = 384
)

type edits struct {
	added, gaps []int
	removed     int
}

type goSymbol struct{ dir, pkg, name string }

type lead struct {
	symbol goSymbol
	text   string
}

type fieldUse struct {
	path     string
	line     int
	selector string
	code     []byte
}

type leadIndex struct {
	branches, leads []lead
	callers, tests  map[goSymbol]string
	writes          map[string]fieldUse
	guards          []fieldUse
}

// GoLeads suggests head locations to inspect. Matching field names across
// files are candidates only. These hints never establish review evidence.
func (s *Source) GoLeads(ctx context.Context, lines []report.ChangedLine) []string {
	changes, files := s.goEdits(lines)
	idx := leadIndex{callers: map[goSymbol]string{}, tests: map[goSymbol]string{}, writes: map[string]fieldUse{}}
	budget := 2 << 20
	for _, name := range files {
		if ctx.Err() != nil {
			return nil
		}
		data := s.head[name].Content
		if len(name) > maxLead || len(data) > 256<<10 || len(data) > budget || !textSource(data) {
			continue
		}
		budget -= len(data)
		fs := token.NewFileSet()
		f, err := parser.ParseFile(fs, name, data, 0)
		if err != nil {
			continue
		}
		idx.inspect(name, data, fs, f, changes[name])
	}
	var out []string
	left := leadBudget - 2
	add := func(text string) {
		if len(text) > maxLead || len(text) > left {
			return
		}
		encoded, _ := json.Marshal(text)
		if len(encoded)+1 <= left {
			left -= len(encoded) + 1
			out = append(out, text)
		}
	}
	for _, g := range idx.guards {
		if len(out) >= 3 {
			break
		}
		w, ok := idx.writes[g.selector]
		if !ok || w.path == "" || w.path == g.path || len(w.code)+len(g.code) > maxLead {
			continue
		}
		_, field, _ := strings.Cut(g.selector, ".")
		if !token.IsExported(field) && path.Dir(g.path) != path.Dir(w.path) {
			continue
		}
		add(fmt.Sprintf("write %s:%d %s → possible guard %s:%d %s", w.path, w.line, w.code, g.path, g.line, g.code))
		delete(idx.writes, g.selector)
	}
	for _, l := range append(idx.branches, idx.leads...) {
		text := l.text
		if c := idx.callers[l.symbol]; c != "" {
			text += " caller " + c
		}
		if c := idx.tests[l.symbol]; c != "" {
			text += " test " + c
		}
		add(text)
	}
	return out
}

func (s *Source) goEdits(lines []report.ChangedLine) (map[string]*edits, []string) {
	changes := map[string]*edits{}
	dirs := map[string]bool{}
	for _, row := range lines {
		if !strings.HasSuffix(row.Path, ".go") || !s.HasHead(row.Path) {
			continue
		}
		e := changes[row.Path]
		if e == nil {
			e = &edits{}
			changes[row.Path] = e
			dirs[path.Dir(row.Path)] = true
		}
		if row.Removed {
			headOffset := len(e.added) - e.removed
			gap := row.Line + headOffset
			if len(e.gaps) == 0 || e.gaps[len(e.gaps)-1] != gap {
				e.gaps = append(e.gaps, gap)
			}
			e.removed++
		} else {
			e.added = append(e.added, row.Line)
		}
	}
	if len(changes) == 0 {
		return nil, nil
	}
	var changed, siblings []string
	for name := range s.head {
		if !strings.HasSuffix(name, ".go") || !dirs[path.Dir(name)] {
			continue
		}
		if changes[name] != nil {
			changed = append(changed, name)
		} else {
			siblings = append(siblings, name)
		}
	}
	slices.Sort(changed)
	slices.Sort(siblings)
	return changes, append(changed, siblings...)
}

func (idx *leadIndex) inspect(name string, data []byte, fs *token.FileSet, f *ast.File, e *edits) {
	file := fs.File(f.Pos())
	line := func(pos token.Pos) int { return file.PositionFor(pos, false).Line }
	dir := path.Dir(name)
	test := strings.HasSuffix(name, "_test.go")
	var added, gaps []int
	if e != nil {
		added, gaps = e.added, e.gaps
		slices.Sort(added)
		slices.Sort(gaps)
	}
	field := func(n ast.Node) (fieldUse, bool) {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return fieldUse{}, false
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Obj == nil || id.Obj.Kind != ast.Var {
			return fieldUse{}, false
		}
		return fieldUse{path: name, line: line(sel.Sel.Pos()), selector: id.Name + "." + sel.Sel.Name}, true
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		start, end := line(fn.Pos()), line(fn.End())
		i, _ := slices.BinarySearch(added, start)
		j, _ := slices.BinarySearch(gaps, start+1)
		active := !test && (i < len(added) && added[i] <= end || j < len(gaps) && gaps[j] <= end)
		var checks, returns []int
		var branch, fallback string
		var closureEnd token.Pos
		switches := 0
		for node := range ast.Preorder(fn.Body) {
			switch n := node.(type) {
			case *ast.FuncLit:
				closureEnd = max(closureEnd, n.End())
			case *ast.CallExpr:
				id, ok := ast.Unparen(n.Fun).(*ast.Ident)
				if !ok || id.Name == fn.Name.Name || id.Obj != nil && id.Obj.Kind != ast.Fun {
					continue
				}
				refs := idx.callers
				if test {
					refs = idx.tests
				}
				k := goSymbol{dir, f.Name.Name, id.Name}
				if refs[k] == "" {
					refs[k] = fmt.Sprintf("%s:%d", name, line(id.Pos()))
				}
			case *ast.AssignStmt:
				if !active {
					continue
				}
				for _, lhs := range n.Lhs {
					w, ok := field(lhs)
					if !ok {
						continue
					}
					if _, addedHere := slices.BinarySearch(added, w.line); !addedHere {
						continue
					}
					if _, seen := idx.writes[w.selector]; seen {
						idx.writes[w.selector] = fieldUse{}
					} else {
						w.code = data[file.Offset(n.Pos()):file.Offset(n.End())]
						idx.writes[w.selector] = w
					}
				}
			case *ast.IfStmt:
				if !test && n.Cond.End()-n.Pos() <= maxLead {
					for x := range ast.Preorder(n.Cond) {
						if _, closure := x.(*ast.FuncLit); closure {
							break
						}
						if g, ok := field(x); ok {
							g.code = data[file.Offset(n.Pos()):file.Offset(n.Cond.End())]
							idx.guards = append(idx.guards, g)
						}
					}
				}
				if active && fallback == "" && n.Pos() > closureEnd && fn.Recv == nil {
					if ret := nilOnError(n); ret != nil {
						cond, exit := line(n.Cond.Pos()), line(ret.Pos())
						_, changedGuard := slices.BinarySearch(added, cond)
						_, changedReturn := slices.BinarySearch(added, exit)
						if changedGuard || changedReturn {
							fallback = fmt.Sprintf(" error at %d → return nil at %d", cond, exit)
						}
					}
				}
				if active && len(checks) < 3 {
					checks = append(checks, line(n.Pos()))
				}
			case *ast.ReturnStmt:
				if active && len(returns) < 3 {
					if j, _ := slices.BinarySearch(added, line(n.Pos())); j < len(added) && added[j] <= line(n.End()) {
						returns = append(returns, line(n.Pos()))
					}
				}
			case *ast.SwitchStmt:
				if active && branch == "" && switches < 4 {
					switches++
					branch = unevenSwitchInput(file, fn, n)
				}
			}
		}
		if !active {
			continue
		}
		label := fn.Name.Name
		if fn.Recv != nil && len(fn.Recv.List) > 0 {
			label = receiverName(fn.Recv.List[0].Type) + "." + label
		}
		text := fmt.Sprintf("%s:%d-%d %s", name, start, end, label)
		if i < len(added) && added[i] <= line(fn.Type.End()) {
			text += " signature"
		}
		if len(returns) > 0 {
			text += fmt.Sprint(" returns", returns)
		}
		if len(checks) > 0 {
			text += fmt.Sprint(" if", checks)
		}
		l := lead{goSymbol{dir, f.Name.Name, label}, text + branch + fallback}
		if branch != "" || fallback != "" {
			idx.branches = append(idx.branches, l)
		} else {
			idx.leads = append(idx.leads, l)
		}
	}
}

func nilOnError(stmt *ast.IfStmt) *ast.ReturnStmt {
	cond, ok := ast.Unparen(stmt.Cond).(*ast.BinaryExpr)
	if !ok || cond.Op != token.NEQ || len(stmt.Body.List) == 0 {
		return nil
	}
	id, ok := ast.Unparen(cond.X).(*ast.Ident)
	if !ok || (id.Name != "err" && !strings.HasSuffix(id.Name, "Err")) || !isNilIdent(cond.Y) {
		return nil
	}
	ret, ok := stmt.Body.List[len(stmt.Body.List)-1].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 || !isNilIdent(ret.Results[0]) {
		return nil
	}
	return ret
}

func isNilIdent(expr ast.Expr) bool {
	id, ok := ast.Unparen(expr).(*ast.Ident)
	return ok && id.Name == "nil" && id.Obj == nil
}

func unevenSwitchInput(fs *token.File, fn *ast.FuncDecl, sw *ast.SwitchStmt) string {
	if len(sw.Body.List) < 2 || len(sw.Body.List) > 12 {
		return ""
	}
	uses := map[*ast.Object][]int{}
	for _, field := range fn.Type.Params.List {
		for _, id := range field.Names {
			if id.Obj != nil {
				uses[id.Obj] = nil
			}
		}
	}
	prev := 0
	for _, stmt := range sw.Body.List {
		arm := stmt.(*ast.CaseClause)
		row := fs.PositionFor(arm.Pos(), false).Line
		if row == prev {
			return ""
		}
		prev = row
		for _, body := range arm.Body {
			for n := range ast.Preorder(body) {
				id, ok := n.(*ast.Ident)
				if !ok {
					continue
				}
				if rows, param := uses[id.Obj]; param && !slices.Contains(rows, row) {
					uses[id.Obj] = append(rows, row)
				}
			}
		}
	}
	for _, field := range fn.Type.Params.List {
		for _, id := range field.Names {
			if rows := uses[id.Obj]; len(rows) > 0 && len(rows) < len(sw.Body.List) {
				var missing []string
				for _, stmt := range sw.Body.List {
					arm := stmt.(*ast.CaseClause)
					row := fs.PositionFor(arm.Pos(), false).Line
					if slices.Contains(rows, row) {
						continue
					}
					label := fmt.Sprint(row)
					if len(arm.List) == 0 {
						label += " default"
					} else if lit, ok := arm.List[0].(*ast.BasicLit); ok && len(arm.List) == 1 && len(lit.Value) <= 40 {
						label += " case " + lit.Value
					}
					missing = append(missing, label)
				}
				return fmt.Sprintf(" compare case lines: %s used %v, absent %v", id.Name, rows, missing)
			}
		}
	}
	return ""
}
