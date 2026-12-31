package front

import (
	"go/ast"
	"go/token"
	"math/big"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// width returns the bits of a fixed unsigned or fixed-point type.
func width(t ir.Type) (bits uint64, ok bool) {
	bits, _ = base(t).Number()
	return bits, bits > 0
}

// integer returns the bits of a fixed unsigned type alone.
func integer(t ir.Type) (bits uint64, ok bool) {
	bits, decimals := base(t).Number()
	return bits, bits > 0 && decimals == 0
}

// numeral returns a number literal, in parentheses or not. A number constant
// without a type stands for one.
func (u *unit) numeral(e ast.Expr) *ast.BasicLit {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		if lit := u.untyped[u.sym(id)]; lit != nil {
			return &ast.BasicLit{ValuePos: id.Pos(), Kind: lit.Kind, Value: lit.Value}
		}
	}
	lit, _ := ast.Unparen(e).(*ast.BasicLit)
	if lit == nil || lit.Kind == token.STRING {
		return nil
	}
	return ordinal(lit)
}

// number reads a number literal where the context fixes its type. A decimal
// literal stands for its exact value.
func (u *unit) number(e ast.Expr, t ir.Type) (ir.Const, bool) {
	bits, decimals := base(t).Number()
	lit := u.numeral(e)
	if lit == nil || bits == 0 || lit.Kind == token.FLOAT && decimals == 0 {
		return ir.Const{}, false
	}
	text, base := lit.Value, 0
	if decimals > 0 {
		whole, part, ok := strings.Cut(strings.ReplaceAll(text, "_", ""), ".")
		if !ok {
			u.fail(lit.Pos(), "E_TYPE", "%s needs a decimal point, as in 5.0, or FromScaled", t)
		}
		if uint64(len(part)) > decimals {
			u.fail(lit.Pos(), "E_TYPE", "decimal literal has %d decimals, %s holds %d", len(part), t, decimals)
		}
		text, base = whole+part+strings.Repeat("0", int(decimals)-len(part)), 10
	}
	n, ok := new(big.Int).SetString(text, base)
	if !ok || uint64(n.BitLen()) > bits {
		u.fail(lit.Pos(), "E_TYPE", "literal does not fit %s", t)
	}
	if bits <= 64 {
		return ir.Const{Type: t, Word: n.Uint64()}, true
	}
	return ir.Const{Type: t, Data: string(n.FillBytes(make([]byte, bits/8)))}, true
}

// pair evaluates two operands. A number literal takes the type of the other, and
// so does a text in quotes.
func (b *body) pair(e *ast.BinaryExpr) (x, y *ir.Value) {
	if b.numeral(e.X) == nil && b.unsettled(e.X) || b.outermost(e.X) != nil {
		return b.settledLate(e)
	}
	if b.numeral(e.X) != nil && b.numeral(e.Y) == nil {
		at := b.span(e.X.Pos(), e.X.End())
		in := &ir.Instr{Op: ir.OpConst, Res: []*ir.Value{b.value(ir.Uint)}, Span: at, Note: b.note}
		b.cur.Code = append(b.cur.Code, in)
		y = b.expr(e.Y)
		c, ok := b.number(e.X, y.Type)
		if !ok {
			c, _ = b.literal(e.X)
		}
		in.Const, in.Res[0].Type = c, c.Type
		return in.Res[0], y
	}
	x = b.expr(e.X)
	if _, ok := width(x.Type); ok {
		if c, ok := b.number(e.Y, x.Type); ok {
			done := b.here(e.Y)
			defer done()
			return x, b.lit(c)
		}
	}
	y = b.expr(e.Y)
	if y = b.suits(y, x.Type, e.Y); x.Type != y.Type {
		x = b.suits(x, y.Type, e.X)
	}
	return x, y
}

var largeOps = map[token.Token]string{token.ADD: "b+", token.SUB: "b-", token.MUL: "b*", token.QUO: "b/", token.REM: "b%",
	token.EQL: "b==", token.NEQ: "b!=", token.LSS: "b<", token.LEQ: "b<=", token.GTR: "b>", token.GEQ: "b>="}

