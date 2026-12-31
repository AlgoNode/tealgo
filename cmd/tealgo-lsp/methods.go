package main

import (
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"

	"github.com/owenrumney/go-lsp/document"
)

// owner names the type of a method.
func owner(f *ast.FuncDecl) string {
	if len(f.Recv.List) == 0 {
		return ""
	}
	return typeName(f.Recv.List[0].Type)
}

// typeName is a type as a file writes it, without the star of a pointer. A type
// parameter stands for a type that the text of its function does not tell.
func typeName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		if e.Obj != nil {
			if _, parameter := e.Obj.Decl.(*ast.Field); parameter {
				return ""
			}
			if spec, ok := e.Obj.Decl.(*ast.TypeSpec); ok && spec.Assign.IsValid() {
				if of, ok := behindNames(e, true).(*ast.Ident); ok {
					return of.Name
				}
				return typeName(behindNames(e, true))
			}
		}
		return e.Name
	case *ast.StarExpr:
		return typeName(e.X)
	case *ast.ParenExpr:
		return typeName(e.X)
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			return id.Name + "." + e.Sel.Name
		}
	}
	return ""
}

// methods calls each for every method that a file can use, with the name of
// its type in that file.
func (w *workspace) methods(file *ast.File, each func(of string, s *symbol)) {
	list := func(file *ast.File, prefix string, each func(of string, f *ast.FuncDecl)) {
		for _, d := range file.Decls {
			if f, ok := d.(*ast.FuncDecl); ok && f.Recv != nil && owner(f) != "" && (prefix == "" || f.Name.IsExported()) {
				each(prefix+owner(f), f)
			}
		}
	}
	list(file, "", func(of string, f *ast.FuncDecl) {
		each(of, &symbol{id: f.Name, decl: object(f)})
	})
	from := map[string]string{}
	for name, path := range w.imports(file) {
		from[path] = name + "."
	}
	if w.shared != "" {
		from[w.shared] = ""
	}
	for _, path := range slices.Sorted(maps.Keys(from)) {
		prefix := from[path]
		files, _ := w.module.Package(path)
		for _, x := range files {
			at, other := parse(string(x.Text))
			if other == nil || path == w.shared && x.Name == w.name {
				continue
			}
			list(other, prefix, func(of string, f *ast.FuncDecl) {
				s := &symbol{id: f.Name, decl: object(f), at: at, src: string(x.Text)}
				if !strings.HasPrefix(x.Name, "stdlib/_src/") || !strings.HasPrefix(path, "tealgo/") {
					start := at.Offset(f.Name.Pos())
					place := w.located(x.Name, s.src, start, start+len(f.Name.Name))
					s.uri, s.pos = place.URI, place.Range
				}
				each(of, s)
			})
		}
	}
}

func object(f *ast.FuncDecl) *ast.Object {
	o := ast.NewObj(ast.Fun, f.Name.Name)
	o.Decl = f
	return o
}

// method finds what s calls on a value, or the method that it declares. The
// types come from the text alone. If that does not tell the one of the value,
// every method with this name counts.
func (s *symbol) method(doc *document.Document, w *workspace, file *ast.File, around []ast.Node) bool {
	of := ""
	switch x := around[len(around)-1].(type) {
	case *ast.FuncDecl:
		if x.Recv == nil || x.Name != s.id {
			return false
		}
		of = owner(x)
	case *ast.SelectorExpr:
		if len(around) < 2 || x.Sel != s.id {
			return false
		}
		if call, ok := around[len(around)-2].(*ast.CallExpr); !ok || call.Fun != x {
			return false
		}
		of = typeName(typeOf(x.X))
	default:
		return false
	}
	var found []*symbol
	for {
		w.methods(file, func(name string, m *symbol) {
			if m.id.Name != s.id.Name || of != "" && name != of {
				return
			}
			if m.at == nil { // in this file
				m.at, m.src, m.uri = s.at, s.src, s.uri
				m.pos = span(doc, m.at.Offset(m.id.Pos()), m.at.Offset(m.id.End()))
			}
			found = append(found, m)
		})
		if len(found) > 0 || !strings.Contains(of, ".") {
			break
		}
		of = "" // it can be a second name, which only the package knows
	}
	if len(found) == 0 {
		return false
	}
	s.decl, s.at, s.src, s.uri, s.pos, s.also = found[0].decl, found[0].at, found[0].src, found[0].uri, found[0].pos, found[1:]
	return true
}

