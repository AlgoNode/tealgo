package front

import (
	"go/ast"
	"go/token"
	"maps"
	"strconv"
)

// This file has the constants of functions and the lengths of arrays that are
// constant expressions.

// length evaluates the length of an array type.
func (u *unit) length(e ast.Expr) uint64 {
	defer u.constantly()()
	n, err := uint64(0), error(nil)
	u.settledType(e)
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.INT {
		n, err = strconv.ParseUint(lit.Value, 0, 64)
	} else {
		if name := u.templated(e, map[string]bool{}); name != "" {
			u.fail(e.Pos(), "E_TYPE", "%s has a value only when somebody builds, but the length of an array is part of its type and of what clients see: write the length into the source", name)
		}
		if !u.whole(e, -1) {
			ast.Inspect(e, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					u.missing(id)
				}
				return true
			})
			u.fail(e.Pos(), "E_TYPE", "the length of an array is an integer constant")
		}
		if v, _ := u.compute(e, -1); v.IsUint64() {
			n = v.Uint64()
		}
	}
	if err != nil || n == 0 || n > 65535 {
		u.fail(e.Pos(), "E_ABI", "an array holds 1 to 65535 elements")
	}
	return n
}

// settledType refuses T(1) for a type parameter T where only a constant can
// stand. It has a value for each type, and Go calls it no constant.
func (u *unit) settledType(e ast.Expr) {
	if len(u.bound) == 0 {
		return
	}
	ast.Inspect(e, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if id, ok := call.Fun.(*ast.Ident); ok && u.bound[u.sym(id)] != "" {
				u.fail(call.Pos(), "E_TYPE", "%s(...) is no constant, as in Go, because %s is a type parameter", id.Name, id.Name)
			}
		}
		return true
	})
}

// templated returns the template constant that a constant expression needs, or "".
func (u *unit) templated(e ast.Expr, seen map[string]bool) (name string) {
	ast.Inspect(e, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || name != "" {
			return name == ""
		}
		symbol := u.sym(id)
		c := u.constants[symbol]
		if c == nil || seen[symbol] {
			return true
		}
		seen[symbol] = true
		if isTemplate(c.value) {
			name = id.Name
		} else {
			name = u.templated(c.value, seen)
		}
		return true
	})
	return name
}

func isTemplate(e ast.Expr) bool {
	call, _ := templateOf(e)
	return call != nil
}

// localConstants gives each constant that a function declares a symbol of its
// own, and to all identifiers in its scope that mean it. The rest of the
// compiler then treats it as one that stands outside. Its scope starts behind
// its line and ends with the block.
func (u *unit) localConstants(f *ast.FuncDecl) {
	if f.Body == nil {
		return
	}
	var block func(list []ast.Stmt, known map[string]string)
	// bind maps the identifiers of a node. Blocks in it get their own scope.
	bind := func(n ast.Node, known map[string]string) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BlockStmt:
				block(n.List, known)
				return false
			case *ast.CaseClause:
				for _, e := range n.List {
					block([]ast.Stmt{&ast.ExprStmt{X: e}}, known)
				}
				block(n.Body, known)
				return false
			case *ast.SelectorExpr:
				block([]ast.Stmt{&ast.ExprStmt{X: n.X}}, known)
				return false
			case *ast.Ident:
				if symbol := known[n.Name]; symbol != "" && u.symbols[n] == "" {
					u.symbols[n] = symbol
				}
			}
			return true
		})
	}
	block = func(list []ast.Stmt, known map[string]string) {
		known, here := maps.Clone(known), map[string]bool{}
		for _, s := range list {
			if l, ok := s.(*ast.LabeledStmt); ok {
				s = l.Stmt
			}
			d, ok := s.(*ast.DeclStmt)
			var group *ast.GenDecl
			if ok {
				group, _ = d.Decl.(*ast.GenDecl)
			}
			if group == nil || group.Tok != token.CONST {
				bind(s, known)
				continue
			}
			for _, spec := range group.Specs {
				spec := spec.(*ast.ValueSpec)
				if spec.Type != nil {
					bind(spec.Type, known)
				}
				for _, e := range spec.Values {
					bind(e, known)
				}
				for _, id := range spec.Names {
					switch {
					case id.Name == "_":
						continue
					case here[id.Name]:
						u.report(id.Pos(), "E_NAME", "%s is already declared", id.Name)
					case known[id.Name] != "":
						u.report(id.Pos(), "E_NAME", "%s is already the name of a constant around this block, take another one", id.Name)
					}
					here[id.Name] = true
					known[id.Name] = u.sym(id) + " " + strconv.Itoa(int(id.Pos()))
				}
				for _, id := range spec.Names {
					if id.Name != "_" {
						u.symbols[id] = known[id.Name]
					}
				}
			}
		}
	}
	block(f.Body.List, map[string]string{})
}

// declares lowers a const declaration in a function, which adds no code. A
// generic function gets here once for each list of its types.
func (b *body) declares(d *ast.GenDecl) {
	for _, c := range constantsOf(d) {
		b.guard(func() {
			id, symbol := c.name, b.sym(c.name)
			if id.Name != "_" {
				_, known := b.find(id.Name)
				outer := &ast.Ident{NamePos: id.Pos(), Name: id.Name}
				if known {
					b.fail(id.Pos(), "E_NAME", "%s is already the name of a variable, take another one", id.Name)
				} else if reserved(id.Name) || b.taken[b.sym(outer)] {
					b.fail(id.Pos(), "E_NAME", "%s conflicts with another name%s", id.Name, b.clash(outer))
				}
				delete(b.consts, symbol)
				delete(b.untyped, symbol)
				b.taken[symbol], b.broken[symbol], b.constants[symbol] = true, true, c
			}
			if isTemplate(c.value) {
				b.fail(c.value.Pos(), "E_SYNTAX", "declare the constant of a template outside of functions, where a reader looks for what a build sets")
			}
			b.define(c)
		})
	}
}

// varies reports a variable where only a constant can stand.
func (u *unit) varies(id *ast.Ident) {
	if u.lowering == nil {
		return
	}
	if v, ok := u.lowering.find(id.Name); ok {
		if v.local == nil {
			panic(bail{})
		}
		u.fail(id.Pos(), "E_TYPE", "%s is a variable, and only constants can stand here", id.Name)
	}
}
