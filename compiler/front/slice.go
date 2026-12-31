package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// slice lowers v[i:j]. One instruction checks both bounds after v, i and j have
// been evaluated. It traps unless i <= j and j is not behind the end.
func (b *body) slice(e *ast.SliceExpr) *ir.Value {
	v := b.expr(e.X)
	if base(v.Type) == ir.String {
		b.fail(e.Pos(), "E_TYPE", "a slice could cut a character in two: slice StringBytes of the string")
	}
	if b.split[v.Type] && !text(v.Type) {
		b.fail(e.Pos(), "E_TYPE", "%s has no slices: the types of its constraint are over different types", shown(v.Type))
	}
	l := b.layout(v.Type)
	if base(v.Type) != ir.Bytes && (l == nil || !l.list || b.layout(l.of).dynamic || b.layout(l.of).flag) {
		b.fail(e.Pos(), "E_TYPE", "%s has no slices", v.Type)
	}
	if e.Low == nil && e.High == nil && l != nil && l.of == "byte" && l.n > 0 {
		return b.one(ir.OpView, ir.Bytes, v) // all of a fixed array, as Encode
	}
	from, to := b.num(0), (*ir.Value)(nil)
	if e.Low != nil {
		from = b.want(e.Low, ir.Uint)
	}
	switch {
	case e.High != nil:
		to = b.want(e.High, ir.Uint)
	case base(v.Type) == ir.Bytes && e.Low == nil:
		return v
	case base(v.Type) == ir.Bytes:
		to = b.one("len", ir.Uint, v)
	default:
		to = b.count(l, v)
	}
	if base(v.Type) == ir.Bytes {
		return b.one("substring3", v.Type, v, from, to) // a name stays, as in Go
	}
	// The elements have one width, so the bytes end where the elements do.
	at := func(i *ir.Value) *ir.Value { return b.add64(b.times(i, b.layout(l.of).size), l.base()) }
	part := b.one("substring3", ir.Bytes, v, at(from), at(to))
	if l.of == "byte" {
		return part
	}
	n := b.short16(b.one("-", ir.Uint, to, from))
	whole := v.Type // a name stays, as in Go
	if l.n > 0 {
		whole = b.listOf(l.of)
	}
	return b.one("concat", whole, n, part)
}

// search lowers the calls that look for one byte string in another, and Join.
// Each has a shared routine, which the optimizer may copy into its callers.
func (b *body) search(e *ast.CallExpr, name string) *ir.Value {
	b.arity(e, name, 2)
	x := b.expr(e.Args[0])
	t, result := x.Type, ir.Bool
	var count *ir.Value // of the elements for Join
	if l := b.layout(t); name == "Join" && l != nil && l.list {
		// What follows the offsets is each length and text in turn.
		t, result = l.of, ir.Bytes
		count = b.count(l, x)
		x = b.one("substring3", ir.Bytes, x, b.add64(b.times(count, 2), l.base()), b.one("len", ir.Uint, x))
	} else if name == "Join" {
		t = ""
	}
	if t != ir.Bytes && t != ir.String {
		b.fail(e.Args[0].Pos(), "E_TYPE", "%s is not defined on %s", name, x.Type)
	}
	y := b.want(e.Args[1], t)
	key, size := name, b.constantSize()
	if size > 0 && name[0] == 'H' {
		key += itoa(size) // the length is part of the routine
	}
	f := b.checks[routine{name: key}]
	if f == nil {
		f = &ir.Func{Name: "avm." + key, Results: []ir.Type{result}}
		b.checks[routine{name: key}] = f
		c := newBody(b.unit, f)
		c.at, c.note = b.at, "search"
		c.push()
		f.Params = []*ir.Local{c.hidden(ir.Bytes), c.hidden(ir.Bytes)}
		switch name {
		case "Join":
			f.Params = append(f.Params, c.hidden(ir.Uint))
			c.join(f.Params[0], f.Params[1], f.Params[2])
		case "Contains":
			c.contains(f.Params[0], f.Params[1])
		default:
			c.ends(f.Params[0], f.Params[1], name == "HasSuffix", size)
		}
	}
	if t == ir.String {
		x, y = b.one(ir.OpView, ir.Bytes, x), b.one(ir.OpView, ir.Bytes, y)
	}
	args, res := []*ir.Value{x, y}, b.value(result)
	if name == "Join" {
		args = append(args, count)
	}
	b.add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: args, Res: []*ir.Value{res}})
	if result == ir.Bool {
		return res
	}
	return b.one(ir.OpView, t, res)
}

