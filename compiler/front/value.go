package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

func (b *body) short16(n *ir.Value) *ir.Value {
	return b.op("extract", []ir.Type{ir.Bytes}, []string{"6", "2"}, b.one("itob", ir.Bytes, n))[0]
}

func (b *body) add64(v *ir.Value, n uint64) *ir.Value {
	if n == 0 {
		return v
	}
	return b.one("+", ir.Uint, v, b.num(n))
}

func (b *body) times(v *ir.Value, n uint64) *ir.Value {
	if n == 1 {
		return v
	}
	return b.one("*", ir.Uint, v, b.num(n))
}

func (b *body) equal(x, y *ir.Value) { b.assert(b.one("==", ir.Bool, x, y), "") }

func (b *body) offset(v, at *ir.Value) *ir.Value { return b.one("extract_uint16", ir.Uint, v, at) }

// encode returns the ARC-4 encoding of a value.
func (b *body) encode(v *ir.Value) *ir.Value {
	bits, ok := width(v.Type)
	switch {
	case flags(v.Type):
		return b.one("setbit", ir.Bytes, b.raw("\x00"), b.num(0), v)
	case bits == 64:
		return b.one("itob", ir.Bytes, v)
	case ok && bits < 64:
		return b.op("extract", []ir.Type{ir.Bytes}, []string{itoa(8 - int(bits/8)), itoa(int(bits / 8))}, b.one("itob", ir.Bytes, v))[0]
	case text(v.Type):
		// uint16 byte count, then the payload. AVM values never exceed 4096 bytes.
		n := b.short16(b.one("len", ir.Uint, v))
		return b.one("concat", ir.Bytes, n, b.one(ir.OpView, ir.Bytes, v))
	}
	return b.one(ir.OpView, ir.Bytes, v)
}

// tuple appends the encoding of a tuple to prefix. Offsets count from its end.
func (b *body) tuple(prefix string, vs []*ir.Value) *ir.Value {
	var types []ir.Type
	for _, v := range vs {
		types = append(types, v.Type)
	}
	if len(vs) == 0 {
		return b.raw(prefix)
	}
	var out *ir.Value
	if prefix != "" {
		out = b.raw(prefix)
	}
	add := func(v *ir.Value) {
		if out == nil {
			out = v
		} else {
			out = b.one("concat", ir.Bytes, out, v)
		}
	}
	shapes := b.shapes(types)
	_, places, _ := tupleShape(shapes)
	tails := make([]*ir.Value, len(vs))
	for i, v := range vs {
		if shapes[i].dynamic {
			tails[i] = b.encode(v)
		}
	}
	var next *ir.Value // offset of the next tail
	for i, v := range vs {
		switch {
		case shapes[i].flag:
			if places[i].bit == 0 {
				add(b.raw("\x00"))
			}
			out = b.one("setbit", ir.Bytes, out, b.num(8*(uint64(len(prefix))+places[i].at)+places[i].bit), v)
		case shapes[i].dynamic:
			if next == nil {
				next = b.num(head(shapes, places))
			}
			add(b.short16(next))
			next = b.one("+", ir.Uint, next, b.one("len", ir.Uint, tails[i]))
		default:
			add(b.encode(v))
		}
	}
	for _, tail := range tails {
		if tail != nil {
			add(tail)
		}
	}
	return out
}

// routine names a function that the compiler writes and all uses share: the
// strict decoder of a type, or a helper with a name. A record can have any name,
// so a helper never stands for a type.
type routine struct {
	name string
	of   ir.Type
}

// accept is the strict decoder. It returns the value of t whose canonical
// encoding is exactly raw, and traps when there is none.
func (b *body) accept(t ir.Type, raw *ir.Value) *ir.Value {
	if flags(t) {
		b.equal(b.one("len", ir.Uint, raw), b.num(1))
		word := b.one("btoi", ir.Uint, raw)
		b.assert(b.one("!", ir.Bool, b.one("&", ir.Uint, word, b.num(127))), "")
		return b.one("!=", t, word, b.num(0))
	}
	b.check(t, raw)
	return b.part(t, raw)
}

