package lower

import (
	"slices"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// value is what an expression gives: a value of the AVM, the parts of a tuple,
// or a constant of Python that has no type of the AVM yet. It is empty for a
// function without a result.
type value struct {
	t     check.Type
	v     *ir.Value
	parts []value
	k     *check.Const
	name  string             // of the member that a key belongs to
	set   map[string]entries // parameters of an inner transaction
	sent  *sent
}

func (v value) leaves(out *[]*ir.Value) {
	if v.v != nil {
		*out = append(*out, v.v)
	}
	for _, p := range v.parts {
		p.leaves(out)
	}
}

// kind gives the type of a value in TGIR.
func (u *unit) kind(t check.Type, at any) ir.Type {
	_, _, array := t.Array()
	switch {
	case t.Class == nil:
	case flat(t) && t.Shared:
		return ir.Uint
	case flat(t):
		return ir.Bytes
	case array || t.Class.Struct || t.Is("algopy.arc4.Tuple") || t.Is("algopy.arc4.String") || t.Is("algopy.FixedBytes"):
		return u.wire(t, at)
	case t.Is("algopy.arc4.Bool"):
		return u.codec.Raw("bool", 1)
	case t.Is("algopy.arc4._Number"):
		return ir.Legacy
	case t.Encoded():
		return u.wire(t, at)
	case t.Proxy():
		return ir.Bytes
	case t.Group() != nil:
		return ir.Uint
	}
	for k := t.Class; k != nil; k = k.Base.Class {
		switch k.Name {
		case "algopy.UInt64", "algopy.Asset", "algopy.Application":
			return ir.Uint
		case "builtins.bool":
			return ir.Bool
		case "algopy.String":
			return ir.String
		case "algopy.BigUInt":
			return ir.Legacy
		case "algopy.Bytes", "algopy.Account", "algopy.BytesBacked":
			return ir.Bytes // an Account can have any length
		}
	}
	u.Fail(at, syntax.Unsupported, "a value of type %s is not supported here yet", t)
	return ""
}

// kinds gives the types of all parts of a value.
func (u *unit) kinds(t check.Type, at any) []ir.Type {
	if t.Class == nil || t.Is("builtins.Never") {
		return nil
	}
	if !t.Tuple() {
		return []ir.Type{u.kind(t, at)}
	}
	var out []ir.Type
	for _, p := range t.Parts() {
		out = append(out, u.kinds(p, at)...)
	}
	return out
}

// shape puts the values of the AVM into a value of type t.
func (b *body) shape(t check.Type, list *[]*ir.Value) value {
	v := value{t: t}
	if t.Class == nil || t.Is("builtins.Never") {
		return v
	}
	if !t.Tuple() {
		v.v, *list = (*list)[0], (*list)[1:]
		return v
	}
	for _, p := range t.Parts() {
		v.parts = append(v.parts, b.shape(p, list))
	}
	return v
}

// as turns a value into one of another type that takes it.
func (b *body) as(v value, t check.Type) value {
	switch {
	case v.set != nil || v.sent != nil:
		return v
	case t.Class == nil && len(t.Args) > 0: // what the first type accepts
		return b.as(v, t.Args[0])
	case t.Class == nil || t.Is("builtins.object") || t.Is("builtins.Never") || t.Python():
		return v
	case v.k != nil:
		return b.literal(*v.k, t)
	case t.Tuple():
		out := value{t: t}
		for i, p := range t.Parts() {
			out.parts = append(out.parts, b.as(v.parts[i], p))
		}
		return out
	case flat(t) && flat(v.t) && t.Shared != v.t.Shared:
		if v.t.Shared { // else a change would be lost
			b.Fail(b.At, syntax.Unsupported, "this use of a second reference to a ReferenceArray is not supported")
		}
		return b.share(v)
	}
	to := b.kind(t, b.At)
	switch from := v.v.Type; {
	case from == to:
	case t.Is("algopy.arc4.String") && !v.t.Encoded(), t.Is("algopy.arc4.DynamicBytes") && !v.t.Encoded():
		v.v = b.Op(ir.OpView, to, b.sized(v.v))
	case t.Is("algopy.arc4.Bool") && from == ir.Bool:
		return b.unpack(t, v.v)
	case to == ir.Legacy && from.Kind() == avm.Word:
		v.v = b.Op("itob", to, v.v)
	default:
		v.v = b.Op(ir.OpView, to, v.v)
	}
	return value{t: t, v: v.v, name: v.name}
}

// literal makes a value of the AVM of a constant.
func (b *body) literal(k check.Const, t check.Type) value {
	if !k.Known() {
		yes, no := &ir.Block{}, &ir.Block{}
		b.cond(k.If, yes, no)
		return b.choose(t, yes, no, func() value { return b.literal(*k.Yes, t) }, func() value { return b.literal(*k.No, t) })
	}
	v := value{t: t}
	kind := b.kind(t, b.At)
	number := t.Up("algopy.arc4._Number").Class != nil && !t.Is("algopy.arc4._Number") // that one is only for operators
	if whole := number || t.Is("algopy.arc4.Bool") || kind == ir.Legacy || kind.Kind() == avm.Word; whole != (k.Int != nil) {
		b.Fail(b.At, "E_TYPE", "a constant %s cannot be a value of type %s", k.Type, t) // never as empty bytes
	}
	switch {
	case number:
		v.v = b.whole(k, t, b.At)
	case t.Is("algopy.arc4.UFixedNxM"), t.Is("algopy.arc4.BigUFixedNxM"):
		v.v = b.Text(kind, b.decimal(b.At, k.Text, t))
	case t.Is("algopy.arc4.String"), t.Is("algopy.arc4.DynamicBytes"):
		if len(k.Text) > avm.MaxValue-2 {
			b.Fail(b.At, "E_TYPE", "the constant has more than %d bytes", avm.MaxValue-2)
		}
		v.v = b.Text(kind, prefix(k.Text))
	case t.Is("algopy.arc4.Address"), t.Is("algopy.Account") && k.Type.Is("builtins.str"):
		v.v = b.Text(kind, b.address(b.At, k.Text))
	case t.Is("algopy.arc4.Bool"):
		v.v = b.Text(kind, map[bool]string{true: "\x80", false: "\x00"}[k.True()])
	case kind == ir.Legacy:
		if k.Int.Sign() < 0 || k.Int.BitLen() > 512 {
			b.Fail(b.At, "E_TYPE", "%s does not fit a BigUInt", k.Int)
		}
		v.v = b.Text(kind, string(k.Int.Bytes()))
	case kind.Kind() == avm.Word:
		if !k.Int.IsUint64() {
			b.Fail(b.At, "E_TYPE", "%s does not fit a UInt64", k.Int)
		}
		if t.Is("builtins.bool") && !k.Type.Is("builtins.bool") {
			kind = ir.Uint // for a comparison
		}
		v.v = b.Word(kind, k.Int.Uint64())
	default:
		if len(k.Text) > avm.MaxValue {
			b.Fail(b.At, "E_TYPE", "the constant has more than %d bytes", avm.MaxValue)
		}
		v.v = b.Text(kind, k.Text)
	}
	return v
}

// value evaluates an expression.
func (b *body) value(e parser.Expr) value { return b.want(e, b.Types[e]) }

// word evaluates an expression as one value of the AVM.
func (b *body) word(e parser.Expr, t check.Type) *ir.Value { return b.want(e, t).v }

// want evaluates an expression for a place of type t. An "and", an "or" and a
// choice pass that on, because their parts can have different types.
func (b *body) want(e parser.Expr, t check.Type) value {
	defer b.here(e)()
	if k, constant := b.Consts[e]; constant {
		for t.Class == nil && len(t.Args) > 0 {
			t = t.Args[0]
		}
		if t.Is("builtins.object") || t.Python() || t.Class == nil {
			t = k.Type
		}
		if t.Python() {
			return value{t: k.Type, k: &k}
		}
		return b.as(value{k: &k}, t)
	}
	switch n := e.(type) {
	case *parser.BoolOp:
		return b.decide(n, b.Rest[n], t)
	case *parser.IfExp:
		if t.Class == nil {
			t = b.Types[n]
		}
		yes, no := &ir.Block{}, &ir.Block{}
		before := b.straight
		b.straight = b.ready(n.Body) && b.ready(n.OrElse) && b.plain(n.Test)
		b.cond(n.Test, yes, no)
		b.straight = before
		return b.choose(t, yes, no, func() value { return b.want(n.Body, t) }, func() value { return b.want(n.OrElse, t) })
	}
	v := b.expr(e)
	if b.Cur == nil {
		return v
	}
	return b.as(v, t)
}

// ready reports whether PuyaPy has the value of an expression already. It
// chooses between two of these with one operation, and without a branch.
func (b *body) ready(e parser.Expr) bool {
	if _, constant := b.Consts[e]; constant {
		return true
	}
	switch n := e.(type) {
	case *parser.Name:
		return true
	case *parser.Attribute:
		f := b.Calls[check.Op{Node: n}]
		return f != nil && f.Number != nil
	case *parser.Call:
		f := b.Calls[check.Op{Node: n}]
		if f == nil {
			return false
		}
		constant, known := constants[f.Name]
		return known && (constant || len(n.Args) > 0) && !slices.ContainsFunc(n.Args, func(a parser.Expr) bool {
			k, constant := b.Consts[a]
			return !constant || k.Type.Is("builtins.bool")
		})
	}
	return false
}

// constants are the functions that give a constant for a constant, true if also
// without an argument.
var constants = map[string]bool{
	"algopy.UInt64.__init__": true, "algopy.BigUInt.__init__": true, "algopy.Bytes.__init__": true,
	"algopy.Bytes.from_hex": true, "algopy.Bytes.from_base32": true, "algopy.Bytes.from_base64": true,
	"algopy.FixedBytes.from_hex": true, "algopy.FixedBytes.from_base32": true, "algopy.FixedBytes.from_base64": true,
	"algopy.arc4._Number.__init__": true, "algopy.arc4.UFixedNxM.__init__": true, "algopy.arc4.BigUFixedNxM.__init__": true,
	"algopy.FixedBytes.__init__": false, "algopy.Account.__init__": false, "algopy.arc4.Address.__init__": false,
}

// plain reports whether PuyaPy tests an expression without a branch. That is so
// for "x and y" if y is ready.
func (b *body) plain(e parser.Expr) bool {
	n, ok := e.(*parser.BoolOp)
	return !ok || len(n.Values) == 2 && b.Types[e].Is("builtins.bool") && b.ready(n.Values[1]) && b.plain(n.Values[0])
}

func is[T parser.Expr](e parser.Expr) bool {
	_, yes := e.(T)
	return yes
}

// truth returns a word that is zero for a value that is false.
func (b *body) truth(e parser.Expr) *ir.Value {
	_, constant := b.Consts[e]
	if _, ok := e.(*parser.BoolOp); ok || constant {
		yes, no := &ir.Block{}, &ir.Block{}
		if k := b.Consts[e]; constant && k.Known() {
			return b.Word(ir.Bool, map[bool]uint64{true: 1}[k.True()])
		}
		b.cond(e, yes, no)
		return b.either(yes, no)
	}
	if b.Types[e].Proxy() {
		return b.exists(b.entry(b.value(e)))
	}
	return b.holds(b.value(e))
}

// holds asks a value whether it is true.
func (b *body) holds(v value) *ir.Value {
	if v.t.Tuple() {
		return b.Word(ir.Bool, uint64(min(len(v.parts), 1)))
	}
	number := v.t.Up("algopy.arc4._Number").Class != nil || v.t.Is("algopy.arc4.UFixedNxM") || v.t.Is("algopy.arc4.BigUFixedNxM")
	_, _, array := v.t.Array()
	switch {
	case v.t.Is("algopy.String"), v.t.Is("algopy.Bytes"):
		return b.Op("len", ir.Uint, v.v)
	case v.t.Is("algopy.BigUInt"):
		zero := b.Text(ir.Legacy, "")
		b.limit(v.v)
		return b.Op("b!=", ir.Bool, v.v, zero)
	case v.t.Is("algopy.Account"), v.t.Is("algopy.arc4.Address"):
		return b.Op("!=", ir.Bool, v.v, b.Imm("global", v.v.Type, []string{"ZeroAddress"}))
	case number:
		return b.Op("!=", ir.Bool, v.v, b.Text(v.v.Type, b.codec.Zero(v.v.Type)))
	case v.t.Is("algopy.arc4.String"):
		return b.Op("!=", ir.Bool, v.v, b.Text(v.v.Type, "\x00\x00"))
	case v.t.Is("algopy.arc4.Bool"):
		return b.Op("!=", ir.Bool, v.v, b.Text(v.v.Type, "\x00"))
	case flat(v.t):
		return b.Op("len", ir.Uint, b.elems(v))
	case array:
		return b.codec.Count(b.Builder, v.v.Type, v.v)
	}
	return v.v
}

// flag is truth as a value of type bool.
func (b *body) flag(e parser.Expr) *ir.Value {
	if v := b.truth(e); v.Type == ir.Bool {
		return v
	} else {
		return b.Op("!=", ir.Bool, v, b.Word(ir.Uint, 0))
	}
}

// cond jumps to one of two blocks.
func (b *body) cond(e parser.Expr, yes, no *ir.Block) {
	defer b.here(e)()
	// "False and x" is a constant with a use of x.
	if k, constant := b.Consts[e]; constant && !is[*parser.BoolOp](e) {
		b.known(k, yes, no)
		return
	}
	switch n := e.(type) {
	case *parser.UnaryOp:
		if n.Op == "Not" {
			b.cond(n.Operand, no, yes)
			return
		}
	case *parser.BoolOp:
		for i, x := range n.Values {
			if i == len(n.Values)-1 {
				b.cond(x, yes, no)
				return
			}
			next := &ir.Block{}
			if n.Op == "And" {
				b.cond(x, next, no)
			} else {
				b.cond(x, yes, next)
			}
			if b.Start(next); b.Cur == nil {
				return
			}
		}
	case *parser.Compare:
		if len(n.Ops) > 1 {
			left := b.value(n.Left)
			for i, x := range n.Comparators {
				op := check.Op{Node: n, At: i}
				right := b.value(x)
				next := yes
				if i < len(n.Ops)-1 {
					next = &ir.Block{}
				}
				if k, fixed := b.Fixed[op]; fixed {
					b.known(k, next, no)
				} else {
					b.Leave(ir.Branch, []*ir.Value{b.compare(op, n.Ops[i], left, right)}, next, no)
				}
				if next != yes {
					if b.Start(next); b.Cur == nil {
						return
					}
				}
				left = right
			}
			return
		}
	}
	b.Leave(ir.Branch, []*ir.Value{b.truth(e)}, yes, no)
}

// known is cond for a constant.
func (b *body) known(k check.Const, yes, no *ir.Block) {
	if k.Known() {
		// A branch all the same, because PuyaPy sees a use in statements that
		// never run. The optimizer removes them after discard.
		from, sure := b.Cur, yes
		if !k.True() {
			sure = no
		}
		b.Leave(ir.Branch, []*ir.Value{b.Word(ir.Bool, map[bool]uint64{true: 1}[k.True()])}, yes, no)
		b.sure[from] = sure
		return
	}
	first, second := &ir.Block{}, &ir.Block{}
	b.cond(k.If, first, second)
	if b.Start(first); b.Cur != nil {
		b.known(*k.Yes, yes, no)
	}
	if b.Start(second); b.Cur != nil {
		b.known(*k.No, yes, no)
	}
}

// choose gives the value of one of two blocks. Several parts go through
// variables, because a block takes only one value.
func (b *body) choose(t check.Type, yes, no *ir.Block, first, second func() value) value {
	kinds := b.kinds(t, b.At)
	end, v := &ir.Block{}, (*ir.Value)(nil)
	var parts []*ir.Local
	if len(kinds) == 1 {
		end, v = b.Join(kinds[0])
	} else {
		for _, k := range kinds {
			parts = append(parts, b.NewLocal("a choice", k))
		}
	}
	for _, part := range []struct {
		at    *ir.Block
		value func() value
	}{{yes, first}, {no, second}} {
		if b.Start(part.at); b.Cur == nil {
			continue
		}
		var out []*ir.Value
		b.as(part.value(), t).leaves(&out)
		if len(kinds) != 1 {
			for i, x := range out {
				b.Set(parts[i], x)
			}
			out = nil
		}
		b.Leave(ir.Jump, out, end)
	}
	b.Start(end)
	out := []*ir.Value{v}
	if len(kinds) != 1 {
		out = nil
		for _, l := range parts {
			out = append(out, b.Get(l))
		}
	}
	return b.shape(t, &out)
}

// either gives true in one block and false in the other.
func (b *body) either(yes, no *ir.Block) *ir.Value {
	end, v := b.Join(ir.Bool)
	for i, at := range []*ir.Block{no, yes} {
		if b.Start(at); b.Cur != nil {
			b.Leave(ir.Jump, []*ir.Value{b.Word(ir.Bool, uint64(i))}, end)
		}
	}
	b.Start(end)
	return v
}

// decide gives the operand that decides an "and" or an "or".
func (b *body) decide(n *parser.BoolOp, values []parser.Expr, t check.Type) value {
	if len(values) == 1 {
		return b.want(values[0], t)
	}
	before, flag := b.straight, t.Is("builtins.bool")
	b.straight = flag && b.plain(n)
	first := b.want(values[0], t)
	last := flag && !b.straight // PuyaPy has a branch for the last value too
	b.straight = before
	test := first
	if _, constant := b.Consts[values[0]]; !constant && !t.Tuple() {
		// Nothing has changed the value, so its own type can decide.
		test.t = b.Types[values[0]]
		if test.v.Type != b.kind(test.t, n) {
			test.t = first.t
		}
	}
	rest, stop := &ir.Block{}, &ir.Block{}
	yes, no := rest, stop
	if n.Op == "Or" {
		yes, no = no, yes
	}
	b.Leave(ir.Branch, []*ir.Value{b.holds(test)}, yes, no)
	v := b.choose(first.t, stop, rest, func() value { return first }, func() value { return b.decide(n, values[1:], t) })
	if last {
		b.tested[v.v] = true
	}
	return v
}

func (b *body) expr(e parser.Expr) value {
	t := b.Types[e]
	single := func(v *ir.Value) value { return value{t: t, v: v} }
	switch n := e.(type) {
	case *parser.Name:
		if p, ok := b.locals[n.Id]; ok {
			return b.get(p)
		}
	case *parser.NamedExpr:
		p := b.locals[n.Target.(*parser.Name).Id]
		v := b.as(b.value(n.Value), p.t)
		b.set(p, v)
		return v
	case *parser.Tuple:
		v := value{t: t}
		for _, x := range n.Elts {
			v.parts = append(v.parts, b.value(x))
		}
		return v
	case *parser.Attribute:
		if s := b.field(n); s != nil && s.Proxy {
			return value{t: t, v: b.Text(ir.Bytes, s.Key), name: "self." + s.Name}
		}
		if b.kept(n) {
			return b.load(b.slot(n))
		}
		if f := b.Calls[check.Op{Node: n}]; f != nil {
			if f.Number != nil {
				return single(b.Word(ir.Uint, f.Number.Uint64()))
			}
			if !f.Self {
				return b.run(f, nil)
			}
			if on := b.Types[n.Value]; on.Group() != nil || on.Sent() {
				return b.fieldOf(b.value(n.Value), f, nil, n)
			}
			return b.method(n, f, n.Value, nil)
		}
		return b.piece(n)
	case *parser.Subscript:
		_, cut := n.Slice.(*parser.Slice)
		if _, _, array := b.Types[n.Value].Array(); !cut && (array || b.Types[n.Value].Is("algopy.arc4.Tuple")) {
			return b.piece(n)
		}
		if b.kept(n) {
			return b.load(b.slot(n))
		}
		return b.part(n)
	case *parser.Call:
		return b.call(n)
	case *parser.BinOp:
		if f := b.Calls[check.Op{Node: n}]; f != nil && f.Code != "join" {
			return b.operate(check.Op{Node: n}, b.want(n.Left, self(f, b.Types[n.Left], b.Types[n.Right])), n.Right)
		}
		return b.operate(check.Op{Node: n}, b.value(n.Left), n.Right)
	case *parser.UnaryOp:
		if n.Op == "Not" {
			return single(b.Op("!", ir.Bool, b.truth(n.Operand)))
		}
		f := *b.Calls[check.Op{Node: n}]
		f.Result = t
		v := b.want(n.Operand, t)
		if f.Code == "..." || f.Code == "" {
			return v
		}
		return b.run(&f, []*ir.Value{v.v})
	case *parser.Compare:
		if len(n.Ops) == 1 {
			left := b.value(n.Left)
			return single(b.compare(check.Op{Node: n}, n.Ops[0], left, b.value(n.Comparators[0])))
		}
		yes, no := &ir.Block{}, &ir.Block{}
		b.cond(n, yes, no)
		return single(b.either(yes, no))
	}
	b.Fail(e, syntax.Unsupported, "a value of type %s is not supported here yet", t)
	return value{}
}

// piece reads a field of a record or an element of an array, from a box only
// what it needs.
func (b *body) piece(e parser.Expr) value {
	if b.alone(e) {
		return b.path(e).walk().read()
	}
	if n, ok := e.(*parser.Attribute); ok {
		return b.pick1(b.value(n.Value), b.Types[e], slices.IndexFunc(b.Types[n.Value].Class.Fields, func(f check.Param) bool { return f.Name == n.Attr }), nil)
	}
	n := e.(*parser.Subscript)
	all := b.value(n.Value)
	if _, _, array := all.t.Array(); array {
		return b.pick1(all, b.Types[e], 0, b.index(n.Slice))
	}
	return b.pick1(all, b.Types[e], b.position(n.Slice, len(all.t.Parts())), nil)
}

// self gives the type that both sides of an operator take.
func self(f *check.Func, l, r check.Type) check.Type {
	if l.Up(f.Class.Name).Class == nil {
		l = r
	}
	if f.Class.Name == "algopy.arc4._Number" || !l.Encoded() && !l.Class.Struct && len(l.Args) == 0 {
		return check.Type{Class: f.Class}
	}
	return l
}

// operate runs an operator. Both sides take the class that has it.
func (b *body) operate(op check.Op, left value, r parser.Expr) value {
	f := b.Calls[op]
	if f != nil {
		to := self(f, left.t, b.Types[r])
		switch {
		case to.Is("algopy.FixedBytes"):
			other := b.word(r, b.Bytes)
			_, change := op.Node.(*parser.AugAssign)
			if change && b.Types[r].Is("algopy.Bytes") {
				b.long(other, to.Args[0].Size, bytesOf(to.Args[0].Size))
			}
			if change || f.Result.Param != "" {
				same := *f
				same.Result, f = to, &same
			}
			return b.run(f, []*ir.Value{b.as(left, b.Bytes).v, other})
		case f.Code == "join" && left.t.Tuple():
			b.Fail(r, syntax.Unsupported, "a tuple in front of an array is not supported")
		case f.Code == "join" && to.Is("algopy.arc4.String"):
			return b.longer(b.as(left, to), b.want(r, to))
		case f.Code == "join":
			return b.longer(left, b.value(r))
		}
		return b.run(f, []*ir.Value{b.as(left, to).v, b.word(r, to)})
	}
	right := b.value(r)
	if left.k != nil { // a tuple several times
		left, right = right, left
	}
	out := value{parts: left.parts}
	if right.k != nil {
		out.parts = nil
		for n := right.k.Int.Int64(); n > 0; n-- {
			out.parts = append(out.parts, left.parts...)
		}
	} else {
		out.parts = append(out.parts[:len(out.parts):len(out.parts)], right.parts...)
	}
	out.t.Class = left.t.Class
	out.t = tuple(left.t, out.parts)
	return out
}

// tuple gives the type of several values.
func tuple(like check.Type, parts []value) check.Type {
	t := check.Type{Class: like.Class}
	for _, p := range parts {
		t.Args = append(t.Args, p.t)
	}
	return t
}

// run applies an operation of the AVM. Its arguments have their types already.
func (b *body) run(f *check.Func, args []*ir.Value) value {
	op, imm := words(f.Code)
	switch {
	case op == "view":
		v := value{t: f.Result, v: args[0]}
		if to := b.kind(f.Result, b.At); to != v.v.Type {
			v.v = b.Op(ir.OpView, to, v.v)
		}
		return v
	case limited[op]:
		b.limit(args...)
	}
	in := &ir.Instr{Op: op, Imm: imm, Args: args}
	out := b.untyped(in, b.kinds(f.Result, b.At))
	return b.shape(f.Result, &out)
}

// limited lists the operations on large integers, which take 64 bytes at most.
var limited = map[string]bool{"b+": true, "b-": true, "b*": true, "b/": true, "b%": true, "bsqrt": true,
	"b==": true, "b!=": true, "b<": true, "b<=": true, "b>": true, "b>=": true}

// limit keeps the length that all versions before AVM 14 allow.
func (b *body) limit(args ...*ir.Value) {
	n := len(b.Cur.Code)
	for _, v := range args {
		b.Do("assert", b.Op("<=", ir.Bool, b.Op("len", ir.Uint, v), b.Word(ir.Uint, 64)))
	}
	for _, in := range b.Cur.Code[n:] {
		in.Limit = true
	}
}

// comparisons gives the operation behind each comparison of the source.
var comparisons = map[string]string{"Eq": "==", "NotEq": "!=", "Lt": "<", "LtE": "<=", "Gt": ">", "GtE": ">="}

func (b *body) compare(op check.Op, name string, l, r value) *ir.Value {
	switch {
	case name == "In" || name == "NotIn":
		v := b.contains(r, l)
		if name == "NotIn" {
			v = b.Op("!", ir.Bool, v)
		}
		return v
	case l.t.Tuple() && r.t.Tuple():
		v := b.equal(l, r)
		if name == "NotEq" {
			v = b.Op("!", ir.Bool, v)
		}
		return v
	}
	return b.apply(b.Calls[op], comparisons[name], l, r)
}

// apply compares two values that are no tuples.
func (b *body) apply(f *check.Func, op string, l, r value) *ir.Value {
	to := self(f, l.t, r.t)
	if to.Is("algopy.FixedBytes") {
		to = b.Bytes
	}
	if f.Code[0] == 'b' {
		op = "b" + op
	}
	x, y := b.as(l, to).v, b.as(r, to).v
	if to.Is("algopy.arc4.Bool") && !(l.t.Is("algopy.arc4.Bool") && r.t.Is("algopy.arc4.Bool")) {
		// The first bit against a bool, but all bits against another arc4.Bool.
		x, y = b.pack(value{t: to, v: x}), b.pack(value{t: to, v: y})
	}
	if limited[op] {
		b.limit(x, y)
	}
	return b.Op(op, ir.Bool, x, y)
}

// equal compares any two values.
func (b *body) equal(l, r value) *ir.Value {
	if l.t.Tuple() && r.t.Tuple() {
		if len(l.parts) != len(r.parts) || len(l.parts) == 0 {
			return b.Word(ir.Bool, map[bool]uint64{true: 1}[len(l.parts) == len(r.parts)])
		}
		all := b.equal(l.parts[0], r.parts[0])
		for i := range l.parts[1:] {
			all = b.Op("&&", ir.Bool, all, b.equal(l.parts[i+1], r.parts[i+1]))
		}
		return all
	}
	if l.k != nil && r.k != nil && l.k.Known() && r.k.Known() {
		same := l.k.Text == r.k.Text && (l.k.Int == nil || l.k.Int.Cmp(r.k.Int) == 0)
		return b.Word(ir.Bool, map[bool]uint64{true: 1}[same])
	}
	f := b.Operator("eq", l.t, r.t)
	if f == nil {
		b.Fail(b.At, "E_TYPE", "%s cannot be compared with %s", l.t, r.t)
	}
	return b.apply(f, "==", l, r)
}
