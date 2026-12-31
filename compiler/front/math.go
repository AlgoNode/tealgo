package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

var word2 = []ir.Type{ir.Uint, ir.Uint}

// arithmetic lowers the word functions that need more than one operation.
// Operands are evaluated before the first of them.
func (b *body) arithmetic(e *ast.CallExpr, name string) *ir.Value {
	n := 2
	if name == "MulDiv" {
		n = 3
	}
	b.arity(e, name, n)
	var in []*ir.Value
	for _, a := range e.Args {
		in = append(in, b.want(a, ir.Uint))
	}
	switch name {
	case "MulDiv":
		wide := b.op("mulw", word2, nil, in[0], in[1])
		return b.one("divw", ir.Uint, wide[0], wide[1], in[2])
	case "MulWrap":
		return b.op("mulw", word2, nil, in...)[1]
	case "SubWrap": // x - y = x + ^y + 1 modulo 2^64
		in[1] = b.one("~", ir.Uint, in[1])
		in = []*ir.Value{b.op("addw", word2, nil, in...)[1], b.num(1)}
	}
	return b.op("addw", word2, nil, in...)[1]
}

// bits lowers the functions that accept either a word or bytes first.
func (b *body) bits(e *ast.CallExpr, name string) *ir.Value {
	op, rest := map[string]string{"BitLen": "bitlen", "GetBit": "getbit", "SetBit": "setbit"}[name], map[string]int{"GetBit": 1, "SetBit": 2}[name]
	b.arity(e, name, 1+rest)
	x := b.expr(e.Args[0])
	if x.Type != ir.Uint && x.Type != ir.Bytes {
		b.fail(e.Args[0].Pos(), "E_TYPE", "%s is not defined on %s", name, x.Type)
	}
	args := []*ir.Value{x}
	for _, a := range e.Args[1:] {
		args = append(args, b.want(a, ir.Uint))
	}
	out := ir.Uint
	if name == "SetBit" {
		out = x.Type
	}
	return b.one(op, out, args...)
}
