package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the length of a constant text and the keys of storage, which are
// constant expressions too.

// constantly starts an expression that has to be a constant, up to a call of what
// it returns. As in Go the length of a constant text is one there. Everywhere
// else len is an operation of the program, which has the same result.
func (u *unit) constantly() func() {
	before := u.still
	u.still = true
	return func() { u.still = before }
}

// measures reports a call of len where only a constant can stand.
func (u *unit) measures(e *ast.CallExpr) bool {
	name := u.calls(e)
	if !u.still || name != "len" && name != "Len" {
		return false
	}
	if u.lowering != nil {
		if _, local := u.lowering.find(name); local {
			return false
		}
	}
	return true
}

// measured evaluates len of a constant text.
func (u *unit) measured(e *ast.CallExpr, iota int) ir.Const {
	name := u.calls(e)
	if x, ok := e.Fun.(*ast.IndexExpr); ok {
		u.fail(x.Index.Pos(), "E_TYPE", "%s takes no type arguments", name)
	}
	if len(e.Args) != 1 {
		u.fail(e.Pos(), "E_TYPE", "%s takes 1 arguments, got %d", name, len(e.Args))
	}
	c, number := u.evaluate(e.Args[0], "", iota)
	if number != nil {
		c.Type = "a number"
	}
	if !text(c.Type) {
		u.fail(e.Args[0].Pos(), "E_TYPE", "%s in a constant is for a constant text, not for %s", name, shown(c.Type))
	}
	return ir.Const{Type: ir.Uint, Word: uint64(len(c.Data))}
}

// keyText evaluates the key, prefix or name of a storage declaration.
func (u *unit) keyText(e ast.Expr) string {
	c, ok := ir.Const{}, false
	switch x := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		c, ok = u.literal(x)
	case *ast.Ident:
		if c, ok = u.consts[u.sym(x)]; !ok {
			u.missing(x)
		}
	case *ast.BinaryExpr:
		c, _ = u.evaluate(x, "", -1)
		ok = true
	case *ast.CallExpr: // FromHex("...") or bytes(name)
		id, named := ast.Unparen(x.Fun).(*ast.Ident)
		if textForms[u.calls(x)].name != "" || named && u.scalarNamed(id) != "" {
			c, _ = u.evaluate(x, "", -1)
			ok = true
		}
	}
	if !ok || c.Type != ir.Bytes {
		u.fail(e.Pos(), "E_TYPE", "the key must be a text in quotes or a constant expression of type bytes")
	}
	return c.Data
}