// part turns a complete encoding into a value.
func (b *body) part(t ir.Type, raw *ir.Value) *ir.Value {
	if bits, ok := width(t); ok && bits <= 64 {
		return b.one("btoi", t, raw)
	}
	if text(t) {
		raw = b.op("extract", []ir.Type{ir.Bytes}, []string{"2", "0"}, raw)[0]
	}
	return b.one(ir.OpView, t, raw)
}

// check traps unless raw is the canonical encoding of some value of t.
func (b *body) check(t ir.Type, raw *ir.Value) {
	t = b.plainType(t) // one routine for equal encodings
	l := b.layout(t)
	switch {
	case t == ir.Bytes || t == ir.String:
		b.equal(b.add64(b.offset(raw, b.num(0)), 2), b.one("len", ir.Uint, raw))
	case !l.dynamic && !l.loose:
		b.equal(b.one("len", ir.Uint, raw), b.num(l.size))
	default:
		f := b.checks[routine{of: t}]
		if f == nil {
			// No source name starts with a dot.
			f = &ir.Func{Name: ".check" + itoa(len(b.checks)), Params: []*ir.Local{{Name: "raw", Type: ir.Bytes}}, Slots: 1}
			b.checks[routine{of: t}] = f
			c := newBody(b.unit, f)
			c.at, c.note = b.at, "decode"
			c.push()
			c.bind("raw", f.Params[0])
			if l.list {
				c.checkArray(l)
			} else {
				c.checkTuple(l)
			}
			c.leave(ir.Return, nil)
		}
		b.add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: []*ir.Value{raw}})
	}
}

// self is the only parameter of a check.
func (b *body) self() *ir.Value { return b.get(b.fn.Params[0]) }

func (b *body) checkTuple(l *layout) {
	shapes := b.shapes(l.types)
	_, places, _ := tupleShape(shapes)
	size := head(shapes, places)
	dynamic := false
	for i, t := range l.types {
		at, last := places[i], i+1 == len(shapes) || !shapes[i+1].flag
		switch {
		case shapes[i].flag:
			if last && at.bit < 7 && !b.lax {
				b.clear(b.one("getbyte", ir.Uint, b.self(), b.num(at.at)), b.num(0x7f>>at.bit))
			}
		case shapes[i].dynamic:
			if !dynamic {
				b.equal(b.offset(b.self(), b.num(at.at)), b.num(size))
			}
			dynamic = true
			from, to := b.extent(b.self(), shapes, places, i)
			b.check(t, b.one("substring3", ir.Bytes, b.self(), from, to))
		case b.layout(t).loose:
			b.check(t, b.one("extract3", ir.Bytes, b.self(), b.num(at.at), b.num(shapes[i].size)))
		}
	}
	if !dynamic {
		b.equal(b.one("len", ir.Uint, b.self()), b.num(size))
	}
}

// clear requires the masked bits of a byte to be zero.
func (b *body) clear(v, mask *ir.Value) {
	b.assert(b.one("!", ir.Bool, b.one("&", ir.Uint, v, mask)), "")
}

// extent returns where the tail of dynamic member i starts and ends.
func (b *body) extent(v *ir.Value, shapes []shape, places []place, i int) (from, to *ir.Value) {
	from = b.offset(v, b.num(places[i].at))
	for j := i + 1; j < len(shapes); j++ {
		if shapes[j].dynamic {
			return from, b.offset(v, b.num(places[j].at))
		}
	}
	return from, b.one("len", ir.Uint, v)
}

