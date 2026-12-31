package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file lets an assignment with several targets write to fields and
// elements of variables, as in xs[i], xs[j] = xs[j], xs[i]. Its order is that
// of put: the indexes, the values, then the writes from left to right.

// insideOf reports a field or an element of a variable and its type, which is
// empty if there is no such part.
func (b *body) insideOf(e ast.Expr) (ir.Type, bool) {
	path, base := steps(e)
	if len(path) == 0 {
		return "", false
	}
	switch x := base.(type) {
	case *ast.StarExpr:
	case *ast.Ident:
		if v, known := b.find(x.Name); !known || v.local == nil {
			return "", false
		}
	default:
		return "", false
	}
	_, _, t := b.place(e)
	return t, true
}

// apart refuses a target that lies in another one of the same statement. For a
// slice in it Go would write to the old one.
func (b *body) apart(targets []ast.Expr) {
	type target struct {
		name string
		path []ast.Expr // last first
	}
	var all []target
	for _, e := range targets {
		path, base := steps(ast.Unparen(e))
		if star, ok := base.(*ast.StarExpr); ok {
			base = ast.Unparen(star.X)
		}
		id, ok := base.(*ast.Ident)
		if !ok || b.placeOf(e) != nil {
			all = append(all, target{})
			continue
		}
		all = append(all, target{id.Name, path})
	}
	for i, x := range all {
		for j, y := range all {
			if x.name == "" || x.name != y.name || len(x.path) >= len(y.path) {
				continue
			}
			inside := true
			for k := range x.path {
				a, field := x.path[len(x.path)-1-k].(*ast.SelectorExpr)
				c, other := y.path[len(y.path)-1-k].(*ast.SelectorExpr)
				inside = inside && field == other && (!field || a.Sel.Name == c.Sel.Name)
			}
			if inside {
				b.fail(targets[max(i, j)].Pos(), "E_TYPE", "one target can be a part of another one: write two statements")
			}
		}
	}
}
