package front

import (
	"go/ast"
	"go/token"
	"math/big"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file has the operators on every fixed unsigned type from uint8 to
// uint512 and what is known of constants in a function. A result that does not
// fit fails, as for uint64. There is no test where the types and constants of
// the operands show that it fits.

func ones(bits uint64) *big.Int {
	n := new(big.Int).Lsh(big.NewInt(1), uint(bits))
	return n.Sub(n, big.NewInt(1))
}

// made finds the operation behind a value in the present block, or nil.
func (b *body) made(v *ir.Value) *ir.Instr {
	for _, in := range slices.Backward(b.cur.Code) {
		if slices.Contains(in.Res, v) {
			return in
		}
	}
	return nil
}

// reads that give less than a uint64.
var narrowReads = map[string]uint64{"getbyte": 8, "getbit": 1, "extract_uint16": 16, "extract_uint32": 32}

// top returns a number that v never exceeds, or nil if there is none.
func (b *body) top(v *ir.Value) *big.Int {
	v = b.real(v)
	var most *big.Int
	if bits, ok := integer(v.Type); ok {
		most = ones(bits)
	}
	in := b.made(v)
	if in == nil {
		return most
	}
	least := func(n *big.Int) *big.Int {
		if n == nil || most != nil && most.Cmp(n) < 0 {
			return most
		}
		return n
	}
	at := func(i int) *big.Int { return b.top(in.Args[i]) }
	constant := func(i int) *big.Int {
		if d := b.made(b.real(in.Args[i])); d != nil && d.Op == ir.OpConst {
			return b.top(in.Args[i])
		}
		return nil
	}
	both := func(f func(z, x, y *big.Int) *big.Int) *big.Int {
		x, y := at(0), at(1)
		if x == nil || y == nil {
			return most
		}
		return least(f(new(big.Int), x, y))
	}
	if bits := narrowReads[in.Op]; bits > 0 {
		return least(ones(bits))
	}
	switch in.Op {
	case ir.OpConst:
		n := new(big.Int).SetUint64(in.Const.Word)
		if in.Const.Data != "" {
			n.SetBytes([]byte(in.Const.Data))
		}
		return n
	case ir.OpView, "itob", "-", "b-", "shr":
		return least(at(0))
	case "/", "b/":
		if by := constant(1); by != nil && by.Sign() > 0 && at(0) != nil {
			return least(by.Quo(at(0), by))
		}
		return least(at(0))
	case "%", "b%":
		if by := at(1); by != nil && by.Sign() > 0 {
			return least(by.Sub(by, big.NewInt(1)))
		}
	case "&":
		x, y := at(0), at(1)
		if x.Cmp(y) > 0 {
			x = y
		}
		return least(x)
	case "+", "b+":
		return both((*big.Int).Add)
	case "*", "b*":
		return both((*big.Int).Mul)
	case "concat": // zeros in front
		if d := b.made(in.Args[0]); d != nil && d.Op == "bzero" {
			return least(at(1))
		}
	case "b|":
		if d := b.made(in.Args[1]); d != nil && d.Op == "bzero" {
			return least(at(0))
		}
	}
	return most
}

// arithmeticOps are those that calculate, and not only on bits.
var arithmeticOps = map[token.Token]bool{token.ADD: true, token.SUB: true, token.MUL: true, token.QUO: true, token.REM: true}

// calculated lowers x op y for two values of one type.
func (b *body) calculated(op token.Token, x, y *ir.Value) *ir.Value {
	t := x.Type
	bits, _ := integer(t)
	if bits == 64 {
		return b.one(wordOps[op], t, x, y)
	}
	var most *big.Int // only a sum and a product can be too large
	switch op {
	case token.ADD:
		most = new(big.Int).Add(b.top(x), b.top(y))
	case token.MUL:
		most = new(big.Int).Mul(b.top(x), b.top(y))
	}
	test := most != nil && uint64(most.BitLen()) > bits
	if bits < 64 {
		v := b.one(wordOps[op], t, x, y)
		if test {
			b.assert(b.one("<=", ir.Bool, v, b.num(ones(bits).Uint64())), "")
		}
		return v
	}
	y = b.trimmed(y)
	x = b.trimmed(x)
	v := b.one(largeOps[op], ir.Big, x, y)
	if test || most != nil && b.long(b.made(v)) > 64 { // the result has no zeros in front
		b.assert(b.one("<=", ir.Bool, b.one("len", ir.Uint, v), b.num(bits/8)), "")
	}
	return b.padded(v, t)
}

// padded puts zeros in front of a result of byte math that fits t.
func (b *body) padded(v *ir.Value, t ir.Type) *ir.Value {
	bits, _ := integer(t)
	return b.one("b|", t, v, b.one("bzero", ir.Bytes, b.num(bits/8)))
}

// long is what the proof of the limits knows about the bytes of a result. No
// operand of byte math has more than 64 on AVM 13, so a longer one needs a test.
func (b *body) long(in *ir.Instr) int {
	if in == nil {
		return 64
	}
	of := func(i int) int { return min(b.long(b.made(b.real(in.Args[i]))), 64) }
	switch in.Op {
	case ir.OpConst:
		return len(in.Const.Data)
	case "b+":
		return max(of(0), of(1)) + 1
	case "b*":
		return of(0) + of(1)
	case "b-", "b/":
		return of(0)
	case "b%":
		return min(of(0), of(1))
	}
	return 64
}

// trimmed takes the zeros in front from an operand of byte math that is a
// constant or a result of byte math. Nothing else uses such a value.
func (b *body) trimmed(v *ir.Value) *ir.Value {
	in := b.made(b.real(v))
	switch {
	case in == nil:
	case in.Op == ir.OpConst:
		in.Const = ir.Const{Type: ir.Big, Data: strings.TrimLeft(in.Const.Data, "\x00")}
		in.Res[0].Type = ir.Big
		return in.Res[0]
	case in.Op == "b|":
		zeros := b.made(in.Args[1])
		if zeros == nil || zeros.Op != "bzero" || in.Args[0].Type != ir.Big {
			break
		}
		size := b.made(zeros.Args[0])
		b.cur.Code = slices.DeleteFunc(b.cur.Code, func(i *ir.Instr) bool { return i == in || i == zeros || i == size })
		return in.Args[0]
	}
	return v
}

// smallBits lowers & | ^ &^ on types below uint64. The result always fits.
func (b *body) smallBits(op token.Token, x, y *ir.Value) *ir.Value {
	if op == token.AND_NOT {
		op, y = token.AND, b.one("~", ir.Uint, y)
	}
	return b.one(wordOps[op], x.Type, x, y)
}

// shiftBits lowers << and >>. The result has the type of the left operand, and
// bits that leave it are lost, as in Go. The count can have another type.
func (b *body) shiftBits(e *ast.BinaryExpr) *ir.Value {
	x, y := b.expr(e.X), b.expr(e.Y)
	bits, fixed := integer(x.Type)
	if !fixed {
		b.fail(e.OpPos, "E_TYPE", "operator %s is not defined on %s%s", e.Op, x.Type, b.calculate(e.Op, x.Type))
	}
	if n, word := integer(y.Type); !word || n > 64 {
		b.fail(e.OpPos, "E_TYPE", "operator %s on %s and %s", e.Op, x.Type, y.Type)
	}
	count := -1
	if in := b.made(b.real(y)); in != nil && in.Op == ir.OpConst {
		if in.Const.Word >= bits {
			b.fail(e.Y.Pos(), "E_TYPE", "%s has %d bits, so nothing is left after this shift", x.Type, bits)
		}
		count = int(in.Const.Word)
	} else if b.whole(e.Y, -1) { // an expression whose steps the program calculates
		if n, _ := b.compute(e.Y, -1); n.Cmp(new(big.Int).SetUint64(bits)) >= 0 {
			b.fail(e.Y.Pos(), "E_TYPE", "%s has %d bits, so nothing is left after this shift", x.Type, bits)
		}
	}
	// A machine word refuses a count from 64 on. A shorter type refuses one from
	// its own width on.
	inside := bits >= 64 || count >= 0
	if most := b.top(y); most != nil && most.Cmp(new(big.Int).SetUint64(bits)) < 0 {
		inside = true
	}
	switch {
	case bits < 64 && !inside && e.Op == token.SHR:
		b.assert(b.one("<", ir.Bool, y, b.num(bits)), "")
		return b.one("shr", x.Type, x, y)
	case bits < 64 && !inside: // the value stands at the top of the word, so that the word tests the count
		v := b.one("shl", ir.Uint, x, b.one("+", ir.Uint, y, b.num(64-bits)))
		return b.one("shr", x.Type, v, b.num(64-bits))
	case bits == 64 || bits < 64 && e.Op == token.SHR:
		return b.one(wordOps[e.Op], x.Type, x, y)
	case bits < 64:
		v := b.one("shl", ir.Uint, x, y)
		if count >= 0 && uint64(b.top(x).BitLen()+count) <= bits {
			return b.one(ir.OpView, x.Type, v)
		}
		return b.one("&", x.Type, v, b.num(ones(bits).Uint64()))
	}
	// 2 to the power of y. There is no such bit from y = bits on.
	var by *ir.Value
	if count >= 0 {
		by = b.lit(ir.Const{Type: ir.Big, Data: string(new(big.Int).Lsh(big.NewInt(1), uint(count)).Bytes())})
	} else {
		at := b.one("-", ir.Uint, b.num(bits-1), y)
		by = b.one("setbit", ir.Big, b.one("bzero", ir.Big, b.num(bits/8)), at, b.num(1))
	}
	if e.Op == token.SHR {
		return b.padded(b.one("b/", ir.Big, x, by), x.Type)
	}
	v := b.one("concat", ir.Bytes, b.one("bzero", ir.Bytes, b.num(bits/8)), b.one("b*", ir.Big, x, by))
	from := b.one("-", ir.Uint, b.one("len", ir.Uint, v), b.num(bits/8))
	return b.one("extract3", x.Type, v, from, b.num(bits/8))
}

// number also reads an expression over constants without a type, such as 2*8+1,
// where the context fixes another type than uint64.
func (b *body) number(e ast.Expr, t ir.Type) (ir.Const, bool) {
	c, ok := b.unit.number(e, t)
	if ok || t == ir.Uint || !isInteger(t) || b.numeral(e) != nil {
		return c, ok
	}
	n := b.outermost(e)
	if b.unsettled(e) {
		n, _ = b.compute(e, -1)
	}
	if n == nil {
		return c, ok
	}
	b.holds(e, n, t)
	return figure(n, t), true
}

// outermost returns the value of min or max over constants without a type, and
// nil for anything else. As a uint64 such a call stays one of the program.
func (b *body) outermost(e ast.Expr) (best *big.Int) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) < 2 || call.Ellipsis.IsValid() {
		return nil
	}
	name := b.calls(call)
	if _, local := b.find(name); local || name != "min" && name != "max" {
		return nil
	}
	for _, a := range call.Args {
		n := b.outermost(a)
		if b.unsettled(a) {
			n, _ = b.compute(a, -1)
		}
		if n == nil {
			return nil
		}
		if best == nil || n.Cmp(best) == map[string]int{"min": -1, "max": 1}[name] {
			best = n
		}
	}
	return best
}