func (b *body) checkArray(l *layout) {
	of := b.layout(l.of)
	base := l.base()
	size := func() *ir.Value { return b.one("len", ir.Uint, b.self()) }
	each := func(from, to func(i *ir.Value) *ir.Value) {
		b.push()
		defer b.pop()
		i := b.hidden(ir.Uint)
		b.set(i, b.num(0))
		turns := l.n
		if turns == 0 {
			// Each element, or its offset, has bytes of its own. The first turn
			// without them traps.
			width := of.size
			if of.dynamic {
				width = 2
			}
			turns = avm.MaxValue/width + 1
		}
		b.repeat(i, byOne, turns, avm.Span{}, func() *ir.Value { return b.count(l, b.self()) }, func() {
			b.check(l.of, b.one("substring3", ir.Bytes, b.self(), from(b.get(i)), to(b.get(i))))
		})
	}
	switch {
	case of.flag:
		n := b.count(l, b.self())
		b.equal(b.add64(b.one("/", ir.Uint, b.add64(n, 7), b.num(8)), base), size())
		if b.lax {
			return
		}
		// The last byte has 8 minus n mod 8 spare bits, or none.
		spare := b.one("shr", ir.Uint, b.num(255), b.add64(b.one("&", ir.Uint, b.add64(b.count(l, b.self()), 7), b.num(7)), 1))
		b.clear(b.one("getbyte", ir.Uint, b.self(), b.one("-", ir.Uint, size(), b.num(1))), spare)
	case !of.dynamic:
		b.equal(b.add64(b.times(b.count(l, b.self()), of.size), base), size())
		if of.loose {
			start := func(i *ir.Value) *ir.Value { return b.add64(b.times(i, of.size), base) }
			each(start, func(i *ir.Value) *ir.Value { return b.add64(start(i), of.size) })
		}
	default:
		// Each offset must be the end of the element before it.
		at := b.hidden(ir.Uint)
		b.set(at, b.add64(b.times(b.count(l, b.self()), 2), base))
		each(func(i *ir.Value) *ir.Value {
			from, to := b.element(l, b.self(), i)
			b.equal(from, b.get(at))
			b.set(at, to)
			return from
		}, func(i *ir.Value) *ir.Value { return b.get(at) })
		b.equal(b.get(at), size())
	}
}

// base is the size of the count in front of the elements.
func (l *layout) base() uint64 {
	if l.n == 0 {
		return 2
	}
	return 0
}

func (b *body) count(l *layout, v *ir.Value) *ir.Value {
	if l.n > 0 {
		return b.num(l.n)
	}
	return b.offset(v, b.num(0))
}

// element returns where dynamic element i starts and ends. The index must be
// in bounds. The offset after the last one reads the first tail, which exists.
func (b *body) element(l *layout, v, i *ir.Value) (from, to *ir.Value) {
	base := l.base()
	from = b.add64(b.offset(v, b.add64(b.times(i, 2), base)), base)
	next := b.add64(b.offset(v, b.add64(b.times(i, 2), base+2)), base)
	more := b.one("<", ir.Bool, b.add64(i, 1), b.count(l, v))
	return from, b.one("select", ir.Uint, b.one("len", ir.Uint, v), next, more)
}

// hidden allocates a local that the source cannot name.
func (b *body) hidden(t ir.Type) *ir.Local {
	l := &ir.Local{Name: "." + itoa(b.slots), Type: t, Slot: b.slots}
	b.bind(l.Name, l)
	return l
}

// step is one field or index of a path through an aggregate.
type step struct {
	in    *layout
	field int       // of a record
	index *ir.Value // of an array
}

func (s step) of() ir.Type {
	if s.in.list {
		return s.in.of
	}
	return s.in.types[s.field]
}

// bound checks the index. Reading a static element checks it anyway, except
// for spare bits and before an update.
func (b *body) bound(s step, v *ir.Value) {
	b.assert(b.one("<", ir.Bool, s.index, b.count(s.in, v)), "")
}

// where locates the part that a step selects: a bit for a bool, a start and an
// end for a dynamic type and otherwise just a start.
func (b *body) where(s step, v *ir.Value) (from, to *ir.Value) {
	of := b.layout(s.of())
	if s.in.list {
		switch base := s.in.base(); {
		case of.flag:
			return b.add64(s.index, 8*base), nil
		case of.dynamic:
			return b.element(s.in, v, s.index)
		default:
			return b.add64(b.times(s.index, of.size), base), nil
		}
	}
	shapes := b.shapes(s.in.types)
	_, places, _ := tupleShape(shapes)
	p := places[s.field]
	switch {
	case of.flag:
		return b.num(8*p.at + p.bit), nil
	case of.dynamic:
		return b.extent(v, shapes, places, s.field)
	}
	return b.num(p.at), nil
}

