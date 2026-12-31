package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// most is how many elements a dynamic array can hold in one AVM value.
func (l *layout) most(u *unit) uint64 {
	const room = avm.MaxValue - 2
	switch of := u.layout(l.of); {
	case of.flag:
		return 8 * room
	case of.dynamic:
		return max(room/(2+of.size), 1)
	default:
		return max(room/of.size, 1)
	}
}

// growable evaluates the array operand of append and Pop.
func (b *body) growable(e *ast.CallExpr, name string) (*layout, *ir.Value) {
	if len(e.Args) == 0 {
		b.fail(e.Pos(), "E_TYPE", "%s needs an array", name)
	}
	xs := b.expr(e.Args[0])
	l := b.layout(xs.Type)
	if b.isBytes(xs.Type) {
		instead := map[string]string{"append": "join bytes with +", "Pop": "cut bytes with a slice"}[name]
		b.fail(e.Args[0].Pos(), "E_TYPE", "%s needs a dynamic array, got bytes: %s, or use []uint8, which is a list that grows", name, instead)
	}
	if l == nil || !l.list || l.n > 0 {
		b.fail(e.Args[0].Pos(), "E_TYPE", "%s needs a dynamic array, got %s", name, xs.Type)
	}
	return l, xs
}

// isBytes reports bytes, and in a trial a []T for a T that its constraint lists
// as byte.
func (b *body) isBytes(t ir.Type) bool {
	l := b.layout(t)
	return base(t) == ir.Bytes || l != nil && l.list && l.n == 0 && b.behind(l.of) == "byte"
}

// tail returns the elements without their number.
func (b *body) tail(v *ir.Value) *ir.Value {
	return b.op("extract", []ir.Type{ir.Bytes}, []string{"2", "0"}, v)[0]
}

// grow lowers append. All operands are evaluated in order before anything can
// fail, which happens if the new array does not fit in one AVM value.
func (b *body) grow(e *ast.CallExpr) *ir.Value {
	l, xs := b.growable(e, "append")
	whole := e.Ellipsis.IsValid()
	if len(e.Args) == 1 || whole && len(e.Args) != 2 {
		b.fail(e.Pos(), "E_TYPE", "append takes an array and new elements, or two arrays and ...")
	}
	return b.extended(l, xs, len(e.Args)-1, whole, func(i int) *ir.Value {
		if whole {
			ys := b.expr(e.Args[1])
			if v := b.suits(ys, xs.Type, nil); v.Type != xs.Type && b.alike(v.Type, xs.Type) {
				return b.viewed(v, xs.Type) // the names do not matter, as in Go
			}
			return b.fits(ys, xs.Type, e.Args[1])
		}
		return b.want(e.Args[i+1], l.of)
	})
}

// extended puts elements behind those of an array. There are n operands, which
// are elements, or one that is another array.
func (b *body) extended(l *layout, xs *ir.Value, n int, whole bool, operand func(int) *ir.Value) *ir.Value {
	of, k := b.layout(l.of), uint64(n)
	var out *ir.Value
	header := func(more *ir.Value) {
		out = b.one("concat", ir.Bytes, b.short16(b.one("+", ir.Uint, b.count(l, xs), more)), b.tail(xs))
	}
	if !whole && !of.flag && !of.dynamic {
		header(b.num(k)) // cannot fail and is cheaper here
	}
	var vs []*ir.Value
	for i := range n {
		vs = append(vs, operand(i))
	}
	switch {
	case of.flag && whole:
		out = b.joined(xs, vs[0])
	case of.flag:
		out = b.flags(xs, vs)
	case of.dynamic:
		// Each new offset is behind the old array, which loses its number, and
		// behind the new offsets and elements before its own.
		var heads, tails *ir.Value
		if whole {
			ys := b.one(ir.OpView, ir.Bytes, vs[0])
			at := b.add64(b.times(b.count(l, ys), 2), 2)
			moved := b.shifted(ys, b.num(2), at, b.one("len", ir.Uint, xs), b.num(2))
			heads = b.one("substring3", ir.Bytes, moved, b.num(2), at)
			tails = b.one("substring3", ir.Bytes, ys, at, b.one("len", ir.Uint, ys))
		} else {
			at := b.add64(b.one("len", ir.Uint, xs), 2*k-2)
			for i, v := range vs {
				if v = b.encode(v); i == 0 {
					heads, tails = b.short16(at), v
					continue
				}
				next := b.short16(b.one("+", ir.Uint, at, b.one("len", ir.Uint, tails)))
				heads, tails = b.one("concat", ir.Bytes, heads, next), b.one("concat", ir.Bytes, tails, v)
			}
		}
		out = b.one("concat", ir.Bytes, b.joined(xs, heads), tails)
	case whole:
		header(b.count(l, vs[0]))
		out = b.one("concat", ir.Bytes, out, b.tail(vs[0]))
	default:
		for _, v := range vs {
			out = b.one("concat", ir.Bytes, out, b.encode(v))
		}
	}
	return b.one(ir.OpView, xs.Type, out)
}

