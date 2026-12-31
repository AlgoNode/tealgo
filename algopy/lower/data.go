package lower

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// named gives the ARC-4 name of a type. PuyaPy has one for every type that an
// encoded value can hold.
func (u *unit) named(t check.Type) string {
	size := func(k int) uint64 { return t.Args[k].Size }
	of, n, array := t.Array()
	switch {
	case u.nested && t.Class != nil && resources[true][t.Class.Name] != "":
		return strings.ToLower(strings.TrimPrefix(t.Class.Name, "algopy."))
	case t.Is("algopy.arc4.Address"), t.Is("algopy.Account"):
		return "address"
	case array && t.Sized():
		return fmt.Sprintf("%s[%d]", u.named(of), n)
	case array:
		return u.named(of) + "[]"
	case t.Is("algopy.arc4.Byte"):
		return "byte"
	case t.Is("algopy.arc4.UIntN"), t.Is("algopy.arc4.BigUIntN"):
		return fmt.Sprintf("uint%d", size(0))
	case t.Is("algopy.arc4.UFixedNxM"), t.Is("algopy.arc4.BigUFixedNxM"):
		return fmt.Sprintf("ufixed%dx%d", size(0), size(1))
	case t.Is("algopy.FixedBytes"):
		return fmt.Sprintf("byte[%d]", size(0))
	case t.Is("algopy.Bytes"):
		return "byte[]"
	case t.Is("algopy.BigUInt"):
		return "uint512"
	case t.Is("algopy.String"), t.Is("algopy.arc4.String"):
		return "string"
	case t.Is("builtins.bool"), t.Is("algopy.arc4.Bool"):
		return "bool"
	}
	if parts, ok := record(t); ok {
		var names []string
		for _, p := range parts {
			names = append(names, u.named(p))
		}
		return "(" + strings.Join(names, ",") + ")"
	}
	return "uint64"
}

// record gives the types of the parts of a tuple or a Struct.
func record(t check.Type) ([]check.Type, bool) {
	if t.Tuple() || t.Is("algopy.arc4.Tuple") {
		return t.Parts(), true
	}
	if t.Class == nil || !t.Class.Struct {
		return nil, false
	}
	var parts []check.Type
	for _, f := range t.Class.Fields {
		parts = append(parts, f.Type)
	}
	return parts, true
}

// wire gives the type of a value inside of an encoded one.
func (u *unit) wire(t check.Type, at any) ir.Type {
	if of, n, array := t.Array(); array {
		if t.Sized() && n == 0 {
			u.wire(of, at)
			return u.codec.Raw(u.named(t), 0)
		}
		return u.codec.Array(u.wire(of, at), n, !t.Sized())
	}
	if parts, ok := record(t); ok {
		var types []ir.Type
		for _, p := range parts {
			types = append(types, u.wire(p, at))
		}
		return u.codec.Tuple(types)
	}
	switch {
	case t.Is("algopy.arc4.String"):
		return u.codec.Array(u.codec.Raw("byte", 1), 0, true)
	case t.Is("algopy.arc4.Bool"):
		return ir.Bool
	case t.Is("algopy.Account"):
		return u.codec.Raw("address", 32)
	case t.Is("algopy.BigUInt"):
		return u.codec.Raw("uint512", 64)
	case t.Is("algopy.FixedBytes"):
		return u.codec.Raw(u.named(t), t.Args[0].Size)
	}
	for _, name := range []string{"UIntN", "BigUIntN", "UFixedNxM", "BigUFixedNxM"} {
		if n := t.Up("algopy.arc4." + name); n.Class != nil {
			return u.codec.Raw(u.named(t), n.Args[0].Size/8)
		}
	}
	return u.kind(t, at)
}

// cells is wire for the access to one element. An array of 0 elements has none,
// so that any place in the one here is behind the end of the value.
func (u *unit) cells(t check.Type, at any) ir.Type {
	if of, n, array := t.Array(); array && t.Sized() && n == 0 {
		return u.codec.Array(u.wire(of, at), 1, false)
	}
	return u.wire(t, at)
}