// read selects one part of an aggregate.
func (b *body) read(s step, v *ir.Value) *ir.Value {
	if of := b.layout(s.of()); s.in.list && (of.flag || of.dynamic) {
		b.bound(s, v)
	}
	return b.pick(s, v)
}

// pick is read for an index that is in bounds.
func (b *body) pick(s step, v *ir.Value) *ir.Value {
	from, to := b.where(s, v)
	return b.cut(s.of(), v, from, to)
}

// cut takes a value of type t out of the bytes v.
func (b *body) cut(t ir.Type, v, from, to *ir.Value) *ir.Value {
	of := b.layout(t)
	switch {
	case of.flag:
		return b.one("getbit", t, v, from)
	case text(t):
		return b.one("substring3", t, v, b.add64(from, 2), to)
	case of.dynamic:
		return b.one("substring3", t, v, from, to)
	}
	_, number := width(t)
	if op := map[uint64]string{1: "getbyte", 2: "extract_uint16", 4: "extract_uint32", 8: "extract_uint64"}[of.size]; op != "" && number {
		return b.one(op, t, v, from)
	}
	return b.part(t, b.one("extract3", ir.Bytes, v, from, b.num(of.size)))
}

// write returns a copy of v with one part replaced. The index is in bounds.
func (b *body) write(s step, v, part *ir.Value) *ir.Value {
	of := b.layout(s.of())
	from, to := b.where(s, v)
	switch {
	case of.flag:
		return b.one("setbit", v.Type, v, from, part)
	case !of.dynamic:
		return b.one("replace3", v.Type, v, from, b.encode(part))
	}
	raw := b.encode(part)
	out := b.one("concat", ir.Bytes, b.one("substring3", ir.Bytes, v, b.num(0), from), raw)
	out = b.one("concat", ir.Bytes, out, b.one("substring3", ir.Bytes, v, to, b.one("len", ir.Uint, v)))
	more, less := b.one("len", ir.Uint, raw), b.one("-", ir.Uint, to, from)
	if !s.in.list {
		shapes := b.shapes(s.in.types)
		_, places, _ := tupleShape(shapes)
		for j := s.field + 1; j < len(shapes); j++ {
			if shapes[j].dynamic {
				at := b.num(places[j].at)
				moved := b.one("-", ir.Uint, b.one("+", ir.Uint, b.offset(out, at), more), less)
				out = b.one("replace3", ir.Bytes, out, at, b.short16(moved))
			}
		}
		return b.one(ir.OpView, v.Type, out)
	}
	base := s.in.base()
	at := b.add64(b.times(s.index, 2), base+2)
	end := b.add64(b.times(b.count(s.in, v), 2), base)
	return b.one(ir.OpView, v.Type, b.shifted(out, at, end, more, less))
}

// shifted adds more to each offset of v from at to end and takes less away.
// Either can be nil.
func (b *body) shifted(v, at, end, more, less *ir.Value) *ir.Value {
	if b.target.Limited {
		if more == nil {
			more = b.num(0)
		}
		if less == nil {
			less = b.num(0)
		}
		return b.shift(v, at, end, more, less)
	}
	// Shift all offsets at once. As one large number with 16 bits for each
	// offset they never carry into each other.
	heads := b.one("substring3", ir.Bytes, v, at, end)
	zeros := b.one("bzero", ir.Bytes, b.one("len", ir.Uint, heads))
	ones := b.one("b/", ir.Bytes, b.one("b~", ir.Bytes, zeros), b.raw("\xff\xff"))
	scaled := func(n *ir.Value) *ir.Value {
		return b.one("b*", ir.Bytes, ones, b.one("itob", ir.Bytes, n))
	}
	moved := heads
	if more != nil {
		moved = b.one("b+", ir.Bytes, moved, scaled(more))
	}
	if less != nil {
		moved = b.one("b-", ir.Bytes, moved, scaled(less))
	}
	return b.one("replace3", ir.Bytes, v, at, b.one("b|", ir.Bytes, moved, zeros))
}