// wideOps are the bit operators on wide integers. x &^ y has two instructions.
var wideOps = map[token.Token]string{token.AND: "b&", token.OR: "b|", token.XOR: "b^", token.AND_NOT: "b&"}

// byteOps names what does the same for bytes of any length.
var byteOps = map[token.Token]string{token.AND: "BytesAnd", token.OR: "BytesOr", token.XOR: "BytesXor", token.AND_NOT: "BytesAnd and BytesNot"}

// wide reports an integer type with bit operators that work on its bytes. Both
// operands have the same length, so the result has it too.
func wide(t ir.Type) bool {
	bits, ok := integer(t)
	return ok && bits > 64
}

// combineBits lowers & | ^ &^ on two values of one wide type.
func (b *body) combineBits(e *ast.BinaryExpr, x, y *ir.Value) *ir.Value {
	if e.Op == token.AND_NOT {
		y = b.one("b~", y.Type, y)
	}
	return b.one(wideOps[e.Op], x.Type, x, y)
}

// flip lowers ^x.
func (b *body) flip(e *ast.UnaryExpr) *ir.Value {
	v := b.expr(e.X)
	switch {
	case base(v.Type) == ir.Uint:
		return b.one("~", v.Type, v)
	case wide(v.Type):
		return b.one("b~", v.Type, v)
	case isInteger(v.Type):
		bits, _ := integer(v.Type)
		return b.one("^", v.Type, v, b.num(ones(bits).Uint64()))
	case large(base(v.Type)):
		b.fail(e.X.Pos(), "E_TYPE", "operator ^ is not defined on %s, whose values have no fixed length: use BytesNot on Magnitude(x)", v.Type)
	}
	b.fail(e.X.Pos(), "E_TYPE", "operator ^ is not defined on %s, only on unsigned integers", v.Type)
	return nil
}

// large lowers an operator on two values of one large-integer family.
func (b *body) large(e *ast.BinaryExpr, x, y *ir.Value) *ir.Value {
	op := largeOps[e.Op]
	if name := byteOps[e.Op]; name != "" {
		b.fail(e.OpPos, "E_TYPE", "operator %s is not defined on %s, whose values have no fixed length: use %s on Magnitude(x) and Magnitude(y)", e.Op, x.Type, name)
	}
	if op == "" {
		b.fail(e.OpPos, "E_TYPE", "operator %s is not defined on %s%s", e.Op, x.Type, b.calculate(e.Op, x.Type))
	}
	if base(x.Type) == ir.Legacy {
		if e.Op == token.GTR || e.Op == token.GEQ {
			b.short(y, x) // the specified comparison has its operands swapped
		} else {
			b.short(x, y)
		}
	}
	if len(op) > 2 || op == "b<" || op == "b>" {
		return b.one(op, ir.Bool, x, y)
	}
	return b.one(op, x.Type, x, y)
}

// short applies the operand limit of byte arithmetic before AVM 14.
func (b *body) short(vs ...*ir.Value) {
	n := len(b.cur.Code)
	for _, v := range vs {
		b.assert(b.one("<=", ir.Bool, b.one("len", ir.Uint, v), b.num(64)), "")
	}
	for _, in := range b.cur.Code[n:] {
		in.Limit = true
	}
}

func (b *body) legacy(e *ast.CallExpr, name string) *ir.Value {
	op := map[string]string{"LegacyAdd": "b+", "LegacySub": "b-", "LegacyMul": "b*", "LegacyDiv": "b/", "LegacyMod": "b%",
		"LegacyEq": "b==", "LegacyLT": "b<", "LegacyLE": "b<=", "LegacySqrt": "bsqrt"}[name]
	n, out := 2, ir.Legacy
	switch name {
	case "LegacySqrt":
		n = 1
	case "LegacyEq", "LegacyLT", "LegacyLE":
		out = ir.Bool
	}
	b.arity(e, name, n)
	var in []*ir.Value
	for _, a := range e.Args {
		in = append(in, b.want(a, ir.Legacy))
	}
	b.short(in...)
	return b.one(op, out, in...)
}

