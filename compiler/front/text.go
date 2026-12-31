package front

import (
	"go/ast"
	"go/token"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file holds the text forms of everyday Go: conversions between string
// and bytes, and characters as numbers.

// ordinal returns the number that a character constant stands for, which is
// its code point as in Go. Any other literal is returned as it is.
func ordinal(lit *ast.BasicLit) *ast.BasicLit {
	if lit.Kind != token.CHAR {
		return lit
	}
	r, _, _, _ := strconv.UnquoteChar(lit.Value[1:], '\'') // the parser has checked it
	return &ast.BasicLit{ValuePos: lit.ValuePos, Kind: token.INT, Value: itoa(int(r))}
}

// spelled reports a text in quotes, a constant that stands for one or a sum of
// them. It has no type of its own in Go, so it can be a string where bytes are
// the default.
func (b *body) spelled(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.BinaryExpr:
		return e.Op == token.ADD && b.spelled(e.X) && b.spelled(e.Y)
	case *ast.Ident:
		if _, local := b.find(e.Name); local {
			return false
		}
		c := b.constants[b.sym(e)]
		return c != nil && c.typ == nil && b.consts[b.sym(e)].Type == ir.Bytes && b.spelled(c.value)
	}
	return false
}