// shift calls a shared routine that adds up and subtracts down from each offset
// between at and end. It does so one by one, where byte math has a limit.
func (b *body) shift(v, at, end, up, down *ir.Value) *ir.Value {
	key := routine{name: "shift"}
	f := b.checks[key]
	if f == nil {
		f = &ir.Func{Name: ".shift", Results: []ir.Type{ir.Bytes}}
		b.checks[key] = f
		c := newBody(b.unit, f)
		c.at, c.note = b.at, "offsets"
		c.push()
		param := func(t ir.Type) *ir.Local {
			f.Params = append(f.Params, c.hidden(t))
			return f.Params[len(f.Params)-1]
		}
		v, at, end, up, down := param(ir.Bytes), param(ir.Uint), param(ir.Uint), param(ir.Uint), param(ir.Uint)
		i := c.hidden(ir.Uint)
		c.set(i, c.num(0))
		turns := func() *ir.Value {
			return c.one("/", ir.Uint, c.one("-", ir.Uint, c.get(end), c.get(at)), c.num(2))
		}
		c.repeat(i, byOne, avm.MaxValue/2, avm.Span{}, turns, func() {
			place := func() *ir.Value { return c.one("+", ir.Uint, c.get(at), c.times(c.get(i), 2)) }
			moved := c.one("-", ir.Uint, c.one("+", ir.Uint, c.offset(c.get(v), place()), c.get(up)), c.get(down))
			c.set(v, c.one("replace3", ir.Bytes, c.get(v), place(), c.short16(moved)))
		})
		c.leave(ir.Return, []*ir.Value{c.get(v)})
	}
	res := b.value(ir.Bytes)
	b.add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: []*ir.Value{v, at, end, up, down}, Res: []*ir.Value{res}})
	return res
}

// step resolves one selector or index on a value.
func (b *body) step(v ir.Type, e ast.Expr) step {
	l := b.layout(v)
	switch e := e.(type) {
	case *ast.SelectorExpr:
		if l != nil {
			for i, name := range l.names {
				if name == e.Sel.Name {
					return step{in: l, field: i}
				}
			}
		}
		b.uncalled(v, e.Sel)
		b.fail(e.Sel.Pos(), "E_TYPE", "%s has no field %s%s", v, e.Sel.Name, b.lacks(v, e.Sel.Name))
	case *ast.IndexExpr:
		if base(v) == ir.Bytes {
			b.unchanged(e)
		}
		if l == nil || !l.list {
			b.fail(e.Pos(), "E_TYPE", "%s has no elements", v)
		}
		return step{in: l, index: b.want(e.Index, ir.Uint)}
	}
	b.fail(e.Pos(), "E_TYPE", "expected a field or an element")
	return step{}
}

// steps lists the fields and indices behind the first operand of e, last first.
func steps(e ast.Expr) (path []ast.Expr, base ast.Expr) {
	for {
		switch s := e.(type) {
		case *ast.SelectorExpr:
			path, e = append(path, s), s.X
		case *ast.IndexExpr:
			path, e = append(path, s), s.X
		case *ast.ParenExpr: // (*p)[i]
			if _, ok := s.X.(*ast.StarExpr); !ok {
				return path, e
			}
			e = s.X
		default:
			return path, e
		}
	}
}

func (b *body) unchanged(e *ast.IndexExpr) {
	b.fail(e.Pos(), "E_TYPE", "bytes cannot be changed in place: use SetByte or Replace")
}