// pack gives a value the form that it has inside of an encoded one.
func (b *body) pack(v value) *ir.Value {
	to := b.wire(v.t, b.At)
	switch {
	case v.t.Tuple():
		var parts []*ir.Value
		for _, p := range v.parts {
			parts = append(parts, b.pack(p))
		}
		return b.Op(ir.OpView, to, b.codec.Join(b.Builder, "", parts))
	case v.t.Is("algopy.arc4.Bool"):
		return b.Op("getbit", ir.Bool, v.v, b.Word(ir.Uint, 0))
	case v.t.Is("algopy.BigUInt"):
		return b.wide(v.v, 64, to)
	case v.v.Type != to:
		return b.Op(ir.OpView, to, v.v)
	}
	return v.v
}

// wide gives a large number a fixed size.
func (b *body) wide(v *ir.Value, size uint64, to ir.Type) *ir.Value {
	b.fits(b.Op("<=", ir.Bool, b.Op("len", ir.Uint, v), b.Word(ir.Uint, size)))
	return b.Op("b|", to, v, b.Op("bzero", ir.Bytes, b.Word(ir.Uint, size)))
}

// fits checks the operand of the operation that follows.
func (b *body) fits(ok *ir.Value) {
	b.tie(func() *ir.Value { b.Do("assert", ok).Message = "overflow"; return nil })
}

// unpack is the opposite of pack.
func (b *body) unpack(t check.Type, raw *ir.Value) value {
	if t.Tuple() {
		v, from := value{t: t}, b.wire(t, b.At)
		for i, p := range t.Parts() {
			v.parts = append(v.parts, b.unpack(p, b.codec.Read(b.Builder, from, raw, i, nil)))
		}
		return v
	}
	if t.Is("algopy.arc4.Bool") {
		return value{t: t, v: b.Op("setbit", b.kind(t, b.At), b.Text(b.kind(t, b.At), "\x00"), b.Word(ir.Uint, 0), raw)}
	}
	if to := b.kind(t, b.At); to != raw.Type {
		raw = b.Op(ir.OpView, to, raw)
	}
	return value{t: t, v: raw}
}

// encode gives a value as ARC-4 bytes of its own.
func (b *body) encode(v value) *ir.Value {
	if v.t.Is("algopy.arc4.Bool") {
		return b.Op(ir.OpView, ir.Bytes, v.v)
	}
	return b.codec.Encode(b.Builder, b.pack(v))
}

// decode is the opposite of encode, without a check.
func (b *body) decode(t check.Type, raw *ir.Value) value {
	switch to := b.wire(t, b.At); {
	case t.Is("algopy.arc4.Bool"):
		return value{t: t, v: b.Op(ir.OpView, b.kind(t, b.At), raw)}
	case to == ir.Bool:
		raw = b.Op("getbit", ir.Bool, raw, b.Word(ir.Uint, 0))
	case to.Kind() == avm.Word:
		raw = b.Op("btoi", to, raw)
	case to == ir.Bytes || to == ir.String:
		raw = b.Imm("extract", to, []string{"2", "0"}, raw)
	}
	return b.unpack(t, raw)
}

// checked fails unless raw encodes a value of type t. Bits behind bools can
// have any value.
func (b *body) checked(t check.Type, raw *ir.Value) {
	from := len(b.Cur.Code)
	if b.wire(t, b.At) == ir.Bool {
		b.Do("assert", b.Op("==", ir.Bool, b.Op("len", ir.Uint, raw), b.Word(ir.Uint, 1)))
	} else {
		b.codec.Check(b.Builder, b.wire(t, b.At), raw)
	}
	for _, in := range b.Cur.Code[from:] {
		if in.Op == "assert" {
			in.Message = "invalid number of bytes for " + b.named(t)
		}
	}
}

// target is a place that a statement changes. Its indices and keys are
// evaluated once, before the first use.
type target struct {
	read   func() value
	now    func() value // read, but with what calls have changed since
	update func(change func(old func() value) value)
	in     path // the way to a part of a box
}