// unsettled reports an expression over constants that has no type of its own.
func (b *body) unsettled(e ast.Expr) bool {
	if !b.whole(e, -1) {
		return false
	}
	_, t := b.compute(e, -1)
	return t == ""
}

// exact evaluates an operator on constants. A value that does not fit is an
// error here and not in the call. The program still calculates in uint64 itself
// if it can. The optimizer finds the shorter form.
func (b *body) exact(e ast.Expr) (*ir.Value, bool) {
	if b.staying[e] || !b.whole(e, -1) {
		return nil, false
	}
	n, t := b.compute(e, -1)
	if t == "" {
		t = ir.Uint
		b.holds(e, n, t)
	}
	if base(t) == ir.Uint {
		b.steps = map[ast.Expr]figured{}
		stays, steps := b.stays(e), b.steps
		if b.steps = nil; stays {
			if b.staying == nil {
				b.staying = map[ast.Expr]bool{}
			}
			for part, s := range steps { // all of them stay too, so none has to be asked again
				if s.t == "" || base(s.t) == ir.Uint {
					b.staying[part] = true
				}
			}
			return nil, false
		}
	}
	return b.lit(figure(n, t)), true
}

// stays reports whether every step of an expression over constants fits uint64.
func (b *body) stays(e ast.Expr) bool {
	switch x := e.(type) {
	case *ast.ParenExpr:
		return b.stays(x.X)
	case *ast.BinaryExpr:
		if !b.stays(x.X) || !b.stays(x.Y) {
			return false
		}
		if by, _ := b.compute(x.Y, -1); (x.Op == token.SHL || x.Op == token.SHR) && by.Cmp(big.NewInt(64)) >= 0 {
			return false
		}
	}
	n, _ := b.compute(e, -1)
	return n.IsUint64()
}