// constantSize returns the length of the value that was just evaluated if it
// is a constant, or zero.
func (b *body) constantSize() int {
	i := len(b.cur.Code) - 1
	for i >= 0 && b.cur.Code[i].Op == ir.OpView {
		i--
	}
	if i < 0 || b.cur.Code[i].Op != ir.OpConst {
		return 0
	}
	return len(b.cur.Code[i].Const.Data)
}

func (b *body) size(l *ir.Local) *ir.Value { return b.one("len", ir.Uint, b.get(l)) }

// ends compares part with as many bytes at one end of all. Where all is
// shorter it compares with none, which differs, since part then has some. The
// length of part is known or zero.
func (b *body) ends(all, part *ir.Local, last bool, known int) {
	var n *ir.Value
	if known > 0 {
		n = b.num(uint64(known))
	} else {
		n = b.size(part)
	}
	n = b.one("*", ir.Uint, n, b.one(">=", ir.Uint, b.size(all), n))
	from := b.num(0)
	if last {
		from = b.one("-", ir.Uint, b.size(all), n)
	}
	piece := b.one("extract3", ir.Bytes, b.get(all), from, n)
	b.leave(ir.Return, []*ir.Value{b.one("==", ir.Bool, piece, b.get(part))})
}

// contains tries each place where part fits into all, from the last one down.
func (b *body) contains(all, part *ir.Local) {
	n, places := b.hidden(ir.Uint), b.hidden(ir.Uint)
	// An empty part is found at once, so more places than bytes do no harm.
	fits, head, try, yes, no := &ir.Block{}, &ir.Block{Turns: avm.MaxValue, Falls: true}, &ir.Block{}, &ir.Block{}, &ir.Block{}
	b.set(n, b.size(part))
	b.branch(b.one(">=", ir.Bool, b.size(all), b.get(n)), fits, no)
	b.start(fits)
	b.set(places, b.one("-", ir.Uint, b.add64(b.size(all), 1), b.get(n)))
	b.leave(ir.Jump, nil, head)
	b.start(head)
	b.branch(b.get(places), try, no)
	b.start(try)
	whole, at := b.get(all), b.one("-", ir.Uint, b.get(places), b.num(1))
	b.set(places, at)
	piece := b.one("extract3", ir.Bytes, whole, at, b.get(n))
	b.branch(b.one("==", ir.Bool, piece, b.get(part)), yes, head)
	b.start(yes)
	b.leave(ir.Return, []*ir.Value{b.flag(true)})
	b.start(no)
	b.leave(ir.Return, []*ir.Value{b.flag(false)})
}

// join walks over a uint16 length and a text for each of so many elements.
func (b *body) join(all, by, left *ir.Local) {
	out, gap, at := b.hidden(ir.Bytes), b.hidden(ir.Bytes), b.hidden(ir.Uint)
	b.set(out, b.raw(""))
	b.set(gap, b.raw(""))
	b.set(at, b.num(0))
	// An element has two bytes of offset and two of length. A fixed array has no
	// count in front of them, so 1,024 fit.
	head, more, done := &ir.Block{Turns: avm.MaxValue / 4, Falls: true}, &ir.Block{}, &ir.Block{}
	b.leave(ir.Jump, nil, head)
	b.start(head)
	b.branch(b.get(left), more, done)
	b.start(more)
	b.set(left, b.one("-", ir.Uint, b.get(left), b.num(1)))
	from := b.add64(b.get(at), 2)
	to := b.one("+", ir.Uint, from, b.offset(b.get(all), b.get(at)))
	b.set(out, b.one("concat", ir.Bytes, b.one("concat", ir.Bytes, b.get(out), b.get(gap)), b.one("substring3", ir.Bytes, b.get(all), from, to)))
	b.set(gap, b.get(by))
	b.set(at, to)
	b.leave(ir.Jump, nil, head)
	b.start(done)
	b.leave(ir.Return, []*ir.Value{b.get(out)})
}
