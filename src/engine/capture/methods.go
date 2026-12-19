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
	var signature *ast.FuncType
	abstract := false
	for _, node := range origin.Decls {
		switch d := node.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil && len(d.Recv.List) > 0 && d.Name.Name == name && receiverName(d.Recv.List[0].Type) == receiver {
				signature = d.Type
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
							signature, _ = field.Type.(*ast.FuncType)
							abstract = true
						}
					}
				}
			}
		}
	}
	if signature == nil {
		return nil, fmt.Errorf("no such method or interface member; try symbol")
	}
	compatible := func(sig *ast.FuncType) bool {
		return sig != nil && sig.Params.NumFields() == signature.Params.NumFields() && sig.Results.NumFields() == signature.Results.NumFields()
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
			if !ok || sel.Sel.Name != name {
				return false
			}
			typ := concreteParameter(f, sel.X)
			return abstract || typ == "" || typ == receiver
		}, mark)
		for n := range ast.Preorder(f) {
			switch d := n.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil && len(d.Recv.List) > 0 && d.Name.Name == name && compatible(d.Type) && (abstract || receiverName(d.Recv.List[0].Type) == receiver) {
					mark(d.Name)
				}
			case *ast.InterfaceType:
				for _, field := range d.Methods.List {
					sig, _ := field.Type.(*ast.FuncType)
					if len(field.Names) == 1 && field.Names[0].Name == name && compatible(sig) {
						mark(field.Names[0])
					}
				}
			}
		}
		return func(i int, _ []byte) bool { return lines[i] }
	}, nil
}

// concreteParameter rules out an unrelated receiver only when a local
// declaration proves the parameter has a different concrete type.
func concreteParameter(f *ast.File, x ast.Expr) string {
	id, ok := x.(*ast.Ident)
	if !ok || id.Obj == nil {
		return ""
	}
	field, ok := id.Obj.Decl.(*ast.Field)
	if !ok {
		return ""
	}
	name := receiverName(field.Type)
	obj := f.Scope.Lookup(name)
	if obj == nil {
		return ""
	}
	spec, ok := obj.Decl.(*ast.TypeSpec)
	if !ok {
		return ""
	}
	if _, ok := spec.Type.(*ast.StructType); ok {
		return name
	}
	return ""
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
