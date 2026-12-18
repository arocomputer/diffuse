package capture

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// references narrows an identifier search to a particular declaration and its
// direct imports. A matcher is built per file, without loading a live package.
func references(files map[string]File, query string) (func(string, []byte) lineMatcher, error) {
	i := strings.LastIndexByte(query, '#')
	if len(query) > 1024 || i <= 0 || !safePath(query[:i]) || !token.IsIdentifier(query[i+1:]) {
		return nil, fmt.Errorf("references requires path#identifier")
	}
	file, name := query[:i], query[i+1:]
	data := files[file].Content
	if len(data) == 0 || !textSource(data) {
		return nil, fmt.Errorf("declaration file is not admitted text")
	}
	switch path.Ext(file) {
	case ".go":
		return goReferences(files, file, name)
	case ".py":
		return pythonReferences(file, name, data)
	}
	return nil, fmt.Errorf("references supports Go package functions and Python module functions; use symbol for other identifiers")
}

// modulePath finds the closest captured go.mod. Never run go list or resolve
// missing dependencies through the host's module cache.
func modulePath(files map[string]File, dir string) string {
	for base := dir; ; base = path.Dir(base) {
		if mod, ok := files[path.Join(base, "go.mod")]; ok {
			for line := range strings.SplitSeq(string(mod.Content), "\n") {
				parts := strings.Fields(line)
				if len(parts) >= 2 && parts[0] == "module" {
					suffix := strings.TrimPrefix(dir, base+"/")
					if dir == base {
						suffix = ""
					}
					return path.Join(strings.Trim(parts[1], "\""), suffix)
				}
			}
			break
		}
		if base == "." {
			break
		}
	}
	return ""
}

// goReferences uses physical positions and parser scopes to exclude locals,
// unrelated selectors, methods, comments and strings. Build tags are inactive.
func goReferences(files map[string]File, decl, name string) (func(string, []byte) lineMatcher, error) {
	origin, err := parser.ParseFile(token.NewFileSet(), decl, files[decl].Content, parser.SkipObjectResolution)
	if err != nil {
		return nil, fmt.Errorf("cannot parse declaration file; try symbol")
	}
	found := false
	for _, node := range origin.Decls {
		if fn, ok := node.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == name {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("no package function with that name; try symbol")
	}
	dir, pkg := path.Dir(decl), origin.Name.Name
	target := modulePath(files, dir)
	return func(file string, data []byte) lineMatcher {
		if !strings.HasSuffix(file, ".go") || !bytes.Contains(data, []byte(name)) {
			return nil
		}
		fs := token.NewFileSet()
		f, _ := parser.ParseFile(fs, file, data, 0)
		if f == nil {
			return nil
		}
		direct := path.Dir(file) == dir && f.Name.Name == pkg
		aliases := map[string]bool{}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if p != target || target == "" {
				continue
			}
			alias := pkg
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			if alias == "." {
				direct = true
			} else if alias != "_" {
				aliases[alias] = true
			}
		}
		if !direct && len(aliases) == 0 {
			return nil
		}
		lines := map[int]bool{}
		mark := func(id *ast.Ident) { lines[fs.PositionFor(id.Pos(), false).Line-1] = true }
		if direct {
			for _, id := range f.Unresolved {
				if id.Name == name {
					mark(id)
				}
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch v := n.(type) {
			case *ast.Ident:
				if file == decl && v.Name == name && v.Obj != nil && v.Obj.Kind == ast.Fun {
					mark(v)
				}
			case *ast.SelectorExpr:
				if id, ok := v.X.(*ast.Ident); ok && aliases[id.Name] && id.Obj == nil && v.Sel.Name == name {
					mark(v.Sel)
				}
			}
			return true
		})
		return func(index int, _ string) bool { return lines[index] }
	}, nil
}

var pythonWord = regexp.MustCompile(`[\pL\pN_.]+`)

// pythonReferences follows simple direct imports and aliases. Python binding
// is dynamic, so results are candidates for inspection.
func pythonReferences(decl, name string, data []byte) (func(string, []byte) lineMatcher, error) {
	if !regexp.MustCompile(`(?m)^(?:async\s+)?def[ \t]+` + name + `[ \t]*\(`).Match(data) {
		return nil, fmt.Errorf("no module function with that name; try symbol")
	}
	module := strings.ReplaceAll(strings.TrimSuffix(decl, ".py"), "/", ".")
	return func(file string, data []byte) lineMatcher {
		if !strings.HasSuffix(file, ".py") || !bytes.Contains(data, []byte(name)) {
			return nil
		}
		names := map[string]bool{}
		if file == decl {
			names[name] = true
		}
		for line := range strings.SplitSeq(string(data), "\n") {
			line, _, _ = strings.Cut(line, "#")
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			mod := fields[1]
			if mod != module && !(path.Dir(file) == path.Dir(decl) && mod == "."+strings.TrimSuffix(path.Base(decl), ".py")) {
				continue
			}
			alias := ""
			if len(fields) >= 4 && fields[len(fields)-2] == "as" {
				alias = fields[len(fields)-1]
				fields = fields[:len(fields)-2]
			}
			if len(fields) == 4 && fields[0] == "from" && fields[2] == "import" && fields[3] == name {
				if alias == "" {
					alias = name
				}
				names[alias] = true
			}
			if len(fields) == 2 && fields[0] == "import" {
				if alias == "" {
					alias = module
				}
				names[alias+"."+name] = true
			}
		}
		if len(names) == 0 {
			return nil
		}
		return func(_ int, line string) bool {
			for _, word := range pythonWord.FindAllString(line, -1) {
				if names[word] {
					return true
				}
			}
			return false
		}
	}, nil
}
