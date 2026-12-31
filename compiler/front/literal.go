package front

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file holds the shorter literals and the array types with a name. Both
// give the program of the longer form.

const noType = "only the elements of an array literal can leave out their type, as in []T{{...}}, write it here"

// counts reports the type [...]T, whose literal gives the length.
func counts(t *ast.ArrayType) bool {
	_, ok := t.Len.(*ast.Ellipsis)
	return ok
}

// elementSyntax checks the values of a literal. In an array they can be
// literals without a type. Whether a name stands for an array is seen later.
func (u *unit) elementSyntax(e *ast.CompositeLit, typed bool) {
	for _, x := range e.Elts {
		if kv, ok := x.(*ast.KeyValueExpr); ok {
			if list, ok := e.Type.(*ast.ArrayType); ok && list != nil {
				u.exprSyntax(kv.Key)
			}
			x = kv.Value
		}
		if lit, ok := x.(*ast.CompositeLit); ok && lit.Type == nil && !typed {
			u.elementSyntax(lit, false)
			continue
		}
		u.exprSyntax(x)
	}
}

// typesGiven refuses a value without its type in a record, as Go does.
func (b *body) typesGiven(e *ast.CompositeLit, t ir.Type) {
	for _, x := range e.Elts {
		if kv, ok := x.(*ast.KeyValueExpr); ok {
			x = kv.Value
		}
		if lit, ok := x.(*ast.CompositeLit); ok && lit.Type == nil {
			b.fail(x.Pos(), "E_SYNTAX", "%s", noType)
		}
	}
}

// indexed reports an array literal that names the place of a value.
func indexed(e *ast.CompositeLit) bool {
	for _, x := range e.Elts {
		if _, ok := x.(*ast.KeyValueExpr); ok {
			return true
		}
	}
	return false
}

// spots returns the place of each value of an array literal and its length. A
// value without an index stands behind the one before it.
func (b *body) spots(e *ast.CompositeLit) (at []uint64, length uint64) {
	n, used := uint64(0), map[uint64]bool{}
	for _, x := range e.Elts {
		if kv, ok := x.(*ast.KeyValueExpr); ok {
			c, constant := b.constantOf(kv.Key)
			b.unfilled(kv.Key)
			if !constant || base(c.Type) != ir.Uint {
				b.fail(kv.Key.Pos(), "E_TYPE", "the index of a value in an array literal is a constant number")
			}
			if c.Word > 65535 {
				b.fail(kv.Key.Pos(), "E_TYPE", "an array holds at most 65535 elements")
			}
			n = c.Word
		}
		if used[n] {
			b.fail(x.Pos(), "E_TYPE", "index %d has two values", n)
		}
		used[n] = true
		at = append(at, n)
		n++
		length = max(length, n)
	}
	return at, length
}

// sized returns the type of a literal, with the length that [...]T leaves out.
func (b *body) sized(e *ast.CompositeLit) ast.Expr {
	list, ok := e.Type.(*ast.ArrayType)
	if !ok || !counts(list) {
		return e.Type
	}
	_, n := b.spots(e)
	out := *list
	out.Len = &ast.BasicLit{ValuePos: list.Len.Pos(), Kind: token.INT, Value: itoa(int(n))}
	return &out
}

// fixedOf returns the array of n elements in the literal e. They stand one
// behind the other.
func (b *body) fixedOf(e *ast.CompositeLit, of ir.Type, n uint64) ir.Type {
	name := ir.Type("[" + itoa(int(n)) + "]" + string(of))
	from := b.layout(of)
	l := &layout{list: true, of: of, n: n, loose: from.loose, wire: from.wire + "[" + itoa(int(n)) + "]"}
	if l.shape, _ = from.array(n); l.size > maxValue {
		b.fail(e.Pos(), "E_ABI", "%s", l.check())
	}
	if b.layouts[name] == nil {
		b.layouts[name] = l
	}
	return name
}