// enlarge crosses into or out of the large-integer types.
func (b *body) enlarge(e *ast.CallExpr, name string) *ir.Value {
	b.arity(e, name, 1)
	switch name {
	case "LegacyBytes":
		return b.one(ir.OpView, ir.Legacy, b.want(e.Args[0], ir.Bytes))
	case "Magnitude":
		v := b.expr(e.Args[0])
		if !large(base(v.Type)) {
			b.fail(e.Args[0].Pos(), "E_TYPE", "Magnitude is not defined on %s", v.Type)
		}
		return b.one(ir.OpView, ir.Bytes, v)
	}
	v := b.expr(e.Args[0])
	bits, ok := integer(v.Type)
	if !ok {
		b.fail(e.Args[0].Pos(), "E_TYPE", "%s needs a fixed unsigned value, got %s", name, v.Type)
	}
	if bits <= 64 {
		v = b.one("itob", ir.Bytes, v)
	}
	return b.minimal(v, map[string]ir.Type{"Big": ir.Big, "Legacy": ir.Legacy}[name])
}

// scaled reads a fixed-point value as its integer or an integer as such a value.
// Both have the same form, so nothing is rounded and nothing can fail.
func (b *body) scaled(e *ast.CallExpr, name string, param ast.Expr) *ir.Value {
	b.arity(e, name, 1)
	whole := func(at ast.Expr, t ir.Type) ir.Type {
		bits, decimals := base(t).Number()
		if decimals == 0 {
			b.fail(at.Pos(), "E_TYPE", "%s needs a fixed-point type, got %s", name, t)
		}
		return ir.Type("uint" + itoa(int(bits)))
	}
	if name == "Scaled" {
		b.plain(name, param)
		v := b.expr(e.Args[0])
		return b.one(ir.OpView, whole(e.Args[0], v.Type), v)
	}
	if param == nil {
		b.fail(e.Fun.Pos(), "E_TYPE", "%s needs a type argument", name)
	}
	t := b.typeOf(param)
	return b.one(ir.OpView, t, b.want(e.Args[0], whole(param, t)))
}

// minimal drops leading zeros. Every byte math result is minimal.
func (b *body) minimal(v *ir.Value, t ir.Type) *ir.Value { return b.one("b+", t, v, b.raw("")) }

// narrow converts any unsigned value and traps unless it fits t.
func (b *body) narrow(e ast.Expr, v *ir.Value, t ir.Type) *ir.Value {
	from, fixed := integer(v.Type)
	to, _ := width(t)
	if !fixed && !large(base(v.Type)) {
		b.fail(e.Pos(), "E_TYPE", "Narrow is not defined on %s", v.Type)
	}
	if !fixed || from > to {
		b.assert(b.one("<=", ir.Bool, b.one("bitlen", ir.Uint, v), b.num(to)), "")
	}
	cut := func(at, n uint64) *ir.Value {
		return b.op("extract", []ir.Type{t}, []string{itoa(int(at)), itoa(int(n))}, v)[0]
	}
	switch {
	case !fixed && to <= 64:
		return b.one("btoi", t, b.minimal(v, ir.Bytes))
	case !fixed: // an or with zeros pads on the left
		return b.one("b|", t, b.minimal(v, ir.Bytes), b.one("bzero", ir.Bytes, b.num(to/8)))
	case from <= 64 && to <= 64:
		return b.one(ir.OpView, t, v)
	case from <= 64:
		return b.one("concat", t, b.one("bzero", ir.Bytes, b.num(to/8-8)), b.one("itob", ir.Bytes, v))
	case to <= 64:
		return b.op("extract_uint64", []ir.Type{t}, nil, v, b.num(from/8-8))[0]
	case from < to:
		return b.one("concat", t, b.one("bzero", ir.Bytes, b.num((to-from)/8)), v)
	case from > to:
		return cut((from-to)/8, to/8)
	}
	return b.one(ir.OpView, t, v)
}