// flags appends bits. A new byte starts at every eighth element.
func (b *body) flags(xs *ir.Value, vs []*ir.Value) *ir.Value {
	n := b.offset(xs, b.num(0))
	for i, v := range vs {
		at := b.add64(n, uint64(i))
		full := b.one("!", ir.Uint, b.one("&", ir.Uint, at, b.num(7)))
		xs = b.one("concat", ir.Bytes, xs, b.one("bzero", ir.Bytes, full))
		xs = b.one("setbit", ir.Bytes, xs, b.add64(at, 16), v)
	}
	return b.one("concat", ir.Bytes, b.short16(b.add64(n, uint64(len(vs)))), b.tail(xs))
}

// joined calls a shared routine. It appends another array of flags, or puts new
// offsets behind those of an array with room for them.
func (b *body) joined(xs, more *ir.Value) *ir.Value {
	key := routine{name: "offsets"}
	if b.layout(b.layout(xs.Type).of).flag {
		key.name = "flags"
	}
	f := b.checks[key]
	if f == nil {
		f = &ir.Func{Name: "." + key.name, Results: []ir.Type{ir.Bytes}}
		b.checks[key] = f
		c := newBody(b.unit, f)
		c.at, c.note = b.at, "append"
		c.push()
		f.Params = []*ir.Local{c.hidden(ir.Bytes), c.hidden(ir.Bytes)}
		x, y := f.Params[0], f.Params[1]
		n := func(l *ir.Local) *ir.Value { return c.offset(c.get(l), c.num(0)) }
		if key.name == "flags" {
			i := c.hidden(ir.Uint)
			c.set(i, c.num(0))
			c.repeat(i, byOne, 8*avm.MaxValue, b.at, func() *ir.Value { return n(y) }, func() {
				bit := c.one("getbit", ir.Bool, c.get(y), c.add64(c.get(i), 16))
				c.set(x, c.flags(c.get(x), []*ir.Value{bit}))
			})
			c.leave(ir.Return, []*ir.Value{c.get(x)})
		} else {
			size := c.one("len", ir.Uint, c.get(y))
			at := c.add64(c.times(n(x), 2), 2)
			v := c.shifted(c.get(x), c.num(2), at, size, nil)
			out := c.short16(c.one("+", ir.Uint, n(x), c.one("/", ir.Uint, size, c.num(2))))
			out = c.one("concat", ir.Bytes, out, c.one("substring3", ir.Bytes, v, c.num(2), at))
			out = c.one("concat", ir.Bytes, out, c.get(y))
			out = c.one("concat", ir.Bytes, out, c.one("substring3", ir.Bytes, v, at, c.one("len", ir.Uint, v)))
			c.leave(ir.Return, []*ir.Value{out})
		}
	}
	res := b.value(ir.Bytes)
	b.add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: []*ir.Value{b.one(ir.OpView, ir.Bytes, xs), b.one(ir.OpView, ir.Bytes, more)}, Res: []*ir.Value{res}})
	return res
}

// shorten lowers Pop to the array without its last element and that element.
// An empty array traps.
func (b *body) shorten(e *ast.CallExpr) []*ir.Value {
	l, xs := b.growable(e, "Pop")
	b.arity(e, "Pop", 1)
	return b.popped(l, xs)
}

func (b *body) popped(l *layout, xs *ir.Value) []*ir.Value {
	of := b.layout(l.of)
	n := b.one("-", ir.Uint, b.count(l, xs), b.num(1))
	cut := func(v, end *ir.Value) *ir.Value { return b.one("substring3", ir.Bytes, v, b.num(2), end) }
	var v, rest *ir.Value
	switch {
	case of.flag:
		at := b.add64(n, 16)
		v = b.one("getbit", ir.Bool, xs, at)
		rest = cut(b.one("setbit", ir.Bytes, xs, at, b.num(0)), b.add64(b.one("/", ir.Uint, b.add64(n, 7), b.num(8)), 2))
	case of.dynamic:
		end := b.add64(b.times(n, 2), 2)
		at := b.add64(b.offset(xs, end), 2)
		v = b.part(l.of, b.one("substring3", ir.Bytes, xs, at, b.one("len", ir.Uint, xs)))
		rest = b.one("concat", ir.Bytes, cut(b.shifted(b.one(ir.OpView, ir.Bytes, xs), b.num(2), end, nil, b.num(2)), end), b.one("substring3", ir.Bytes, xs, b.add64(end, 2), at))
	default:
		at, to := b.where(step{in: l, index: n}, xs)
		v, rest = b.cut(l.of, xs, at, to), cut(xs, at)
	}
	return []*ir.Value{b.one(ir.OpView, xs.Type, b.one("concat", ir.Bytes, b.short16(n), rest)), v}
}
