package front

import (
	"go/ast"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has two short forms for records. Every form of assignment can change
// a part of a box, as in rows.Part(k).Amount += x, and becomes reads and plain
// assignments of the same part. A literal can list its values without the names
// of the fields, as in Point{x, y}, and becomes the one with names.

// partType returns the type of d.Part(k) or d.Other(app).Part(k) with fields
// and indices behind it, for an assignment and without any code. The type is
// empty if there is no such part, which partOf reports. It returns false for any
// other expression.
func (b *body) partType(e ast.Expr) (ir.Type, bool) {
	path, from := steps(e)
	call, ok := from.(*ast.CallExpr)
	if !ok {
		return "", false
	}
	f, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || f.Sel.Name != "Part" {
		return "", false
	}
	d, _ := b.descriptorOf(f.X)
	if d == nil || d.Scope != "box" {
		return "", false
	}
	if len(path) == 0 {
		b.fail(e.Pos(), "E_TYPE", "Part needs a field or an index behind it")
	}
	t := d.Type
	for _, step := range slices.Backward(path) {
		l := b.layout(t)
		t = ""
		if s, ok := step.(*ast.SelectorExpr); l != nil && ok {
			if i := slices.Index(l.names, s.Sel.Name); i >= 0 {
				t = l.types[i]
			}
		} else if l != nil && !ok && l.list {
			t = l.of
		}
		if t == "" {
			break
		}
	}
	return t, true
}

// partOnce evaluates the operands of a part from left to right: the
// application, the key and the indices. What keep returns stands for each.
func (b *body) partOnce(e ast.Expr, keep func(ast.Expr, ir.Type) ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.SelectorExpr:
		return &ast.SelectorExpr{X: b.partOnce(e.X, keep), Sel: e.Sel}
	case *ast.IndexExpr:
		x := b.partOnce(e.X, keep)
		return &ast.IndexExpr{X: x, Lbrack: e.Lbrack, Index: keep(e.Index, ir.Uint), Rbrack: e.Rbrack}
	case *ast.CallExpr:
		f := e.Fun.(*ast.SelectorExpr)
		d, app := b.descriptorOf(f.X)
		on, call := f.X, *e
		if app != nil {
			other := *f.X.(*ast.CallExpr)
			other.Args = []ast.Expr{keep(app, ir.Uint)}
			on = &other
		}
		if d.KeyType != "" && len(e.Args) == 1 { // partOf refuses anything else
			call.Args = []ast.Expr{keep(e.Args[0], d.KeyType)}
		}
		call.Fun = &ast.SelectorExpr{X: on, Sel: f.Sel}
		return &call
	}
	return e
}

const listOnly = "array literals list values in order, without an index"

// inOrder gives the values of a record literal without field names the names of
// the declaration. As in Go there is one for each field.
func (b *body) inOrder(e *ast.CompositeLit, t ir.Type, l *layout) *ast.CompositeLit {
	if len(e.Elts) == 0 {
		return e
	}
	_, named := e.Elts[0].(*ast.KeyValueExpr)
	for _, x := range e.Elts {
		if _, keyed := x.(*ast.KeyValueExpr); keyed != named {
			b.fail(x.Pos(), "E_TYPE", "%s literal mixes values with and without field names: name every field that it sets, or none", t)
		}
	}
	if named {
		return e
	}
	if n := len(e.Elts); n > len(l.names) {
		b.fail(e.Elts[len(l.names)].Pos(), "E_TYPE", "too many values in %s literal: it has %s, got %d", t, count(len(l.names), "field"), n)
	} else if n < len(l.names) {
		b.fail(e.Rbrace, "E_TYPE", "too few values in %s literal: %d of %s missing (%s), list all of them or name those that it sets",
			t, len(l.names)-n, count(len(l.names), "field"), strings.Join(l.names[n:], ", "))
	}
	out := *e
	out.Elts = nil
	for i, x := range e.Elts {
		out.Elts = append(out.Elts, &ast.KeyValueExpr{Key: &ast.Ident{NamePos: x.Pos(), Name: l.names[i]}, Colon: x.Pos(), Value: x})
	}
	return &out
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return itoa(n) + " " + what
}