// inBytes lowers a literal of []T for T = byte, whose values are the bytes.
func (b *body) inBytes(e *ast.CompositeLit) *ir.Value {
	_, n := b.spots(e)
	if n == 0 {
		return b.none(ir.Bytes)
	}
	return b.one(ir.OpView, ir.Bytes, b.valued(e, b.fixedOf(e, "byte", n)))
}

// placed lowers an array literal with an index. What it leaves out is zero.
func (b *body) placed(e *ast.CompositeLit, t ir.Type, l *layout) *ir.Value {
	at, n := b.spots(e)
	prefix := ""
	if l.n == 0 {
		if n > 65535 {
			b.fail(e.Pos(), "E_TYPE", "an array holds at most 65535 elements")
		}
		prefix = string([]byte{byte(n >> 8), byte(n)})
	} else if n > l.n {
		b.fail(e.Elts[slices.IndexFunc(at, func(i uint64) bool { return i >= l.n })].Pos(), "E_TYPE", "%s literal holds %d values, the last index is %d", t, n, l.n-1)
	} else {
		n = l.n
	}
	var vs []*ir.Value
	next := uint64(0)
	fill := func(to uint64) {
		if of := b.layout(l.of); to > next && !of.dynamic && !of.flag { // the elements stand one behind the other
			name := b.fixedOf(e, l.of, to-next)
			vs = append(vs, b.none(name))
			next = to
		}
		for ; next < to; next++ {
			vs = append(vs, b.none(l.of))
		}
	}
	value := func(i int) *ir.Value {
		if kv, ok := e.Elts[i].(*ast.KeyValueExpr); ok {
			return b.want(kv.Value, l.of)
		}
		return b.want(e.Elts[i], l.of)
	}
	order := make([]int, len(at))
	for i := range at {
		order[i] = i
	}
	if !slices.IsSorted(at) { // evaluated in the order of the source, then put in place
		b.push()
		defer b.pop()
		var kept []*ir.Local
		for i := range at {
			v := value(i)
			kept = append(kept, b.hidden(v.Type))
			b.set(kept[i], v)
		}
		value = func(i int) *ir.Value { return b.get(kept[i]) }
		slices.SortFunc(order, func(i, j int) int { return cmp.Compare(at[i], at[j]) })
	}
	for _, i := range order {
		fill(at[i])
		vs = append(vs, value(i))
		next++
	}
	fill(n)
	return b.one(ir.OpView, t, b.tuple(prefix, vs))
}

// namedArray resolves a declaration such as type Hash [32]byte. The type has
// the encoding of the array and nothing else in common with it.
func (u *unit) namedArray(id *ast.Ident) ir.Type {
	symbol := u.sym(id)
	t := recordType(symbol)
	if u.layouts[t] != nil {
		return t
	}
	if u.open[symbol] {
		u.fail(id.Pos(), "E_CYCLE", "type %s contains itself", id.Name)
	}
	if u.broken[symbol] {
		panic(bail{})
	}
	u.open[symbol] = true
	defer delete(u.open, symbol)
	if !u.guard(func() {
		u.nameLayout(symbol, u.typeOf(u.types[symbol].Type))
	}) {
		u.broken[symbol] = true
		panic(bail{})
	}
	return t
}

// nameLayout gives the form of an array or a record another name.
func (u *unit) nameLayout(symbol string, of ir.Type) ir.Type {
	l := *u.layouts[of]
	if l.symbol = symbol; !l.list {
		l.name = u.types[symbol].Name.Name
	}
	t := recordType(symbol)
	u.layouts[t] = &l
	return t
}

// renamed lowers T(x) for an array or a record T. It takes another type of the
// same form, whose bytes it keeps.
func (b *body) renamed(e *ast.CallExpr, t ir.Type) *ir.Value {
	b.arity(e, shown(t), 1)
	v := b.expr(e.Args[0])
	if t != v.Type && !b.alike(t, v.Type) {
		repair := ""
		if base(v.Type) == ir.Bytes {
			repair = ", write Decode[" + shown(t) + "](x), which fails if they do not encode one"
		}
		b.fail(e.Args[0].Pos(), "E_TYPE", "cannot convert %s to %s%s", v.Type, t, repair)
	}
	return b.one(ir.OpView, t, v)
}