// zero reports a constant divisor that is zero.
func (b *body) zeroOf(e ast.Expr) bool {
	if !b.whole(e, -1) {
		return false
	}
	n, _ := b.compute(e, -1)
	return n.Sign() == 0
}

// later is a constant without a type in front of what gives it one.
type later struct {
	of    ast.Expr
	block *ir.Block
	at    int       // its place in the block
	in    *ir.Instr // stands there already for a number alone
}

func (b *body) later(e ast.Expr) *later {
	l := &later{of: e, block: b.cur, at: len(b.cur.Code)}
	if b.numeral(e) != nil {
		done := b.here(e)
		b.num(0)
		done()
		l.in = b.cur.Code[l.at]
	}
	return l
}

// settle gives the constant its type and puts it into its place, which moves the
// others behind it. The result is nil if it has no such type.
func (b *body) settle(l *later, t ir.Type, others []*later) *ir.Value {
	c, ok := b.number(l.of, t)
	if l.in != nil {
		if !ok {
			return nil
		}
		l.in.Const, l.in.Res[0].Type = c, c.Type
		return l.in.Res[0]
	}
	var v *ir.Value
	end, from := b.cur, len(b.cur.Code)
	if ok {
		done := b.here(l.of)
		v = b.lit(c)
		done()
	} else if t == ir.Uint {
		v = b.expr(l.of)
	} else {
		return nil
	}
	code := slices.Clone(end.Code[from:])
	end.Code = end.Code[:from]
	l.block.Code = slices.Insert(l.block.Code, l.at, code...)
	for _, o := range others {
		if o != l && o.block == l.block {
			o.at += len(code)
		}
	}
	return v
}

// settledLate evaluates an expression over constants and an operand behind it
// that gives it its type.
func (b *body) settledLate(e *ast.BinaryExpr) (x, y *ir.Value) {
	l := b.later(e.X)
	y = b.expr(e.Y)
	if x = b.settle(l, y.Type, nil); x == nil {
		x = b.settle(l, ir.Uint, nil) // no operator takes both
	}
	return x, y
}
