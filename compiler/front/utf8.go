package front

import (
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// validUTF8 calls a shared routine that walks b one character at a time. It
// accepts what Go and RFC 3629 do: no overlong forms, no surrogates and
// nothing above U+10FFFF.
func (b *body) validUTF8(v *ir.Value) *ir.Value {
	key := routine{name: "ValidUTF8"}
	f := b.checks[key]
	if f == nil {
		f = &ir.Func{Name: ".utf8", Params: []*ir.Local{{Name: "raw", Type: ir.Bytes}}, Results: []ir.Type{ir.Bool}, Slots: 1}
		b.checks[key] = f
		c := newBody(b.unit, f)
		c.at, c.note = b.at, "utf8"
		c.push()
		c.bind("raw", f.Params[0])
		c.walkUTF8()
	}
	res := b.value(ir.Bool)
	b.add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: []*ir.Value{v}, Res: []*ir.Value{res}})
	return res
}

func (b *body) walkUTF8() {
	at := b.hidden(ir.Uint)
	n := b.hidden(ir.Uint) // bytes in the current character
	b.set(at, b.num(0))
	// Each turn accepts at least one byte.
	head, end, bad := &ir.Block{Turns: avm.MaxValue}, &ir.Block{}, &ir.Block{}
	b.leave(ir.Jump, nil, head)
	b.start(head)
	need := func(ok *ir.Value) {
		next := &ir.Block{}
		b.branch(ok, next, bad)
		b.start(next)
	}
	below := func(v *ir.Value, limit uint64) *ir.Value { return b.one("<", ir.Bool, v, b.num(limit)) }
	first := &ir.Block{}
	b.branch(b.one("<", ir.Bool, b.get(at), b.one("len", ir.Uint, b.self())), first, end)
	b.start(first)
	lead := b.one("getbyte", ir.Uint, b.self(), b.get(at))
	ascii, wide := &ir.Block{}, &ir.Block{}
	b.branch(below(lead, 0x80), ascii, wide)
	b.start(ascii)
	b.set(at, b.add64(b.get(at), 1))
	b.leave(ir.Jump, nil, head)
	b.start(wide)
	// Leads are c2..f4. A stray 80..bf or an overlong c0 or c1 is below them.
	need(b.one(">=", ir.Bool, lead, b.num(0xc2)))
	need(below(lead, 0xf5))
	// Two bytes, plus one from e0 and another from f0.
	b.set(n, b.one("+", ir.Uint, b.add64(b.one(">=", ir.Uint, lead, b.num(0xe0)), 2), b.one(">=", ir.Uint, lead, b.num(0xf0))))
	need(b.one("<=", ir.Bool, b.one("+", ir.Uint, b.get(at), b.get(n)), b.one("len", ir.Uint, b.self())))
	// The second byte excludes overlong forms, surrogates and large values.
	second := b.one("getbyte", ir.Uint, b.self(), b.add64(b.get(at), 1))
	pair := b.one("|", ir.Uint, b.one("shl", ir.Uint, lead, b.num(8)), second)
	need(b.one("==", ir.Bool, b.one("shr", ir.Uint, second, b.num(6)), b.num(2)))
	for _, r := range [][2]uint64{{0xe080, 0xe09f}, {0xeda0, 0xedbf}, {0xf080, 0xf08f}, {0xf490, 0xf4bf}} {
		need(b.one("||", ir.Bool, below(pair, r[0]), b.one(">", ir.Bool, pair, b.num(r[1]))))
	}
	// The rest are plain continuation bytes: at most two of them.
	for k := uint64(2); k < 4; k++ {
		more, done := &ir.Block{}, &ir.Block{}
		b.branch(b.one(">", ir.Bool, b.get(n), b.num(k)), more, done)
		b.start(more)
		tail := b.one("getbyte", ir.Uint, b.self(), b.add64(b.get(at), k))
		need(b.one("==", ir.Bool, b.one("shr", ir.Uint, tail, b.num(6)), b.num(2)))
		b.leave(ir.Jump, nil, done)
		b.start(done)
	}
	b.set(at, b.one("+", ir.Uint, b.get(at), b.get(n)))
	b.leave(ir.Jump, nil, head)
	b.start(bad)
	b.leave(ir.Return, []*ir.Value{b.flag(false)})
	b.start(end)
	b.leave(ir.Return, []*ir.Value{b.flag(true)})
}
