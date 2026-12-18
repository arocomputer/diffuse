package capture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
)

// CallerLine requires a nonblank line and, in Go, an expression in a body
// or initializer. The reviewer still needs to establish reachability.
func (f File) CallerLine(name string, n int) bool {
	line, ok := f.Line(n)
	if !ok || strings.TrimSpace(line) == "" {
		return false
	}
	if !strings.HasSuffix(name, ".go") {
		return true
	}
	fs := token.NewFileSet()
	file, err := parser.ParseFile(fs, name, f.Content, parser.SkipObjectResolution)
	if err != nil {
		return false
	}
	row := func(p token.Pos) int { return fs.PositionFor(p, false).Line }
	contains := func(node ast.Node) bool {
		for x := range ast.Preorder(node) {
			if _, ok := x.(ast.Expr); ok && row(x.Pos()) == n {
				return true
			}
		}
		return false
	}
	for _, decl := range file.Decls {
		if n < row(decl.Pos()) || n > row(decl.End()) {
			continue
		}
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body != nil && contains(d.Body) {
				return true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok {
					for _, value := range v.Values {
						if contains(value) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// HasCaller checks a citation against the frozen head.
func (s *Source) HasCaller(name string, n int) bool { return s.head[name].CallerLine(name, n) }
