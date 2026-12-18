package capture

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"
)

func goMethods(origin *ast.File, decl, receiver, name string) (func(string, []byte) lineMatcher, error) {
	found := false
	for _, node := range origin.Decls {
		switch d := node.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil && len(d.Recv.List) > 0 && d.Name.Name == name && receiverName(d.Recv.List[0].Type) == receiver {
				found = true
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				typ, ok := spec.(*ast.TypeSpec)
				if !ok || typ.Name.Name != receiver {
					continue
				}
				if iface, ok := typ.Type.(*ast.InterfaceType); ok {
					for _, field := range iface.Methods.List {
						if len(field.Names) == 1 && field.Names[0].Name == name {
							found = true
						}
					}
				}
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("no such method or interface member; try symbol")
	}
	return func(file string, data []byte) lineMatcher {
		if !strings.HasSuffix(file, ".go") || !bytes.Contains(data, []byte(name)) || !token.IsExported(name) && path.Dir(file) != path.Dir(decl) {
			return nil
		}
		fs := token.NewFileSet()
		f, _ := parser.ParseFile(fs, file, data, 0)
		if f == nil {
			return nil
		}
		lines := map[int]bool{}
		mark := func(id *ast.Ident) { lines[fs.PositionFor(id.Pos(), false).Line-1] = true }
		markGoUses(f, func(expr ast.Expr) bool {
			sel, ok := ast.Unparen(expr).(*ast.SelectorExpr)
			return ok && sel.Sel.Name == name
		}, mark)
		for n := range ast.Preorder(f) {
			switch d := n.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil && d.Name.Name == name {
					mark(d.Name)
				}
			case *ast.InterfaceType:
				for _, field := range d.Methods.List {
					if len(field.Names) == 1 && field.Names[0].Name == name {
						mark(field.Names[0])
					}
				}
			}
		}
		return func(i int, _ string) bool { return lines[i] }
	}, nil
}

func receiverName(expr ast.Expr) string {
	switch x := ast.Unparen(expr).(type) {
	case *ast.Ident:
		return x.Name
	case *ast.StarExpr:
		return receiverName(x.X)
	case *ast.IndexExpr:
		return receiverName(x.X)
	case *ast.IndexListExpr:
		return receiverName(x.X)
	}
	return ""
}

func goWrappers(f *ast.File, name string) map[string]bool {
	names := map[string]bool{name: true}
	for _, node := range f.Decls {
		fn, ok := node.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || len(fn.Body.List) != 1 {
			continue
		}
		ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 {
			continue
		}
		call, ok := ret.Results[0].(*ast.CallExpr)
		if !ok {
			continue
		}
		if id, ok := call.Fun.(*ast.Ident); ok && id.Name == name && id.Obj != nil && id.Obj.Kind == ast.Fun {
			names[fn.Name.Name] = true
		}
	}
	return names
}