// target evaluates the way to a place. What calls in an index or in the new
// value change in the meantime is kept or lost like in the programs of PuyaPy:
// a part goes into its variable as the calls left it (last), but into the state,
// and in an assignment, as it was before the indices.
func (b *body) target(e parser.Expr, last bool) target {
	defer b.here(e)()
	if b.kept(e) {
		s := b.slot(e)
		to := b.direct(func() value { return b.load(s) }, func(v value) { b.put(s, v) })
		to.in = path{body: b, slot: s}
		return to
	}
	if root, steps, ok := b.boxed(e); ok && b.Types[e].Fixed() {
		s := b.slot(root)
		var held value
		early := !b.alone(e) && slices.ContainsFunc(steps, func(e parser.Expr) bool {
			n, ok := e.(*parser.Subscript)
			return ok && b.calls(n.Slice)
		})
		if early { // PuyaPy reads all of the box, before the indices
			held = b.load(s)
		}
		in := b.pathIn(s, e)
		p, ran := in.walk(), b.ran
		write := func(v value) {
			if b.ran != ran { // a call can have moved the place
				p = in.walk()
			}
			p.write(v)
		}
		if early {
			return b.direct(func() value { return in.pick(held) }, write)
		}
		if b.through(e) {
			return b.direct(in.whole, write)
		}
		return b.direct(p.read, write)
	}
	if n, ok := e.(*parser.Name); ok {
		p := b.locals[n.Id]
		return b.direct(func() value { return b.get(p) }, func(v value) { b.set(p, v) })
	}
	on, field := b.into(e)
	if t := b.Types[on]; flat(t) && t.Shared {
		v, index := b.value(on), b.indexOf(e)
		at := func() *ir.Value { return index.in(b, t, v.v) }
		return b.direct(func() value { return b.flatRead(v, at()) }, func(part value) { b.flatWrite(v, at(), b.as(part, b.Types[e])) })
	}
	sets := b.sets
	p := b.target(on, last)
	all, ran := p.read(), b.ran // before the index, whose calls can change it
	index := b.indexOf(e)
	t, of := b.Types[on], b.Types[e]
	in := p.in
	in.steps = append(slices.Clone(in.steps), pathStep{field, index, of})
	in.moved = in.moved || b.ran != ran
	read := func() value {
		if in.moved && b.alone(e) {
			return in.walk().read()
		}
		if flat(t) { // calls in the index and in the value changed the array itself
			all = p.read()
		}
		return b.pick1(all, of, field, index)
	}
	fresh := func() {
		if last && b.local(on) && b.sets != sets {
			all, sets = p.now(), b.sets
		}
	}
	now := func() value { fresh(); return read() }
	return target{read, now, func(change func(func() value) value) {
		part := b.as(change(read), of)
		fresh()
		p.update(func(old func() value) value {
			if flat(t) {
				now := old()
				return b.flatWrite(now, index(func() *ir.Value { return b.flatCount(now) }), part)
			}
			if t.Tuple() {
				all.parts = slices.Clone(all.parts)
				all.parts[field] = part
				return all
			}
			i, raw := index.in(b, t, all.v), b.pack(part)
			return value{t: t, v: b.tie(func() *ir.Value { return b.codec.Write(b.Builder, b.cells(t, b.At), all.v, field, i, raw) })}
		})
	}, in}
}

// direct is a target that is read and written as a whole.
func (b *body) direct(read func() value, write func(value)) target {
	return target{read, read, func(change func(func() value) value) { write(change(read)) }, path{}}
}

// local tells whether a place is in a variable of the function.
func (b *body) local(e parser.Expr) bool {
	for {
		switch n := e.(type) {
		case *parser.Name:
			return true
		case *parser.Attribute:
			e = n.Value
		case *parser.Subscript:
			e = n.Value
		default:
			return false
		}
		if b.kept(e) {
			return false
		}
	}
}

// into takes the last step off an expression: a field of a record, or an
// element of an array.
func (b *body) into(e parser.Expr) (on parser.Expr, field int) {
	switch n := e.(type) {
	case *parser.Attribute:
		fields := b.Types[n.Value].Class.Fields
		return n.Value, slices.IndexFunc(fields, func(f check.Param) bool { return f.Name == n.Attr })
	case *parser.Subscript:
		t := b.Types[n.Value]
		if _, _, array := t.Array(); array {
			return n.Value, 0
		}
		return n.Value, b.position(n.Slice, len(t.Parts()))
	}
	b.Fail(e, syntax.Unsupported, "this place cannot change yet")
	return nil, 0
}

// indexOf evaluates the index of the last step, if that goes into an array.
func (b *body) indexOf(e parser.Expr) offset {
	if n, ok := e.(*parser.Subscript); ok {
		if _, _, array := b.Types[n.Value].Array(); array {
			return b.index(n.Slice)
		}
	}
	return nil
}

