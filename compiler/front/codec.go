package front

import (
	"go/token"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Codec lends the ARC-4 code of TealGo to another front end, which writes its
// functions with ir.Builder. A value of a type from Raw, Array or Tuple is its
// encoding, and any other type of package ir has the same form as in TealGo. An
// encoding from outside is checked but for the spare bits behind bools.
type Codec struct{ u *unit }

// NewCodec makes a codec for one program, which shares routines.
func NewCodec(target *avm.Target) *Codec {
	return &Codec{&unit{target: target, files: token.NewFileSet(), lax: true, layouts: map[ir.Type]*layout{}, checks: map[routine]*ir.Func{}}}
}

// Raw is a type of fixed size that stays encoded, though it has no parts.
func (c *Codec) Raw(wire string, size uint64) ir.Type {
	return c.add("="+wire, &layout{shape: shape{size: size}, wire: wire})
}

// Array is an array of n elements, or a dynamic one.
func (c *Codec) Array(of ir.Type, n uint64, dynamic bool) ir.Type {
	from := c.u.layout(of)
	l := &layout{list: true, of: of, n: n}
	name := "[]" + string(of)
	if l.wire = from.wire + "[]"; !dynamic {
		name = "[" + itoa(int(n)) + "]" + string(of)
		l.wire = from.wire + "[" + itoa(int(n)) + "]"
	}
	l.shape, _ = from.array(n) // a value that is too long fails where it is made
	return c.add(name, l)
}

// Tuple is a tuple or a record without its names.
func (c *Codec) Tuple(types []ir.Type) ir.Type {
	l, _ := c.u.tupleLayout(types)
	l.loose = false
	name := "("
	for _, t := range types {
		name += string(t) + ","
	}
	return c.add(name+")", l)
}

func (c *Codec) add(name string, l *layout) ir.Type {
	t := ir.Type(name)
	if c.u.layouts[t] == nil {
		c.u.layouts[t] = l
	}
	return t
}

// Size is the length of the shortest encoding, and of all if it is fixed.
func (c *Codec) Size(t ir.Type) (n uint64, fixed bool) {
	l := c.u.layout(t)
	return l.size, !l.dynamic
}

// Place tells where part i of a tuple is, or its offset if it is dynamic. A
// bool is one bit of the byte.
func (c *Codec) Place(t ir.Type, i int) (at, bit uint64) {
	_, places, _ := tupleShape(c.u.shapes(c.u.layout(t).types))
	return places[i].at, places[i].bit
}

// with runs f at the present place of the builder.
func (c *Codec) with(to *ir.Builder, f func(b *body)) {
	b := &body{unit: c.u, fn: to.Fn, cur: to.Cur, slots: to.Fn.Slots, at: to.At, note: to.Note, values: to.Values, blocks: to.Blocks, sets: map[int]int{}}
	b.push()
	f(b)
	to.Cur, to.Values, to.Blocks = b.cur, b.values, b.blocks
}

func (c *Codec) one(to *ir.Builder, f func(b *body) *ir.Value) (v *ir.Value) {
	c.with(to, func(b *body) { v = f(b) })
	return v
}

// Check fails unless v is the encoding of a value of t.
func (c *Codec) Check(to *ir.Builder, t ir.Type, v *ir.Value) {
	c.with(to, func(b *body) { b.check(t, v) })
}

// Encode gives a value the form that it has inside of a dynamic array.
func (c *Codec) Encode(to *ir.Builder, v *ir.Value) *ir.Value {
	return c.one(to, func(b *body) *ir.Value { return b.encode(v) })
}

// Join encodes several values as one tuple behind a prefix.
func (c *Codec) Join(to *ir.Builder, prefix string, vs []*ir.Value) *ir.Value {
	return c.one(to, func(b *body) *ir.Value { return b.tuple(prefix, vs) })
}

// Zero is the encoding of the smallest value of a type.
func (c *Codec) Zero(t ir.Type) string { return string(c.u.blank(c.u.layout(t))) }

// Count is the number of elements of an array.
func (c *Codec) Count(to *ir.Builder, t ir.Type, v *ir.Value) *ir.Value {
	return c.one(to, func(b *body) *ir.Value { return b.count(b.layout(t), v) })
}

func (c *Codec) step(t ir.Type, field int, index *ir.Value) step {
	return step{in: c.u.layout(t), field: field, index: index}
}

// Read takes one part out of a value of type t: a field, or an element if
// there is an index.
func (c *Codec) Read(to *ir.Builder, t ir.Type, v *ir.Value, field int, index *ir.Value) *ir.Value {
	return c.one(to, func(b *body) *ir.Value { return b.read(c.step(t, field, index), v) })
}

// Item is Read for an index that is in bounds.
func (c *Codec) Item(to *ir.Builder, t ir.Type, v, index *ir.Value) *ir.Value {
	return c.one(to, func(b *body) *ir.Value { return b.pick(c.step(t, 0, index), v) })
}

// Write returns the value with another part.
func (c *Codec) Write(to *ir.Builder, t ir.Type, v *ir.Value, field int, index, part *ir.Value) *ir.Value {
	return c.one(to, func(b *body) *ir.Value {
		s := c.step(t, field, index)
		if s.in.list {
			b.bound(s, v)
		}
		return b.write(s, v, part)
	})
}

// Extend puts elements behind those of a dynamic array, or those of another one.
func (c *Codec) Extend(to *ir.Builder, t ir.Type, v *ir.Value, whole bool, more ...*ir.Value) *ir.Value {
	return c.one(to, func(b *body) *ir.Value {
		v := b.extended(b.layout(t), b.one(ir.OpView, t, v), len(more), whole, func(i int) *ir.Value { return more[i] })
		return b.one(ir.OpView, ir.Bytes, v)
	})
}

// Pop returns a dynamic array without its last element, and that element.
func (c *Codec) Pop(to *ir.Builder, t ir.Type, v *ir.Value) (rest, last *ir.Value) {
	c.with(to, func(b *body) {
		out := b.popped(b.layout(t), b.one(ir.OpView, t, v))
		rest, last = b.one(ir.OpView, ir.Bytes, out[0]), out[1]
	})
	return rest, last
}