// behind lists the methods that can follow the value that ends at a token.
func (w *workspace) behind(at *token.File, file *ast.File, start int) map[string]*ast.Object {
	of := ""
	ast.Inspect(file, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && at.Offset(id.Pos()) == start {
			of = typeName(typeOf(id))
		}
		return true
	})
	all := map[string]*ast.Object{}
	w.methods(file, func(name string, m *symbol) {
		if of == "" || name == of {
			all[m.id.Name] = m.decl
		}
	})
	return all
}

// typeOf reads the type of simple expressions from the declarations in their
// file. It returns nil where that is not enough.
func typeOf(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return typeOf(e.X)
	case *ast.StarExpr:
		return typeOf(e.X)
	case *ast.CompositeLit:
		return e.Type
	case *ast.Ident:
		if e.Obj == nil {
			return nil
		}
		switch d := e.Obj.Decl.(type) {
		case *ast.Field:
			return d.Type
		case *ast.ValueSpec:
			if d.Type != nil {
				return d.Type
			}
			for i, id := range d.Names {
				if id.Name == e.Name && i < len(d.Values) {
					return typeOf(d.Values[i])
				}
			}
		case *ast.AssignStmt:
			for i, x := range d.Lhs {
				if id, ok := x.(*ast.Ident); ok && id.Name == e.Name && len(d.Lhs) == len(d.Rhs) {
					return typeOf(d.Rhs[i])
				}
			}
		}
	case *ast.CallExpr:
		if id, ok := e.Fun.(*ast.Ident); ok && id.Obj != nil {
			switch d := id.Obj.Decl.(type) {
			case *ast.TypeSpec: // a conversion
				return id
			case *ast.FuncDecl:
				if r := d.Type.Results; r != nil && r.NumFields() == 1 {
					return r.List[0].Type
				}
			}
		}
		if f, ok := e.Fun.(*ast.SelectorExpr); ok && (f.Sel.Name == "Must" || f.Sel.Name == "GetOr") {
			return stored(f.X)
		}
	case *ast.IndexExpr:
		if list, ok := behindNames(typeOf(e.X), false).(*ast.ArrayType); ok {
			return list.Elt
		}
	case *ast.SelectorExpr:
		if record, ok := behindNames(typeOf(e.X), false).(*ast.StructType); ok {
			for _, f := range record.Fields.List {
				for _, name := range f.Names {
					if name.Name == e.Sel.Name {
						return f.Type
					}
				}
			}
		}
	}
	return nil
}

// behindNames follows the names of types to what they stand for, or only as far
// as they are second names. Some of these stand in a circle until the program
// is right.
func behindNames(e ast.Expr, second bool) ast.Expr {
	for range 10 {
		id, ok := e.(*ast.Ident)
		if !ok || id.Obj == nil {
			break
		}
		spec, ok := id.Obj.Decl.(*ast.TypeSpec)
		if !ok || second && !spec.Assign.IsValid() {
			break
		}
		e = spec.Type
	}
	return e
}

// stored is the type of the values behind a storage descriptor.
func stored(e ast.Expr) ast.Expr {
	id, ok := e.(*ast.Ident)
	if !ok || id.Obj == nil {
		return nil
	}
	spec, _ := id.Obj.Decl.(*ast.ValueSpec)
	if spec == nil || len(spec.Values) != 1 {
		return nil
	}
	if call, ok := spec.Values[0].(*ast.CallExpr); ok {
		switch t := call.Fun.(type) {
		case *ast.IndexExpr:
			return t.Index
		case *ast.IndexListExpr:
			return t.Indices[len(t.Indices)-1]
		}
	}
	return nil
}