// offset gives an index of an array whose length count tells.
type offset func(count func() *ir.Value) *ir.Value

func (i offset) in(b *body, t check.Type, v *ir.Value) *ir.Value {
	if i == nil {
		return nil
	}
	if flat(t) {
		return i(func() *ir.Value { return b.flatCount(value{t: t, v: v}) })
	}
	return i(func() *ir.Value {
		if t.Sized() {
			_, n, _ := t.Array()
			return b.Word(ir.Uint, n)
		}
		return b.codec.Count(b.Builder, b.wire(t, b.At), v)
	})
}

// index evaluates an index. A constant below zero counts from the end.
func (b *body) index(e parser.Expr) offset {
	if k, constant := b.Consts[e]; constant && k.Known() && k.Int.Sign() < 0 {
		return func(count func() *ir.Value) *ir.Value {
			return b.Op("-", ir.Uint, count(), b.Word(ir.Uint, uint64(-k.Int.Int64())))
		}
	}
	v := b.word(e, b.Word64)
	return func(func() *ir.Value) *ir.Value { return v }
}

// position reads the constant index of a tuple with size parts.
func (b *body) position(e parser.Expr, size int) int {
	i := int(b.Consts[e].Int.Int64())
	if i < 0 {
		i += size
	}
	return i
}

// pick1 reads one part of a value.
func (b *body) pick1(all value, of check.Type, field int, index offset) value {
	if all.t.Tuple() {
		return all.parts[field]
	}
	i := index.in(b, all.t, all.v)
	if flat(all.t) {
		return b.flatRead(all, i)
	}
	return b.unpack(of, b.tie(func() *ir.Value { return b.codec.Read(b.Builder, b.cells(all.t, b.At), all.v, field, i) }))
}

// spot is a part of a box that can be used without the rest.
type spot struct {
	*body
	key    *ir.Value
	at     *ir.Value // first byte
	bit    *ir.Value // of a bool within the byte
	t      check.Type
	deep   bool        // not the whole box
	nested bool        // inside of an element of an array
	later  []*ir.Value // places of the offsets that move if the part grows
}

// path is the way to a part of a box, with its key and its indices evaluated.
type path struct {
	*body
	slot
	steps []pathStep
	moved bool // a call in an index can have changed the box
}

type pathStep struct {
	field int
	index offset
	t     check.Type
}

// boxed splits a part of a value in a box into the value and the steps from it.
func (b *body) boxed(e parser.Expr) (root parser.Expr, steps []parser.Expr, ok bool) {
	for root = e; !b.kept(root); {
		steps = append(steps, root)
		switch n := root.(type) {
		case *parser.Attribute:
			if t := b.Types[n.Value]; t.Class == nil || !slices.ContainsFunc(t.Class.Fields, func(f check.Param) bool { return f.Name == n.Attr }) {
				return nil, nil, false
			}
			root = n.Value
		case *parser.Subscript:
			_, _, array := b.Types[n.Value].Array()
			if _, ok := record(b.Types[n.Value]); !ok && !array {
				return nil, nil, false
			}
			if _, cut := n.Slice.(*parser.Slice); cut {
				return nil, nil, false
			}
			root = n.Value
		default:
			return nil, nil, false
		}
	}
	class := check.Type{}
	switch n := root.(type) {
	case *parser.Attribute:
		class = b.Types[n.Value]
	case *parser.Subscript:
		class = b.Types[n.Value]
	}
	slices.Reverse(steps)
	return root, steps, class.Is("algopy.Box") || class.Is("algopy.BoxMap")
}

// path evaluates the way to a part of a value in a box. A function that is
// called for an index can change the box, so nothing is read before the last
// index, but the indices in front of a call are checked before it.
func (b *body) path(e parser.Expr) *path {
	root, _, _ := b.boxed(e)
	return b.pathIn(b.slot(root), e)
}

