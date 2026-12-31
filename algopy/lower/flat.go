package lower

import (
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// flat reports whether t is a ReferenceArray. Its value is the elements one
// after another without their number, because PuyaPy can fill all 4,096 bytes
// with them. A bool takes a byte. Functions return the arrays that they change.
// If an array can have two names, the checker makes all types that can hold it
// Shared. Such a value is the number of a scratch slot that has the elements.
func flat(t check.Type) bool { return t.Is("algopy.ReferenceArray") }

// width is the size of an element there.
func (b *body) width(of check.Type) uint64 {
	if b.wire(of, b.At) == ir.Bool {
		return 1
	}
	n, _ := b.codec.Size(b.wire(of, b.At))
	return n
}

// room is the part of scratch that holds shared arrays. Its first slot counts
// them. PuyaPy gives a slot back as little as this does.
type room struct {
	make        *ir.Func
	first, last []*ir.Instr // constants in make, known when all functions are there
}

// share gives a new array a place.
func (b *body) share(v value) value {
	if b.room.make == nil {
		n := &body{unit: b.unit, Builder: ir.NewBuilder(&ir.Func{Name: "algopy.ReferenceArray", Results: []ir.Type{ir.Uint}})}
		n.At = b.At
		b.room.make = n.Fn
		all := n.NewLocal("elements", ir.Bytes)
		n.Fn.Params = []*ir.Local{all}
		limit := func(list *[]*ir.Instr) *ir.Value {
			v := n.Word(ir.Uint, 0)
			*list = append(*list, n.Cur.Code[len(n.Cur.Code)-1])
			return v
		}
		count := n.Op("+", ir.Uint, n.run(&check.Func{Code: "loads", Result: b.Word64}, []*ir.Value{limit(&b.room.first)}).v, n.Word(ir.Uint, 1))
		n.Do("stores", limit(&b.room.first), count)
		place := n.Op("+", ir.Uint, count, limit(&b.room.first))
		n.Do("assert", n.Op("<=", ir.Bool, place, limit(&b.room.last))).Message = "no available slots"
		n.Do("stores", place, n.Get(all))
		n.Leave(ir.Return, []*ir.Value{place})
	}
	v.t.Shared = true
	v.v = b.Add(&ir.Instr{Op: ir.OpCall, Callee: b.room.make, Args: []*ir.Value{v.v}}, ir.Uint)[0]
	return v
}

// elems gives the elements that an array has now.
func (b *body) elems(v value) *ir.Value {
	if !v.t.Shared {
		return v.v
	}
	return b.run(&check.Func{Code: "loads", Result: b.Bytes}, []*ir.Value{v.v}).v
}

// now is a new array with the elements that v has now.
func (b *body) now(v value) value {
	raw := b.elems(v)
	v.t.Shared = false
	return value{t: v.t, v: raw}
}

// change gives an array other elements, and the value that a variable has then.
// The last instruction makes them. It can fail, also if nobody reads them.
func (b *body) change(v, now value) value {
	if !v.t.Shared {
		b.firm[b.Cur.Code[len(b.Cur.Code)-1]] = true
		return now
	}
	b.Do("stores", v.v, now.v)
	return v
}

// settle chooses the slots for shared arrays: the longest row from slot from on
// without one that the source names.
func (r *room) settle(from int, named []string) (keep []string) {
	first, size := 0, 0
	for at, start := from, from; at <= slots; at++ {
		if at == slots || slices.Contains(named, strconv.Itoa(at)) {
			if at-start > size {
				first, size = start, at-start
			}
			start = at + 1
		}
	}
	for i := range size {
		keep = append(keep, strconv.Itoa(first+i))
	}
	for _, in := range r.first {
		in.Const.Word = uint64(first)
	}
	for _, in := range r.last {
		in.Const.Word = uint64(first + max(size, 1) - 1)
	}
	return keep
}

func (b *body) flatCount(v value) *ir.Value {
	of, _, _ := v.t.Array()
	return b.Op("/", ir.Uint, b.Op("len", ir.Uint, b.elems(v)), b.Word(ir.Uint, b.width(of)))
}

const noItem = "index access is out of bounds"

func (b *body) flatRead(v value, i *ir.Value) value {
	of, _, _ := v.t.Array()
	size := b.Word(ir.Uint, b.width(of))
	in := &ir.Instr{Op: "extract3", Args: []*ir.Value{b.elems(v), b.Op("*", ir.Uint, i, size), size}, Message: noItem}
	return b.decode(of, b.Add(in, ir.Bytes)[0])
}

func (b *body) flatWrite(v value, i *ir.Value, part value) value {
	of, _, _ := v.t.Array()
	in := &ir.Instr{Op: "replace3", Args: []*ir.Value{b.elems(v), b.Op("*", ir.Uint, i, b.Word(ir.Uint, b.width(of))), b.encode(part)}, Message: noItem}
	return b.change(v, value{t: v.t, v: b.Add(in, ir.Bytes)[0]})
}

// flatten gives the elements of an array or of a tuple this form.
func (b *body) flatten(v value, of check.Type) *ir.Value {
	if v.t.Is("algopy.arc4.Tuple") {
		v = b.unpack(check.Type{Class: b.Tuple(), Args: v.t.Args}, v.v)
	}
	if v.t.Tuple() {
		out := b.Text(ir.Bytes, "")
		for i, p := range v.parts {
			if x := b.encode(b.as(p, of)); i == 0 {
				out = x
			} else {
				out = b.join(out, x)
			}
		}
		return out
	}
	if flat(v.t) {
		return b.elems(v)
	}
	switch raw := b.Op(ir.OpView, ir.Bytes, v.v); {
	case b.wire(of, b.At) == ir.Bool:
		b.Fail(b.At, syntax.Unsupported, "a ReferenceArray cannot take the packed values of an array of bool")
		return nil
	case v.t.Sized():
		return raw
	default:
		return b.Imm("extract", ir.Bytes, []string{"2", "0"}, raw)
	}
}

func (b *body) flatLonger(v, more value) value {
	of, _, _ := v.t.Array()
	in := &ir.Instr{Op: "concat", Args: []*ir.Value{b.elems(v), b.flatten(more, of)}, Message: "max array length exceeded"}
	return b.change(v, value{t: v.t, v: b.Add(in, ir.Bytes)[0]})
}

func (b *body) flatPopped(v value) (rest, last value) {
	if v.t.Shared {
		rest, last = b.flatPopped(b.now(v))
		return b.change(v, rest), last
	}
	in := &ir.Instr{Op: "-", Args: []*ir.Value{b.flatCount(v), b.Word(ir.Uint, 1)}, Message: "cannot pop from empty array"}
	left := b.Add(in, ir.Uint)[0]
	last = b.flatRead(v, left)
	of, _, _ := v.t.Array()
	end := b.Op("*", ir.Uint, left, b.Word(ir.Uint, b.width(of)))
	return b.change(v, value{t: v.t, v: b.Op("substring3", ir.Bytes, v.v, b.Word(ir.Uint, 0), end)}), last
}

// packed gives a ReferenceArray the form of the other dynamic arrays.
func (b *body) packed(v value) *ir.Value {
	of, _, _ := v.t.Array()
	if v.t.Shared {
		v = b.now(v)
	}
	count, raw := b.flatCount(v), v.v
	if b.wire(of, b.At) == ir.Bool {
		raw = b.bits(v.v, count)
	}
	return b.join(b.Imm("extract", ir.Bytes, []string{"6", "2"}, b.Op("itob", ir.Bytes, count)), raw)
}

// bits packs count bools of a byte each.
func (b *body) bits(from, count *ir.Value) *ir.Value {
	uint := func(op string, x, y *ir.Value) *ir.Value { return b.Op(op, ir.Uint, x, y) }
	out, i := b.NewLocal("bits", ir.Bytes), b.NewLocal("a place", ir.Uint)
	b.Set(out, b.Op("bzero", ir.Bytes, uint("/", uint("+", count, b.Word(ir.Uint, 7)), b.Word(ir.Uint, 8))))
	b.Set(i, b.Word(ir.Uint, 0))
	head, turn, end := &ir.Block{Turns: avm.Unbounded, Loop: b.At}, &ir.Block{}, &ir.Block{}
	b.Leave(ir.Jump, nil, head)
	b.Start(head)
	b.Leave(ir.Branch, []*ir.Value{b.Op("<", ir.Bool, b.Get(i), count)}, turn, end)
	b.Start(turn)
	on := b.Op("getbit", ir.Bool, from, uint("*", b.Get(i), b.Word(ir.Uint, 8)))
	b.Set(out, b.Op("setbit", ir.Bytes, b.Get(out), b.Get(i), on))
	b.Set(i, uint("+", b.Get(i), b.Word(ir.Uint, 1)))
	b.Leave(ir.Jump, nil, head)
	b.Start(end)
	return b.Get(out)
}
