package front

import (
	"go/ast"
	"go/token"
	"slices"
)

// This file finds local variables that nothing uses. What counts is what the
// compiler of Go counts: an assignment to the name alone is no use, but x++,
// x += 1, x.F = 1 and _ = x are. Parameters and named results need none.

// idle is one variable in the scope that declares it.
type idle struct {
	id   *ast.Ident
	from ast.Stmt // that declares it
	used bool
}

// unread reports the variables that are declared and not used. A function with
// another error gets no more, because the repair of that one can use them.
func (u *unit) unread() {
	known := u.errs
	for _, d := range u.decls {
		f, ok := d.(*ast.FuncDecl)
		if !ok || f.Body == nil {
			continue
		}
		from, to := u.files.PositionFor(f.Pos(), false), u.files.PositionFor(f.End(), false)
		if !slices.ContainsFunc(known, func(d Diagnostic) bool {
			return d.File == from.Filename && from.Offset <= d.Offset && d.Offset < to.Offset
		}) {
			u.unused(f)
		}
	}
}

func (u *unit) unused(f *ast.FuncDecl) {
	w := &reading{}
	w.push()
	for _, list := range []*ast.FieldList{f.Recv, f.Type.Params, f.Type.Results} {
		if list != nil {
			for _, p := range list.List {
				for _, id := range p.Names {
					w.scopes[0][id.Name] = &idle{id: id, used: true}
				}
			}
		}
	}
	w.list(f.Body.List) // which has the scope of the parameters
	for _, v := range w.all {
		if v.used {
			continue
		}
		repair := "write _ in its place"
		switch s := v.from.(type) {
		case *ast.RangeStmt:
			if s.Value == nil {
				repair = "write for range x"
			} else if v.id == s.Value {
				repair = "leave it out, as in for i := range x"
			}
		case *ast.AssignStmt:
			if len(s.Lhs) == 1 {
				repair = "remove it, or write _ = x to run what is on the right alone"
			}
		case *ast.DeclStmt:
			repair = "remove it"
		}
		u.report(v.id.Pos(), "E_FLOW", "%s is declared and not used: %s", v.id.Name, repair)
	}
}

// reading follows the scopes of a function.
type reading struct {
	scopes []map[string]*idle
	all    []*idle // in the order of the source
}

func (w *reading) push() { w.scopes = append(w.scopes, map[string]*idle{}) }
func (w *reading) pop()  { w.scopes = w.scopes[:len(w.scopes)-1] }

func (w *reading) add(id *ast.Ident, from ast.Stmt) {
	if id.Name != "_" {
		v := &idle{id: id, from: from}
		w.scopes[len(w.scopes)-1][id.Name] = v
		w.all = append(w.all, v)
	}
}

// read marks the variables that an expression uses.
func (w *reading) read(e ast.Node) {
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			for i := len(w.scopes) - 1; i >= 0; i-- {
				if v := w.scopes[i][n.Name]; v != nil {
					v.used = true
					break
				}
			}
		case *ast.SelectorExpr:
			w.read(n.X)
			return false
		case *ast.KeyValueExpr: // the key is a field or a constant
			w.read(n.Value)
			return false
		}
		return true
	})
}

func (w *reading) list(list []ast.Stmt) {
	for _, s := range list {
		w.stmt(s)
	}
}

// inner follows statements that have a scope of their own.
func (w *reading) inner(list ...ast.Stmt) {
	w.push()
	w.list(list)
	w.pop()
}

func (w *reading) stmt(s ast.Stmt) {
	switch s := s.(type) {
	case nil:
	case *ast.AssignStmt:
		for _, e := range s.Rhs {
			w.read(e)
		}
		for _, e := range s.Lhs {
			id, alone := ast.Unparen(e).(*ast.Ident)
			switch {
			case !alone || s.Tok != token.ASSIGN && s.Tok != token.DEFINE:
				w.read(e)
			case s.Tok == token.DEFINE && w.scopes[len(w.scopes)-1][id.Name] == nil:
				w.add(id, s)
			}
		}
	case *ast.DeclStmt:
		if d, ok := s.Decl.(*ast.GenDecl); ok && d.Tok == token.VAR {
			for _, spec := range d.Specs {
				v := spec.(*ast.ValueSpec)
				for _, e := range v.Values {
					w.read(e)
				}
				for _, id := range v.Names {
					w.add(id, s)
				}
			}
		}
	case *ast.BlockStmt:
		w.inner(s.List...)
	case *ast.IfStmt:
		w.push()
		w.stmt(s.Init)
		w.read(s.Cond)
		w.stmt(s.Body)
		w.stmt(s.Else)
		w.pop()
	case *ast.SwitchStmt:
		w.push()
		w.stmt(s.Init)
		if s.Tag != nil {
			w.read(s.Tag)
		}
		for _, arm := range s.Body.List {
			for _, e := range arm.(*ast.CaseClause).List {
				w.read(e)
			}
			w.inner(arm.(*ast.CaseClause).Body...)
		}
		w.pop()
	case *ast.ForStmt:
		w.push()
		w.stmt(s.Init)
		if s.Cond != nil {
			w.read(s.Cond)
		}
		w.stmt(s.Post)
		w.stmt(s.Body)
		w.pop()
	case *ast.RangeStmt:
		w.read(s.X)
		w.push()
		for _, e := range []ast.Expr{s.Key, s.Value} {
			if id, ok := e.(*ast.Ident); ok && s.Tok == token.DEFINE {
				w.add(id, s)
			}
		}
		w.stmt(s.Body)
		w.pop()
	case *ast.LabeledStmt:
		w.stmt(s.Stmt)
	case *ast.BranchStmt: // names a label
	default:
		w.read(s)
	}
}