func (b *body) pathIn(from slot, e parser.Expr) *path {
	_, steps, _ := b.boxed(e)
	p := &path{body: b, slot: from}
	for i, e := range steps {
		if n, ok := e.(*parser.Subscript); ok && i > 0 && b.calls(n.Slice) {
			for j := range p.steps {
				if p.steps[j].index != nil {
					at := (&path{body: b, slot: p.slot, steps: p.steps[:j]}).walk()
					b.inside(p.steps[j].index(at.count), at.count())
				}
			}
		}
		_, field := b.into(e)
		p.steps = append(p.steps, pathStep{field, b.indexOf(e), b.Types[e]})
	}
	return p
}

// through reports whether the way to a part of a box leads through a NamedTuple
// or a tuple. PuyaPy reads the complete value then, and in a loop only once.
func (b *body) through(e parser.Expr) bool {
	_, steps, _ := b.boxed(e)
	return slices.ContainsFunc(steps, func(s parser.Expr) bool {
		on, _ := b.into(s)
		return b.Types[on].Tuple()
	})
}

// calls reports whether an expression calls a function of the program.
func (b *body) calls(e parser.Expr) (found bool) {
	syntax.Calls(e, func(c *parser.Call) {
		f := b.Calls[check.Op{Node: c}]
		found = found || f != nil && f.User
	})
	return found
}

func (b *body) inside(index, count *ir.Value) *ir.Instr {
	check := b.Do("assert", b.Op("<", ir.Bool, index, count))
	check.Message = outside
	return check
}

// walk finds the place from what the box holds now.
func (w *path) walk() *spot {
	p := &spot{body: w.body, key: w.key, at: w.Word(ir.Uint, 0), t: w.t}
	for _, s := range w.steps {
		p.enter(s.field, s.index, s.t)
	}
	return p
}

// whole reads the part out of the complete value.
func (w *path) whole() value { return w.pick(w.load(w.slot)) }

func (w *path) pick(v value) value {
	for _, s := range w.steps {
		v = w.pick1(v, s.t, s.field, s.index)
	}
	return v
}

// grows reports whether an array in a box gets longer and shorter in its place.
// This is so if its elements have a fixed size and no array is around it.
func (b *body) grows(e parser.Expr) bool {
	of, _, array := b.Types[e].Array()
	root, steps, ok := b.boxed(e)
	if !ok || !array || b.Types[e].Sized() || !of.Fixed() || b.Types[root].Tuple() {
		return false
	}
	for _, s := range steps {
		on, _ := b.into(s)
		if _, _, array := b.Types[on].Array(); array {
			return false
		}
	}
	if b.wire(of, e) == ir.Bool {
		// PuyaPy adds a byte for each element here, but reads bits.
		b.Fail(e, syntax.Unsupported, "an array of bool in a box cannot change its length, change a copy and store it")
	}
	return true
}

// move changes the offsets of what is behind a part that changes its size, and
// the number of its elements.
func (p *spot) move(op string, count, size *ir.Value) {
	add := func(at, n *ir.Value) {
		p.Do("box_replace", p.key, at, p.Imm("extract", ir.Bytes, []string{"6", "2"}, p.Op("itob", ir.Bytes, p.Op(op, ir.Uint, p.short(at), n))))
	}
	for _, at := range p.later {
		add(at, size)
	}
	add(p.at, count)
}

func (p *spot) size() *ir.Value {
	return p.Add(&ir.Instr{Op: "box_len", Args: []*ir.Value{p.key}}, ir.Uint, ir.Bool)[0]
}

// grow puts elements behind those of the array at the place.
func (p *spot) grow(more value) {
	uint := func(op string, x, y *ir.Value) *ir.Value { return p.Op(op, ir.Uint, x, y) }
	of, _, _ := p.t.Array()
	width, _ := p.codec.Size(p.wire(of, p.At))
	whole, parts := p.items(more, p.t)
	count, size := p.Word(ir.Uint, uint64(len(parts))), p.Word(ir.Uint, uint64(len(parts))*width)
	if whole != nil {
		count = p.codec.Count(p.Builder, p.wire(p.t, p.At), whole)
		size = uint("*", count, p.Word(ir.Uint, width))
		whole = p.Imm("extract", ir.Bytes, []string{"2", "0"}, p.Op(ir.OpView, ir.Bytes, whole))
	} else if whole = p.Text(ir.Bytes, ""); len(parts) > 0 {
		whole = p.codec.Join(p.Builder, "", parts)
	}
	end := uint("+", p.sum(p.at, 2), uint("*", p.short(p.at), p.Word(ir.Uint, width)))
	p.Do("box_resize", p.key, uint("+", p.size(), size))
	p.move("+", count, size)
	p.Do("box_splice", p.key, end, p.Word(ir.Uint, 0), whole)
}

