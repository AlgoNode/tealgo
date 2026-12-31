package front

import (
	"encoding/binary"
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// primitive reports the types that state holds in their own form.
func primitive(t ir.Type) bool {
	return base(t) == ir.Uint || base(t) == ir.Bytes || base(t) == ir.Address
}

// fits refuses a descriptor whose shortest entry breaks a limit of the ledger.
func (u *unit) fits(pos token.Pos, d *Slot) {
	n := uint64(len(d.Key))
	if d.KeyType != "" {
		n += u.layout(d.KeyType).size
	}
	if n > 64 {
		u.fail(pos, "E_SCHEMA", "a %s key would need at least %d bytes, the limit is 64", d.Scope, n)
	}
	if n == 0 && d.Scope == "box" {
		u.fail(pos, "E_SCHEMA", "a box needs a name")
	}
	if d.KeyType == "" || d.Scope == "box" {
		return
	}
	if base(d.Type) != ir.Bytes {
		n += u.layout(d.Type).size
	}
	if n > avm.MaxStored {
		u.fail(pos, "E_SCHEMA", "a key with its value would need at least %d bytes, the limit is %d", n, avm.MaxStored)
	}
}

// overlaps refuses two declarations of one scope that can name the same entry.
func (u *unit) overlaps() {
	for i, x := range u.order {
		for _, y := range u.order[i+1:] {
			switch {
			case x.Scope != y.Scope || x.Foreign || y.Foreign:
			case x.Key == y.Key:
				u.report(y.keyAt, "E_SCHEMA", "another %s descriptor already has this key", y.Scope)
			case !u.meet(x, y):
			case x.KeyType != "" && y.KeyType != "":
				u.report(y.at, "E_SCHEMA", "an entry of %s and one of %s can have the same name: choose prefixes so that neither begins with the other", x.symbol, y.symbol)
			default:
				u.report(y.at, "E_SCHEMA", "the key of one of %s and %s can be an entry of the other", x.symbol, y.symbol)
			}
		}
	}
}

const longestKey = 64 // bytes of a name in state or of a box

// meet reports whether an entry of x and one of y can have the same name. Of the
// key of a map only its length is known, and the count in front of a text.
func (u *unit) meet(x, y *Slot) bool {
	for n := range longestKey + 1 {
		a, one := u.entry(x, n)
		b, two := u.entry(y, n)
		same := one && two
		for i := 0; same && i < n; i++ {
			same = a[i] == b[i] || a[i] == anyByte || b[i] == anyByte
		}
		if same {
			return true
		}
	}
	return false
}

const anyByte = -1

// entry returns the bytes of a name with n bytes that belongs to d, if there can
// be one.
func (u *unit) entry(d *Slot, n int) (name []int, ok bool) {
	for _, c := range []byte(d.Key) {
		name = append(name, int(c))
	}
	if d.KeyType == "" {
		return name, len(name) == n
	}
	rest, l := n-len(name), u.layout(d.KeyType)
	if rest < int(l.size) || rest > int(l.size) && !l.dynamic {
		return nil, false
	}
	if text(d.KeyType) {
		name, rest = append(name, (rest-2)>>8, (rest-2)&255), rest-2
	}
	return append(name, slices.Repeat([]int{anyByte}, rest)...), true
}

// origin names a value that comes straight from a variable, a constant or a
// fixed field, so that equal names mean equal values. Others have none.
func (b *body) origin(v *ir.Value) string {
	if n := len(b.cur.Code); n > 0 {
		switch in := b.cur.Code[n-1]; {
		case len(in.Res) != 1 || in.Res[0] != v:
		case in.Op == ir.OpGet:
			return fmt.Sprint("local ", in.Local.Slot, " ", b.sets[in.Local.Slot])
		case in.Op == ir.OpConst:
			c := in.Const
			c.Type = base(c.Type) // others have no kind
			return c.String()
		case len(in.Args) == 0 && avm.Pure(in.Op, in.Imm):
			return fmt.Sprint(in.Op, in.Imm)
		}
	}
	return ""
}

// keyOf evaluates the key of a map entry. The function that it returns makes
// the full name when all other operands are done. It takes the name from an earlier
// use of the same key on this path.
func (b *body) keyOf(d *Slot, e ast.Expr) func() *ir.Value {
	key := b.want(e, d.KeyType)
	from := b.origin(b.real(key))
	id := fmt.Sprintf("%q %s %s", d.Key, b.plainType(d.KeyType), from)
	return func() *ir.Value {
		if name := b.names[id]; name != nil {
			return name
		}
		name := b.encode(key)
		if d.Key != "" {
			name = b.one("concat", ir.Bytes, b.raw(d.Key), name)
		}
		if from != "" {
			b.names = maps.Clone(b.names)
			if b.names == nil {
				b.names = map[string]*ir.Value{}
			}
			b.names[id] = name
		}
		return name
	}
}

const (
	other      = "Other" // the method that selects boxes of another application
	otherBoxes = "boxes of other applications"
)

// descriptorOf resolves d and d.Other(app), or returns nil.
func (b *body) descriptorOf(e ast.Expr) (d *Slot, app ast.Expr) {
	call, _ := e.(*ast.CallExpr)
	var method *ast.Ident
	if call != nil {
		f, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || f.Sel.Name != other {
			return nil, nil
		}
		e, method = f.X, f.Sel
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		return nil, nil
	}
	d = b.unit.slots[b.sym(id)]
	if _, local := b.find(id.Name); d == nil || local {
		return nil, nil
	}
	if call != nil {
		return d, b.otherBox(call, d, method)
	}
	d.own = true
	return d, nil
}

// otherBox checks d.Other(app) and returns the application.
func (b *body) otherBox(e *ast.CallExpr, d *Slot, method *ast.Ident) ast.Expr {
	if d.Scope != "box" {
		b.fail(method.Pos(), "E_TYPE", "Other is for boxes, state has OtherGlobal and OtherLocal")
	}
	b.arity(e, d.Name+"."+other, 1)
	d.Foreign, d.unsure = true, d.unsure || !b.elsewhere(e.Args[0])
	return e.Args[0]
}

// elsewhere reports whether the ID of an application is a constant. Any other
// ID can be that of this one.
func (b *body) elsewhere(app ast.Expr) bool {
	c, ok := b.constantOf(app)
	return ok && c.Word != 0
}

// owner evaluates the application of d.Other(app). The operands of a box
// operation start with it, if there is one.
func (b *body) owner(app ast.Expr) (prefix string, place []*ir.Value) {
	if app == nil {
		return "box_", nil
	}
	return "app_box_", []*ir.Value{b.want(app, ir.Uint)}
}

// keyed expands a method of a map or a single box. All arguments come first,
// then the name, then the encoding of a write.
func (b *body) keyed(e *ast.CallExpr, d *Slot, app ast.Expr, method string) []*ir.Value {
	args, local, box := e.Args, d.Scope == "local", d.Scope == "box"
	// The application of a box or the account of local state, then the name.
	prefix, place := b.owner(app)
	if local {
		place, args = append(place, b.want(args[0], ir.Address)), args[1:]
	}
	name := func() *ir.Value { return b.raw(d.Key) }
	if d.KeyType != "" {
		name, args = b.keyOf(d, args[0]), args[1:]
	}
	var value *ir.Value
	if len(args) > 0 {
		value = b.want(args[0], d.Type)
	}
	place = append(place, name())
	size := b.layout(d.Type).size
	switch method {
	case resizing:
		value = b.encode(value)
		b.declared(prefix+"del", []ir.Type{ir.Bool}, place...)
		b.unit.replaced[b.cur.Code[len(b.cur.Code)-1]] = true
		return b.declared(prefix+"put", nil, append(place, value)...)
	case "Set", "Delete":
		op := map[string]string{"global": "app_global_", "local": "app_local_", "box": prefix}[d.Scope]
		var res []ir.Type
		if method == "Set" {
			op += "put"
			if box || !primitive(d.Type) {
				value = b.encode(value)
			}
			place = append(place, value)
		} else if op += "del"; box {
			res = []ir.Type{ir.Bool}
		}
		return b.declared(op, res, place...)
	case "Create":
		return b.op(prefix+"create", []ir.Type{ir.Bool}, nil, append(place, b.num(size))...)
	}
	var got []*ir.Value
	switch {
	case !box:
		if at := len(place) - 1; local {
			got = b.declared("app_local_get_ex", []ir.Type{ir.Cell, ir.Bool}, place[0], b.thisApp(), place[at])
		} else {
			got = b.declared("app_global_get_ex", []ir.Type{ir.Cell, ir.Bool}, b.thisApp(), place[at])
		}
	case method == "Exists":
		got = b.op(prefix+"len", []ir.Type{ir.Uint, ir.Bool}, nil, place...)
	default:
		got = b.op(prefix+"get", []ir.Type{ir.Bytes, ir.Bool}, nil, place...)
	}
	switch method {
	case "Exists":
		return got[1:]
	case "Get":
		method = "Lookup"
	}
	names := b.names // still known after the branches of a lookup
	defer func() { b.names = names }()
	return b.present(method, d.Type, got[0], got[1], value)
}

// declared is op for a state access whose key belongs to a descriptor.
func (b *body) declared(op string, res []ir.Type, args ...*ir.Value) []*ir.Value {
	out := b.op(op, res, nil, args...)
	b.mapped[b.cur.Code[len(b.cur.Code)-1]] = true
	return out
}

// boxPart is a part of a box at a fixed offset.
type boxPart struct {
	*body
	prefix string           // of the operations
	owner  []*ir.Value      // an application other than this one
	name   func() *ir.Value // built when all operands are done
	at     *ir.Value        // first byte, computed from the indices
	bit    *ir.Value        // of a bool within the byte
	t      ir.Type
}

// partOf resolves d.Part(k) or d.Other(app).Part(k) with fields and indices
// behind it, or returns nil for any other expression. The application, the key
// and all indices run before the box access.
func (b *body) partOf(e ast.Expr) *boxPart {
	path, base := steps(e)
	call, ok := base.(*ast.CallExpr)
	if !ok || len(path) == 0 {
		return nil
	}
	f, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || f.Sel.Name != "Part" {
		return nil
	}
	d, app := b.descriptorOf(f.X)
	if d == nil || d.Scope != "box" {
		return nil
	}
	p := &boxPart{body: b, t: d.Type, name: func() *ir.Value { return b.raw(d.Key) }}
	p.prefix, p.owner = b.owner(app)
	if d.KeyType == "" {
		b.arity(call, d.Name+".Part", 0)
	} else {
		b.arity(call, d.Name+".Part", 1)
		p.name = b.keyOf(d, call.Args[0])
	}
	fixed := uint64(0)
	for i := len(path) - 1; i >= 0; i-- {
		done := b.here(path[i])
		s := b.step(p.t, path[i])
		p.t = s.of()
		of := b.layout(p.t)
		if of.dynamic || s.in.list && s.in.n == 0 {
			b.fail(path[i].Pos(), "E_TYPE", "this part of a %s has no fixed place", d.Type)
		}
		switch {
		case !s.in.list:
			_, places, _ := tupleShape(b.shapes(s.in.types))
			if fixed += places[s.field].at; of.flag {
				p.bit = b.num(places[s.field].bit)
			}
		case of.flag:
			b.bound(s, nil)
			p.at = b.plus(p.at, b.one("/", ir.Uint, s.index, b.num(8)))
			p.bit = b.one("%", ir.Uint, s.index, b.num(8))
		default:
			b.bound(s, nil)
			p.at = b.plus(p.at, b.times(s.index, of.size))
		}
		done()
	}
	if p.at == nil {
		p.at = b.num(fixed)
	} else {
		p.at = b.add64(p.at, fixed)
	}
	return p
}

func (b *body) plus(x, y *ir.Value) *ir.Value {
	if x == nil {
		return y
	}
	return b.one("+", ir.Uint, x, y)
}

// access runs an operation on the box at the place of the part.
func (p *boxPart) access(op string, res []ir.Type, name, last *ir.Value) []*ir.Value {
	return p.op(p.prefix+op, res, nil, append(slices.Clone(p.owner), name, p.at, last)...)
}

// extract reads the bytes of the part, which are one byte for a bool.
func (p *boxPart) extract(name *ir.Value) *ir.Value {
	return p.access("extract", []ir.Type{ir.Bytes}, name, p.num(p.layout(p.t).size))[0]
}

func (p *boxPart) read() *ir.Value {
	raw := p.extract(p.name())
	if p.bit != nil {
		return p.one("getbit", ir.Bool, raw, p.bit)
	}
	if p.layout(p.t).loose {
		p.check(p.t, raw)
	}
	return p.part(p.t, raw)
}

func (p *boxPart) write(v *ir.Value) {
	name := p.name()
	if p.bit != nil {
		v = p.one("setbit", ir.Bytes, p.extract(name), p.bit, v)
	} else {
		v = p.encode(v)
	}
	p.access("replace", nil, name, v)
}

// zero makes the zero value of any type with a wire encoding.
func (b *body) zero(t ir.Type) *ir.Value {
	l := b.layout(t)
	switch {
	case flags(t):
		return b.as(b.flag(false), t)
	case base(t) == ir.Uint:
		return b.as(b.num(0), t)
	case base(t) == ir.Address:
		return b.op("global", []ir.Type{t}, []string{"ZeroAddress"})[0]
	case base(t) == ir.Bytes:
		return b.as(b.raw(""), t)
	case base(t) == ir.String:
		return b.one(ir.OpView, t, b.raw(""))
	case base(t).Kind() == avm.Word:
		return b.one(ir.OpView, t, b.num(0))
	case l.dynamic:
		return b.one(ir.OpView, t, b.raw(string(b.blank(l))))
	}
	return b.one(ir.OpView, t, b.one("bzero", ir.Bytes, b.num(l.size)))
}

// blank is the encoding of the zero value.
func (u *unit) blank(l *layout) []byte {
	if !l.dynamic || l.list && l.n == 0 || !l.compound() {
		return make([]byte, l.size)
	}
	types := l.types
	for range l.n {
		types = append(types, l.of)
	}
	shapes := u.shapes(types)
	_, places, _ := tupleShape(shapes)
	out := make([]byte, head(shapes, places))
	for i, t := range types {
		if shapes[i].dynamic {
			binary.BigEndian.PutUint16(out[places[i].at:], uint16(len(out)))
			out = append(out, u.blank(u.layout(t))...)
		}
	}
	return out
}
