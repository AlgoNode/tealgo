package front

import (
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the rules for types with a name: what has the same form, which
// constants fit them, and how conversions cross between them. The types of
// records and arrays are layouts of their own. Any other declared type has the
// name behind the type that it stands for, as in "string Role".

// nameable reports a built-in type of values that a declaration can name.
func nameable(t ir.Type) bool {
	switch t {
	case ir.Bool, ir.Bytes, ir.String, ir.Address:
		return true
	}
	bits, _ := t.Number()
	return bits > 0
}

// large reports a type of whole numbers of any width. No declaration names one.
func large(t ir.Type) bool { return t == ir.Big || t == ir.Legacy }

// text reports string, bytes and the types over them.
func text(t ir.Type) bool { return base(t) == ir.String || base(t) == ir.Bytes }

// flags reports a value of a declared type over bool, or of bool itself.
func flags(t ir.Type) bool { return base(t) == ir.Bool }

// unfixed reports a truth without a type, as in Go: a constant, a comparison
// and what ! && || make of them. It fits every type over bool.
func (b *body) unfixed(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		if _, local := b.find(e.Name); local {
			return false
		}
		if c := b.constants[b.sym(e)]; c != nil {
			return c.typ == nil && b.consts[b.sym(e)].Type == ir.Bool && b.unfixed(c.value)
		}
		return e.Name == "true" || e.Name == "false"
	case *ast.UnaryExpr:
		return e.Op == token.NOT && b.unfixed(e.X)
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND, token.LOR:
			return b.unfixed(e.X) && b.unfixed(e.Y)
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			return true
		}
	}
	return false
}

var octet = regexp.MustCompile(`\bbyte( |$)`)

// meant makes byte and uint8 one type, as they are in Go. Both spellings stay
// in the types, because the signatures that clients see have the one that the
// source writes there.
func meant(t ir.Type) ir.Type { return ir.Type(octet.ReplaceAllString(string(t), "uint8$1")) }

// twins explains why two types are one that do not look so.
func twins(a, b ir.Type) string {
	if a == b {
		return ""
	}
	return ", byte and uint8 are one type"
}

// suits gives the value of e the type t if Go does so without a conversion. It
// returns any other value as it is, and the caller reports it. e is nil for
// one of several results of a call.
func (b *body) suits(v *ir.Value, t ir.Type, e ast.Expr) *ir.Value {
	switch {
	case v.Type == t:
	case meant(v.Type) == meant(t), b.alike(v.Type, t) && b.layouts[t].list && (b.layouts[t].symbol == "" || b.layouts[v.Type].symbol == ""):
		return b.viewed(v, t)
	case e != nil && v.Type == ir.Bytes && text(t) && b.spelled(e):
		return b.viewed(v, t)
	case e != nil && v.Type == ir.Bool && flags(t) && b.unfixed(e):
		return b.as(v, t)
	}
	return v
}

// viewed gives a value another type with the same bytes.
func (b *body) viewed(v *ir.Value, t ir.Type) *ir.Value {
	if base(v.Type) == base(t) {
		return b.as(v, t)
	}
	return b.one(ir.OpView, t, v)
}

// truth evaluates a condition, which can have a declared type over bool.
func (b *body) truth(e ast.Expr) *ir.Value {
	v := b.expr(e)
	if !flags(v.Type) {
		b.fail(e.Pos(), "E_TYPE", "want %s, got %s%s", ir.Bool, v.Type, b.remedy(ir.Bool, v.Type))
	}
	return v
}

// mixed returns the type of x && y and x || y. It is empty while neither has
// one.
func (b *body) mixed(e *ast.BinaryExpr, x, y ir.Type) ir.Type {
	if x != "" && y != "" && x != y {
		b.fail(e.OpPos, "E_TYPE", "operator %s on %s and %s%s", e.Op, x, y, b.between(x, y))
	}
	return max(x, y)
}

// kindOf is the type of a condition, or empty if it has none.
func (b *body) kindOf(e ast.Expr, v *ir.Value) ir.Type {
	if b.unfixed(e) {
		return ""
	}
	return v.Type
}

// scalarNamed returns the type of a conversion to string, bytes, address, bool
// or a type over one of them, or "".
func (u *unit) scalarNamed(id *ast.Ident) ir.Type {
	t := u.bound[u.sym(id)]
	if t == "" && u.types[u.sym(id)] != nil {
		t = u.typeOf(id)
	}
	if t == "" && !u.taken[u.sym(id)] {
		t = ir.Type(id.Name)
	}
	if nameable(base(t)) && !isInteger(t) || large(base(t)) {
		return t
	}
	return ""
}

// reads lowers T(x) for such a type. The bytes stay as they are.
func (b *body) reads(e *ast.CallExpr, t ir.Type) *ir.Value {
	b.arity(e, shown(t), 1)
	x := e.Args[0]
	if c, ok := b.number(x, t); ok { // of a fixed-point type
		return b.lit(c)
	}
	v := b.expr(x)
	_, number := width(v.Type)
	switch {
	case v.Type == t:
		return v
	case base(v.Type) == base(t), text(v.Type) && text(t):
		return b.viewed(v, t)
	case base(t) == ir.String && (number || large(base(v.Type))):
		b.fail(x.Pos(), "E_TYPE", "string(x) of a %s would be the character with that number and not its digits: write string(Encode(Narrow[uint8](x))) for one byte and a loop with x %% 10 for digits", v.Type)
	case base(t) == ir.Bytes && (number || base(v.Type) == ir.Address):
		b.fail(x.Pos(), "E_TYPE", "cannot convert %s to %s, write Encode(x)", v.Type, t)
	}
	b.fail(x.Pos(), "E_TYPE", "cannot convert %s to %s%s", v.Type, t, strings.Replace(b.crossing(t, v.Type), "convert it with", "write", 1))
	return nil
}

// alike reports two types of arrays or records that only differ in their names.
func (u *unit) alike(t, other ir.Type) bool {
	x, y := u.layouts[t], u.layouts[other]
	switch {
	case x == nil || y == nil || x.list != y.list:
		return false
	case x.list:
		return x.n == y.n && meant(x.of) == meant(y.of)
	}
	return x.types != nil && slices.EqualFunc(x.names, y.names, func(a, b string) bool { return strings.TrimSpace(a) == strings.TrimSpace(b) }) && slices.EqualFunc(x.types, y.types, func(a, b ir.Type) bool { return meant(a) == meant(b) })
}