// shrink takes the last element off the array at the place.
func (p *spot) shrink() value {
	of, _, _ := p.t.Array()
	width, _ := p.codec.Size(p.wire(of, p.At))
	size := p.Word(ir.Uint, width)
	left := p.Op("-", ir.Uint, p.short(p.at), p.Word(ir.Uint, 1))
	at := p.Op("+", ir.Uint, p.sum(p.at, 2), p.Op("*", ir.Uint, left, size))
	last := p.decode(of, p.Op("box_extract", ir.Bytes, p.key, at, size))
	p.move("-", p.Word(ir.Uint, 1), size)
	p.Do("box_splice", p.key, at, size, p.Text(ir.Bytes, ""))
	p.Do("box_resize", p.key, p.Op("-", ir.Uint, p.size(), size))
	return last
}

func (p *spot) sum(x *ir.Value, n uint64) *ir.Value {
	if n == 0 {
		return x
	}
	return p.Op("+", ir.Uint, x, p.Word(ir.Uint, n))
}

// short reads two bytes at a place.
func (p *spot) short(at *ir.Value) *ir.Value {
	return p.Op("btoi", ir.Uint, p.Op("box_extract", ir.Bytes, p.key, at, p.Word(ir.Uint, 2)))
}

// count is the number of elements of the array at the place.
func (p *spot) count() *ir.Value {
	if _, n, _ := p.t.Array(); p.t.Sized() {
		return p.Word(ir.Uint, n)
	}
	return p.short(p.at)
}

func (p *spot) enter(field int, at offset, t check.Type) {
	from, part := p.wire(p.t, p.At), p.wire(t, p.At)
	size, fixed := p.codec.Size(part)
	_, n, array := p.t.Array()
	in, deep := p.t, p.deep
	p.t, p.deep = t, true
	if !array {
		at, bit := p.codec.Place(from, field)
		parts, _ := record(in)
		for i := field + 1; !fixed && i < len(parts); i++ {
			if !parts[i].Fixed() {
				at, _ := p.codec.Place(from, i)
				p.later = append(p.later, p.sum(p.at, at))
			}
		}
		if start := p.at; fixed {
			p.at = p.sum(start, at)
		} else {
			p.at = p.Op("+", ir.Uint, start, p.short(p.sum(start, at)))
		}
		if part == ir.Bool {
			p.bit = p.Word(ir.Uint, bit)
		}
		return
	}
	start := p.at
	count := p.Word(ir.Uint, n)
	if !in.Sized() {
		count, start = p.short(p.at), p.sum(p.at, 2)
	}
	index := at(func() *ir.Value { return count })
	// An array that fills the box ends with it. This is all that PuyaPy checks
	// there, and it lets a program use a box that it made larger by itself.
	if deep || !fixed || part == ir.Bool || size == 0 {
		p.tie(func() *ir.Value {
			p.stays[p.inside(index, count)] = p.nested && !p.straight
			return nil
		})
	}
	p.nested = true
	times := func(op string, n uint64) *ir.Value { return p.Op(op, ir.Uint, index, p.Word(ir.Uint, n)) }
	switch {
	case part == ir.Bool:
		p.at, p.bit = p.Op("+", ir.Uint, start, times("/", 8)), times("%", 8)
	case fixed:
		p.at = p.Op("+", ir.Uint, start, times("*", size))
	default:
		p.at = p.Op("+", ir.Uint, start, p.short(p.Op("+", ir.Uint, start, times("*", 2))))
	}
}

// alone reports whether a part of a box can be read without the rest.
func (b *body) alone(e parser.Expr) bool {
	root, _, ok := b.boxed(e)
	return ok && lone(b.Types[e]) && !b.small(b.Types[root]) && !b.through(e)
}

// small reports whether a value in a box is read as a whole, also for a part.
func (b *body) small(t check.Type) bool { return t.Fixed() && b.length(t) <= 4096 }

func lone(t check.Type) bool {
	of, _, array := t.Array()
	_, parts := record(t)
	return t.Fixed() || !parts && (!array || of.Fixed())
}

