package lower

import (
	"slices"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// source is what a for loop goes over. Each of its functions but item ends
// the current block.
type source struct {
	first func(yes, no *ir.Block) // before the first turn
	step  func(yes, no *ir.Block) // before each other one
	item  func() value
	count func() *ir.Value
	turns uint64
}

func (b *body) over(n *parser.For) {
	s := b.source(n.Iter, false)
	run, next, other, end := &ir.Block{Turns: s.turns, Loop: b.At}, &ir.Block{}, &ir.Block{}, &ir.Block{}
	if s.turns != avm.Unbounded {
		run.Loop = avm.Span{}
	}
	s.first(run, other)
	if b.Start(run); b.Cur != nil {
		b.assign(n.Target, s.item())
		b.loops = append(b.loops, loop{next, end})
		if b.stmts(n.Body); b.Cur != nil {
			b.Leave(ir.Jump, nil, next)
		}
		b.loops = b.loops[:len(b.loops)-1]
		if b.Start(next); b.Cur != nil {
			s.step(run, other)
		}
	}
	b.branch(other, end, n.Orelse)
	b.Start(end)
}

// source evaluates what a loop goes over, once and before the first turn.
func (b *body) source(e parser.Expr, back bool) source {
	defer b.here(e)()
	t := b.Types[e]
	uint := func(op string, x, y *ir.Value) *ir.Value { return b.Op(op, ir.Uint, x, y) }
	one := func() *ir.Value { return b.Word(ir.Uint, 1) }
	branch := func(v *ir.Value, yes, no *ir.Block) { b.Leave(ir.Branch, []*ir.Value{v}, yes, no) }
	at := func(name string) *ir.Local { return b.NewLocal(name, ir.Uint) }
	switch {
	case t.Is("builtins.reversed"):
		return b.source(e.(*parser.Call).Args[0], !back)
	case t.Is("algopy.uenumerate"):
		s, n := b.source(e.(*parser.Call).Args[0], back), at("an index")
		out := s
		if back { // n is one more than the index
			b.Set(n, s.count())
		} else {
			b.Set(n, b.Word(ir.Uint, 0))
		}
		out.step = func(yes, no *ir.Block) {
			b.Set(n, uint(map[bool]string{true: "-", false: "+"}[back], b.Get(n), one()))
			s.step(yes, no)
		}
		out.item = func() value {
			i := b.Get(n)
			if back {
				i = uint("-", i, one())
			}
			parts := []value{{t: b.Word64, v: i}, s.item()}
			return value{t: check.Type{Args: []check.Type{parts[0].t, parts[1].t}}, parts: parts}
		}
		return out
	case t.Is("algopy.urange"):
		return b.span(e.(*parser.Call), back)
	}
	i := at("a place")
	of, n, array := t.Array()
	var v value
	var in *path
	held, bytes := b.bytesInBox(e)
	if bytes {
	} else if _, _, boxed := b.boxed(e); boxed && array && !b.through(e) { // each turn reads the box, which the turn before can have changed
		in = b.path(e)
	} else {
		v = b.value(e)
	}
	s := source{turns: avm.Unbounded}
	var size *ir.Value
	switch {
	case bytes:
		size = b.inBox(held)
	case v.t.Tuple():
		size, s.turns = b.Word(ir.Uint, uint64(len(v.parts))), uint64(len(v.parts))
	case in != nil:
		if len(in.steps) == 0 && t.Sized() && !b.small(in.t) {
			b.Do("assert", b.exists(in.slot)).Message = b.missing(in.slot)
		}
		if size = in.walk().count(); t.Sized() {
			s.turns = n
		}
	case array:
		if flat(t) {
			size = b.flatCount(v)
			break
		}
		if size = b.Word(ir.Uint, n); t.Sized() {
			s.turns = n
		} else {
			size = b.codec.Count(b.Builder, b.wire(v.t, e), v.v)
		}
	default:
		size = b.extent(v)
	}
	s.count = func() *ir.Value { return size }
	if back { // i is one more than the place
		b.Set(i, size)
		s.first = func(yes, no *ir.Block) { branch(b.Get(i), yes, no) }
		s.step = func(yes, no *ir.Block) {
			b.Set(i, uint("-", b.Get(i), one()))
			branch(b.Get(i), yes, no)
		}
	} else {
		b.Set(i, b.Word(ir.Uint, 0))
		s.first = func(yes, no *ir.Block) { branch(size, yes, no) }
		s.step = func(yes, no *ir.Block) {
			b.Set(i, uint("+", b.Get(i), one()))
			branch(b.Op("<", ir.Bool, b.Get(i), size), yes, no)
		}
	}
	place := func() *ir.Value {
		if back {
			return uint("-", b.Get(i), one())
		}
		return b.Get(i)
	}
	if bytes {
		s.item = func() value {
			return value{t: b.Bytes, v: b.Op("box_extract", ir.Bytes, held.key, place(), one())}
		}
		return s
	}
	if in != nil {
		s.item = func() value {
			place := place()
			if lone(of) && !b.small(in.t) {
				p := in.walk()
				p.enter(0, func(func() *ir.Value) *ir.Value { return place }, of)
				return p.read()
			}
			all := in.whole()
			return b.unpack(of, b.codec.Read(b.Builder, b.cells(t, e), all.v, 0, place))
		}
		return s
	}
	if flat(t) {
		now := func() value { return v }
		if n, ok := e.(*parser.Name); ok && !t.Shared { // a turn sees what the one before changed
			now = func() value { return b.get(b.locals[n.Id]) }
		}
		s.item = func() value { return b.flatRead(now(), place()) }
		return s
	}
	if array {
		s.item = func() value { return b.unpack(of, b.codec.Item(b.Builder, b.cells(v.t, e), v.v, place())) }
		return s
	}
	if !v.t.Tuple() {
		s.item = func() value {
			return value{t: v.t, v: b.Op("extract3", ir.Bytes, v.v, place(), one())}
		}
		return s
	}
	s.item = func() value { return b.pick(v.parts, place()) }
	return s
}

// pick gives one of several values. The last one has no test of its own.
func (b *body) pick(parts []value, i *ir.Value) value {
	t := parts[0].t
	for _, p := range parts[1:] {
		if !p.t.Is(t.Class.Name) {
			t = b.Common(t, p.t)
		}
	}
	if len(parts) == 1 {
		return b.as(parts[0], t)
	}
	p := b.place("an item", t)
	end := &ir.Block{}
	var to []*ir.Block
	var cases []ir.Const
	for n := range parts {
		to = append(to, &ir.Block{})
		cases = append(cases, ir.Const{Type: ir.Uint, Word: uint64(n)})
	}
	from := b.Cur
	b.Leave(ir.Match, []*ir.Value{i}, to...)
	from.Cases = cases[:len(cases)-1]
	for n, v := range parts {
		b.Start(to[n])
		b.set(p, v)
		b.Leave(ir.Jump, nil, end)
	}
	b.Start(end)
	return b.get(p)
}

// span goes over a urange. PuyaPy evaluates its arguments from the last to the
// first, where Python follows the source.
func (b *body) span(n *parser.Call, back bool) source {
	args := b.Args[n]
	word := b.Word64
	var start, stop, step *ir.Value
	if len(args) == 1 {
		start, stop, step = b.Word(ir.Uint, 0), b.word(args[0], word), b.Word(ir.Uint, 1)
	} else {
		if step = b.Word(ir.Uint, 1); args[2] != nil {
			step = b.word(args[2], word)
		}
		stop = b.word(args[1], word)
		start = b.word(args[0], word)
		if args[2] != nil {
			b.Do("assert", step).Message = "Step cannot be zero"
		}
	}
	i := b.NewLocal("a number", ir.Uint)
	uint := func(op string, x, y *ir.Value) *ir.Value { return b.Op(op, ir.Uint, x, y) }
	// steps counts the turns after the first one, if there is one.
	steps := func() *ir.Value {
		return uint("/", uint("-", uint("-", stop, start), b.Word(ir.Uint, 1)), step)
	}
	s := source{turns: avm.Unbounded, item: func() value { return value{t: word, v: b.Get(i)} }}
	s.count = func() *ir.Value {
		yes, no := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{b.Op("<", ir.Bool, start, stop)}, yes, no)
		return b.choose(word, yes, no, func() value { return value{t: word, v: uint("+", steps(), b.Word(ir.Uint, 1))} },
			func() value { return value{t: word, v: b.Word(ir.Uint, 0)} }).v
	}
	if !back {
		b.Set(i, start)
		s.first = func(yes, no *ir.Block) {
			b.Leave(ir.Branch, []*ir.Value{b.Op("<", ir.Bool, b.Get(i), stop)}, yes, no)
		}
		s.step = func(yes, no *ir.Block) {
			b.Set(i, uint("+", b.Get(i), step))
			s.first(yes, no)
		}
		return s
	}
	s.first = func(yes, no *ir.Block) {
		some := &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{b.Op("<", ir.Bool, start, stop)}, some, no)
		b.Start(some)
		b.Set(i, uint("+", start, uint("*", steps(), step)))
		b.Leave(ir.Jump, nil, yes)
	}
	s.step = func(yes, no *ir.Block) {
		more := &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{b.Op("==", ir.Bool, b.Get(i), start)}, no, more)
		b.Start(more)
		b.Set(i, uint("-", b.Get(i), step))
		b.Leave(ir.Jump, nil, yes)
	}
	return s
}