// update replaces one part of a mutable local or of a box.
func (b *body) update(e, right ast.Expr) {
	b.writable(e)
	if p := b.partOf(e); p != nil {
		p.write(b.want(right, p.t))
		return
	}
	b.copied(e)
	// A call in it can change the variable, so it is not read before.
	if _, id, t := b.place(e); id != nil && (b.changes(e) || b.changes(right)) {
		b.push()
		defer b.pop()
		e = b.settled(e)
		right = b.kept(right, t)
	}
	path, base := steps(e)
	id, ok := base.(*ast.Ident)
	if star, is := base.(*ast.StarExpr); is {
		id, ok = b.pointee(star), true
	} else if x, element := path[len(path)-1].(*ast.IndexExpr); ok && element {
		b.pointed(x)
	}
	if !ok {
		b.fetched(e, "=")
		b.fail(base.Pos(), "E_TYPE", "only a variable can be updated")
	}
	v, known := b.find(id.Name)
	b.unset(id)
	switch {
	case !known && (b.taken[b.sym(id)] || reserved(id.Name)):
		b.fail(id.Pos(), "E_TYPE", "%s is not a variable", id.Name)
	case !known:
		b.fail(id.Pos(), "E_NAME", "%s is not declared", id.Name)
	case v.local == nil:
		panic(bail{})
	case v.fixed:
		b.fail(id.Pos(), "E_TYPE", "loop binding %s cannot be assigned", id.Name)
	}
	at := b.get(v.local)
	var parts []step
	var values []*ir.Value // the aggregate that each step enters
	for i := len(path) - 1; i >= 0; i-- {
		done := b.here(path[i])
		if x, element := path[i].(*ast.IndexExpr); element && b.isBytes(at.Type) {
			b.unchanged(x)
		}
		s := b.step(at.Type, path[i])
		parts, values = append(parts, s), append(values, at)
		if i > 0 {
			at = b.read(s, at)
		} else if s.in.list {
			b.bound(s, at)
		}
		done()
	}
	last := len(parts) - 1
	part := b.want(right, parts[last].of())
	for i := last; i >= 0; i-- {
		part = b.write(parts[i], values[i], part)
	}
	b.set(v.local, part)
}

// composite lowers a record or array literal.
func (b *body) composite(e *ast.CompositeLit) *ir.Value {
	if _, ok := e.Type.(*ast.SelectorExpr); ok {
		b.fail(e.Pos(), "E_TYPE", "a transaction literal belongs in itxn.Submit")
	}
	return b.valued(e, b.typeOf(b.sized(e)))
}

// valued lowers a literal of a type, which it need not name itself.
func (b *body) valued(e *ast.CompositeLit, t ir.Type) *ir.Value {
	if t == ir.Bytes && b.binds("byte") { // the trial has refused any other than []T
		return b.inBytes(e)
	}
	l := b.layout(t)
	if l == nil || !l.compound() {
		b.fail(e.Pos(), "E_TYPE", "%s has no literal of this form", t)
	}
	if b.split[t] {
		b.fail(e.Pos(), "E_TYPE", "%s has no literal: the types of its constraint have different forms", shown(t))
	}
	if l.list && indexed(e) {
		return b.placed(e, t, l)
	}
	if !l.list {
		l = b.layout(b.behind(t)) // which has the names of the fields
		b.typesGiven(e, t)
		e = b.inOrder(e, t, l)
	}
	n := uint64(len(e.Elts))
	if l.list && n < l.n || !l.list && n < uint64(len(l.types)) {
		return b.filled(e, t, l)
	}
	if l.list && l.n > 0 && n != l.n || !l.list && n != uint64(len(l.types)) {
		b.fail(e.Pos(), "E_TYPE", "%s literal holds %d values", t, n)
	}
	prefix := ""
	if l.base() == 2 && l.list {
		if n > 65535 {
			b.fail(e.Pos(), "E_TYPE", "an array holds at most 65535 elements")
		}
		prefix = string([]byte{byte(n >> 8), byte(n)})
	}
	var vs []*ir.Value
	for i, x := range e.Elts {
		kv, keyed := x.(*ast.KeyValueExpr)
		if keyed == l.list {
			b.fail(x.Pos(), "E_TYPE", listOnly)
		}
		of := l.of
		if keyed {
			if key, ok := kv.Key.(*ast.Ident); !ok || key.Name != l.names[i] {
				b.fail(kv.Key.Pos(), "E_TYPE", "want field %s", l.names[i])
			}
			x, of = kv.Value, l.types[i]
		}
		vs = append(vs, b.want(x, of))
	}
	return b.one(ir.OpView, t, b.tuple(prefix, vs))
}