func (p *spot) extract(size *ir.Value, message string) *ir.Value {
	in := &ir.Instr{Op: "box_extract", Args: []*ir.Value{p.key, p.at, size}, Message: message}
	return p.Add(in, ir.Bytes)[0]
}

const outside = "index out of bounds" // also of a box that is missing

func (p *spot) read() value {
	size, fixed := p.codec.Size(p.wire(p.t, p.At))
	if p.bit != nil {
		return p.unpack(p.t, p.Op("getbit", ir.Bool, p.extract(p.Word(ir.Uint, 1), outside), p.bit))
	}
	if fixed {
		return p.decode(p.t, p.extract(p.Word(ir.Uint, size), outside))
	}
	count, width := p.short(p.at), uint64(1)
	if of, _, array := p.t.Array(); array {
		if part := p.wire(of, p.At); part == ir.Bool {
			count = p.Op("/", ir.Uint, p.sum(count, 7), p.Word(ir.Uint, 8))
		} else {
			width, _ = p.codec.Size(part)
		}
	}
	return p.decode(p.t, p.extract(p.sum(p.Op("*", ir.Uint, count, p.Word(ir.Uint, width)), 2), ""))
}

func (p *spot) write(v value) {
	raw := (*ir.Value)(nil)
	if p.bit != nil {
		raw = p.Op("setbit", ir.Bytes, p.extract(p.Word(ir.Uint, 1), ""), p.bit, p.pack(v))
	} else {
		raw = p.encode(v)
	}
	p.Do("box_replace", p.key, p.at, raw).Message = outside
}

// items gives the elements of a value for an array of type t: one array of any
// length, or the parts of a tuple.
func (b *body) items(v value, t check.Type) (whole *ir.Value, parts []*ir.Value) {
	of, n, _ := t.Array()
	if t.Is("algopy.arc4.String") {
		return b.Op(ir.OpView, b.wire(t, b.At), v.v), nil
	}
	if v.t.Is("algopy.arc4.Tuple") {
		v = b.unpack(check.Type{Class: b.Tuple(), Args: v.t.Args}, v.v)
	}
	if v.t.Tuple() {
		for _, p := range v.parts {
			parts = append(parts, b.pack(b.as(p, of)))
		}
		return nil, parts
	}
	if v.t.Shared {
		v = b.now(v)
	}
	_, m, _ := v.t.Array()
	raw := b.Op(ir.OpView, ir.Bytes, v.v)
	if flat(v.t) {
		raw = b.packed(v)
		v = value{t: v.t, v: b.Op(ir.OpView, b.wire(v.t, b.At), raw)}
	}
	switch {
	case !t.Sized() && v.t.Sized():
		raw = b.join(b.Text(ir.Bytes, string([]byte{byte(m >> 8), byte(m)})), raw)
	case t.Sized() && !v.t.Sized():
		b.Do("assert", b.Op("==", ir.Bool, b.codec.Count(b.Builder, b.wire(v.t, b.At), v.v), b.Word(ir.Uint, n))).Message = "invalid length"
		raw = b.Imm("extract", ir.Bytes, []string{"2", "0"}, raw)
	case n != m:
		b.Fail(b.At, "E_TYPE", "want %d elements, got %d", n, m)
	}
	return b.Op(ir.OpView, b.wire(t, b.At), raw), nil
}

// array makes an array of several elements.
func (b *body) array(t check.Type, v value) value {
	if flat(t) {
		of, _, _ := t.Array()
		raw := b.flatten(v, of)
		b.placed[raw] = true // PuyaPy has it in a slot, also if nobody reads it
		return value{t: t, v: raw}
	}
	whole, parts := b.items(v, t)
	if whole == nil {
		_, n, _ := t.Array()
		prefix := ""
		if !t.Sized() {
			prefix = string([]byte{byte(len(parts) >> 8), byte(len(parts))})
		} else if n != uint64(len(parts)) {
			b.Fail(b.At, "E_TYPE", "want %d elements, got %d", n, len(parts))
		}
		whole = b.Op(ir.OpView, b.wire(t, b.At), b.codec.Join(b.Builder, prefix, parts))
	}
	return value{t: t, v: whole}
}

