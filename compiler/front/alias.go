package front

import (
	"go/ast"
	"go/token"
	"reflect"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the second names of types, as in type Hash = [32]byte. Before
// anything is resolved the type takes the place of its other name everywhere,
// so the rest of the compiler knows only one.

// alias is one second name.
type alias struct {
	*ast.TypeSpec
	begun, done bool
}

func (u *unit) aliasSyntax(s *ast.TypeSpec) {
	switch s.Type.(type) {
	case *ast.Ident, *ast.ArrayType:
		if s.TypeParams == nil {
			u.typeSyntax(s.Type)
			return
		}
	}
	u.fail(s.Assign, "E_SYNTAX", "a second name is for a type that has one, or for an array: write type %s without the =", s.Name.Name)
}

// unalias puts the types in the place of their second names.
func (u *unit) unalias() {
	if len(u.aliases) == 0 {
		return
	}
	for _, d := range u.decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE {
			if s := g.Specs[0].(*ast.TypeSpec); u.aliases[u.sym(s.Name)] != nil && u.aliases[u.sym(s.Name)].TypeSpec == s {
				u.guard(func() { u.settled(s.Name) })
			}
		}
	}
	for _, d := range u.decls {
		u.guard(func() { u.instead(reflect.ValueOf(d)) })
	}
}

// settled returns the type behind a second name, or nil if id is none.
func (u *unit) settled(id *ast.Ident) ast.Expr {
	a := u.aliases[u.sym(id)]
	switch {
	case a == nil:
		return nil
	case u.broken[u.sym(id)]:
		panic(bail{})
	case a.done:
		return a.Type
	}
	symbol := u.sym(id)
	if !u.guard(func() {
		if a.begun {
			u.fail(a.Name.Pos(), "E_CYCLE", "type %s is defined by itself", a.Name.Name)
		}
		a.begun = true
		u.instead(reflect.ValueOf(&a.Type))
		if id, ok := a.Type.(*ast.Ident); ok && u.types[u.sym(id)] == nil && u.remotes[u.sym(id)] == nil && u.limits[u.sym(id)] == nil {
			if t := ir.Type(id.Name); u.taken[u.sym(id)] || !typeNames[id.Name] && scalar(t) == nil {
				u.fail(id.Pos(), "E_NAME", "unknown type %s%s", id.Name, u.unnamed(id.Name))
			}
		}
	}) {
		u.broken[symbol] = true
		panic(bail{})
	}
	a.done = true
	return a.Type
}

// instead replaces the second names below v. Names of fields, methods and
// declarations are no expressions in go/ast, so it does not find them. The key
// of a value in a record is one, and so is a variable that := declares. A name
// alone as an argument is no type, see interfaceID for the one exception, but
// it can be the token of a field or an algorithm, as in InnerField(0, Fee).
func (u *unit) instead(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			u.instead(v.Elem())
		}
	case reflect.Interface:
		id, ok := v.Interface().(*ast.Ident)
		if !ok {
			u.instead(v.Elem())
			return
		}
		to := u.settled(id)
		if to == nil {
			return
		}
		if of, ok := to.(*ast.Ident); ok { // a constant can hold the identifier too
			u.renamedTo(id, of)
			return
		}
		v.Set(reflect.ValueOf(u.moved(to, id.Pos())))
	case reflect.Struct:
		skip := []string{"Obj"}
		switch x := v.Addr().Interface().(type) {
		case *ast.KeyValueExpr:
			if _, ok := x.Key.(*ast.Ident); ok {
				skip = append(skip, "Key")
			}
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				skip = append(skip, "Lhs")
			}
		case *ast.CallExpr:
			skip = append(skip, "Args")
			for i, a := range x.Args {
				if _, name := a.(*ast.Ident); !name {
					u.instead(reflect.ValueOf(x.Args).Index(i))
				}
			}
		}
		for i := range v.NumField() {
			if !slices.Contains(skip, v.Type().Field(i).Name) {
				u.instead(v.Field(i))
			}
		}
	case reflect.Slice:
		for i := range v.Len() {
			u.instead(v.Index(i))
		}
	}
}

// renamedTo makes id mean what the identifier of a type in another place does.
func (u *unit) renamedTo(id, of *ast.Ident) {
	symbol, ok := u.symbols[of]
	if !ok && u.home(of.Pos()).pack != u.home(id.Pos()).pack && u.taken[u.sym(of)] {
		symbol, ok = u.sym(of), true
	}
	delete(u.symbols, id)
	if id.Name = of.Name; ok {
		u.symbols[id] = symbol
	}
}

// moved copies the type of an array to another place, which errors then name.
func (u *unit) moved(e ast.Expr, at token.Pos) ast.Expr {
	switch x := e.(type) {
	case *ast.Ident:
		id := &ast.Ident{NamePos: at}
		u.renamedTo(id, x)
		return id
	case *ast.BasicLit:
		return &ast.BasicLit{ValuePos: at, Kind: x.Kind, Value: x.Value}
	case *ast.ParenExpr:
		return &ast.ParenExpr{Lparen: at, X: u.moved(x.X, at), Rparen: at}
	case *ast.UnaryExpr:
		return &ast.UnaryExpr{OpPos: at, Op: x.Op, X: u.moved(x.X, at)}
	case *ast.BinaryExpr:
		return &ast.BinaryExpr{X: u.moved(x.X, at), OpPos: at, Op: x.Op, Y: u.moved(x.Y, at)}
	case *ast.IndexExpr:
		return &ast.IndexExpr{X: u.moved(x.X, at), Lbrack: at, Index: u.moved(x.Index, at), Rbrack: at}
	case *ast.CallExpr:
		call := &ast.CallExpr{Fun: u.moved(x.Fun, at), Lparen: at, Rparen: at}
		for _, a := range x.Args {
			call.Args = append(call.Args, u.moved(a, at))
		}
		return call
	case *ast.ArrayType:
		out := &ast.ArrayType{Lbrack: at, Elt: u.moved(x.Elt, at)}
		if x.Len != nil {
			out.Len = u.moved(x.Len, at)
		}
		return out
	}
	u.fail(e.Pos(), "E_SYNTAX", "a second name is for a type that has one, or for an array")
	return nil
}
