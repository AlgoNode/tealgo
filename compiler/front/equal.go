package front

import (
	"go/ast"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file compares records and arrays. A value of such a type is in the
// encoding of the ABI, which has one form for each value and is checked where
// it comes in. So two values are equal if their bytes are.

// compound reports a record or an array.
func (b *body) compound(t ir.Type) bool {
	l := b.layout(t)
	return l != nil && l.compound()
}

// growing returns the first type inside of t that has no comparison, as a slice
// in Go, or nothing.
func (u *unit) growing(t ir.Type) ir.Type {
	l := u.layout(t)
	switch {
	case strings.HasPrefix(string(t), opaque) && !strings.HasPrefix(string(t), opaque+comparable): // in a trial
		return t
	case l == nil:
	case l.list && l.n == 0:
		return t
	case l.list:
		return u.growing(l.of)
	default:
		for _, part := range l.types {
			if of := u.growing(part); of != "" {
				return of
			}
		}
	}
	return ""
}

// equals lowers == and != on two values of one such type.
func (b *body) equals(e *ast.BinaryExpr, x, y *ir.Value) *ir.Value {
	t := x.Type
	if of := b.growing(t); of == t {
		b.fail(e.OpPos, "E_TYPE", "operator %s is not defined on %s, as in Go: compare the bytes, as in Encode(x) %s Encode(y)", e.Op, t, e.Op)
	} else if of != "" {
		b.fail(e.OpPos, "E_TYPE", "operator %s is not defined on %s, as in Go, because it contains %s: compare the bytes, as in Encode(x) %s Encode(y)", e.Op, t, of, e.Op)
	}
	return b.one(e.Op.String(), ir.Bool, x, y)
}