// longer puts elements behind those of an array.
func (b *body) longer(v value, more value) value {
	if flat(v.t) {
		return b.flatLonger(v, more)
	}
	whole, parts := b.items(more, v.t)
	if whole != nil {
		parts = []*ir.Value{whole}
	}
	if len(parts) == 0 {
		return v
	}
	to := b.wire(v.t, b.At)
	return value{t: v.t, v: b.Op(ir.OpView, to, b.codec.Extend(b.Builder, to, v.v, whole != nil, parts...))}
}

func (b *body) popped(v value) (rest, last value) {
	if flat(v.t) {
		return b.flatPopped(v)
	}
	of, _, _ := v.t.Array()
	to := b.wire(v.t, b.At)
	r, l := b.codec.Pop(b.Builder, to, v.v)
	return value{t: v.t, v: b.Op(ir.OpView, to, r)}, b.unpack(of, l)
}

// parts uses a member of an array, a Struct or another encoded value.
func (b *body) parts(n parser.Expr, f *check.Func, on parser.Expr, args []parser.Expr) value {
	t := b.Types[on]
	of, size, _ := t.Array()
	if f.Code == "count" {
		if t.Sized() {
			b.value(on)
			return value{t: f.Result, v: b.Word(ir.Uint, size)}
		}
		if _, _, ok := b.boxed(on); ok {
			return value{t: f.Result, v: b.path(on).walk().count()}
		}
		if flat(t) {
			return value{t: f.Result, v: b.flatCount(b.value(on))}
		}
		return value{t: f.Result, v: b.codec.Count(b.Builder, b.wire(t, b.At), b.value(on).v)}
	}
	switch f.Code {
	case "append", "extend", "pop":
		more := func() value {
			if f.Code == "append" {
				return value{t: check.Type{Class: b.Tuple()}, parts: []value{b.want(args[0], of)}}
			}
			return b.value(args[0])
		}
		if b.grows(on) {
			p := b.path(on)
			if f.Code == "pop" {
				return p.walk().shrink()
			}
			x := more()
			p.walk().grow(x)
			return value{}
		}
		if flat(t) && t.Shared {
			v := b.value(on)
			if f.Code != "pop" {
				b.flatLonger(v, more())
				return value{}
			}
			_, last := b.flatPopped(v)
			return last
		}
		var last value
		b.target(on, true).update(func(old func() value) value {
			if flat(t) && f.Code != "pop" {
				x := more()
				return b.longer(old(), x)
			}
			rest := old() // before the argument, whose calls can change it
			if f.Code != "pop" {
				return b.longer(rest, more())
			}
			rest, last = b.popped(rest)
			return rest
		})
		return last
	}
	v := b.value(on)
	result := f.Result
	if f.Result.Class != nil || f.Result.Param != "" {
		result = b.Types[n]
	}
	view := func(raw *ir.Value) value {
		to := b.kind(result, n)
		if raw.Type != to {
			raw = b.Op(ir.OpView, to, raw)
		}
		return value{t: result, v: raw}
	}
	switch f.Code {
	case "copy", "view":
		if v.t.Tuple() {
			return v
		}
		if flat(v.t) {
			return b.now(v)
		}
		return view(v.v)
	case "freeze":
		return b.array(result, v)
	case "native":
		to, _, _ := result.Array()
		if b.named(to) != b.named(of) && !(b.named(to) == "uint8" && b.named(of) == "byte" || b.named(to) == "byte" && b.named(of) == "uint8") {
			b.Fail(n, "E_TYPE", "%s and %s have different encodings", of, to)
		}
		return view(v.v)
	case "validate":
		b.checked(v.t, b.Op(ir.OpView, ir.Bytes, v.v))
		return value{}
	case "add":
		x := b.want(args[0], of)
		return b.longer(v, value{t: check.Type{Class: b.Tuple()}, parts: []value{x}})
	case "rest":
		rest, _ := b.popped(v)
		return rest
	case "set":
		i := b.word(args[0], b.Word64)
		raw := b.pack(b.want(args[1], of))
		return view(b.tie(func() *ir.Value { return b.codec.Write(b.Builder, b.wire(t, n), v.v, 0, i, raw) }))
	}
	b.Fail(n, syntax.Unsupported, "%s is not supported here yet", f.Name)
	return value{}
}