// match compares bytes with bytes also for a BigUInt, like PuyaPy, so that 1
// with a zero in front is not 1. The values of all cases are read first.
func (b *body) match(n *parser.Match) {
	v := b.value(n.Subject)
	other, end := &ir.Block{}, &ir.Block{}
	bodies := make([]*ir.Block, len(n.Cases))
	type test struct {
		v  *ir.Value
		to *ir.Block
	}
	var tests []test
	var cases []ir.Const
	var to []*ir.Block
	constant := true
	last := other
	for i, k := range n.Cases {
		bodies[i] = &ir.Block{}
		list := []parser.Pattern{k.Pattern}
		if or, ok := k.Pattern.(*parser.MatchOr); ok {
			list = or.Patterns
		}
		for _, p := range list {
			e := b.Patterns[p]
			if e == nil { // the wildcard
				last = bodies[i]
				continue
			}
			from := len(b.Cur.Code)
			x := b.word(e, v.t)
			tests = append(tests, test{x, bodies[i]})
			made := b.Cur.Code[from:]
			if len(made) != 1 || made[0].Op != ir.OpConst {
				constant = false
				continue
			}
			if slices.Contains(cases, made[0].Const) {
				b.Fail(p, "E_FLOW", "an earlier case has the same value")
			}
			cases, to = append(cases, made[0].Const), append(to, bodies[i])
		}
	}
	switch {
	case len(tests) == 0:
		b.Leave(ir.Jump, nil, last)
	case constant:
		b.Leave(ir.Match, []*ir.Value{v.v}, append(to, last)...)
		b.Fn.Blocks[len(b.Fn.Blocks)-1].Cases = cases
	default:
		for i, t := range tests {
			next := last
			if i < len(tests)-1 {
				next = &ir.Block{}
			}
			b.Leave(ir.Branch, []*ir.Value{b.Op("==", ir.Bool, v.v, t.v)}, t.to, next)
			if next != last {
				b.Start(next)
			}
		}
	}
	for i, k := range n.Cases {
		b.branch(bodies[i], end, k.Body)
	}
	b.branch(other, end, nil)
	b.Start(end)
}
