package lower

import (
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// words splits an operation of a declaration into its name and immediates.
func words(code string) (string, []string) {
	f := strings.Fields(code)
	return f[0], f[1:]
}

// call runs a function. PuyaPy evaluates the arguments in the order of the
// parameters, where Python follows the source.
func (b *body) call(n *parser.Call) value {
	defer b.here(n)()
	f, args := b.Calls[check.Op{Node: n}], b.Args[n]
	a, member := n.Func.(*parser.Attribute)
	if t := b.Typed[n]; t != nil {
		return b.called(n, f.Name, t)
	}
	if f != nil && !f.User {
		if v, ok := b.transaction(n, f, args); ok {
			return v
		}
	}
	switch {
	case b.Templates[n] != nil:
		return b.template(b.Templates[n])
	case f != nil && f.Name == "typing.reveal_type":
		if _, constant := b.Consts[n.Args[0]]; !constant {
			b.value(n.Args[0])
		}
		return value{}
	case f == nil: // tuple(...)
		out := value{t: b.Types[n]}
		if len(n.Args) == 0 {
			return out
		}
		v := b.value(n.Args[0])
		if _, _, array := v.t.Array(); array || v.t.Is("algopy.FixedBytes") {
			return value{t: out.t, parts: b.elements(v, len(out.t.Args))}
		}
		if out.t.Is("algopy.arc4.Tuple") {
			v.t = check.Type{Class: b.Tuple(), Args: out.t.Args}
			return value{t: out.t, v: b.Op(ir.OpView, b.kind(out.t, n), b.pack(v))}
		}
		if v.k == nil {
			out.parts = v.parts
			return out
		}
		list := []rune(v.k.Text)
		if !v.k.Type.Is("builtins.str") {
			for i, t := range out.t.Args {
				out.parts = append(out.parts, value{t: t, k: &check.Const{Type: t, Int: big.NewInt(int64(v.k.Text[i]))}})
			}
			return out
		}
		for i, t := range out.t.Args {
			out.parts = append(out.parts, value{t: t, k: &check.Const{Type: t, Text: string(list[i])}})
		}
		return out
	case f.Name == "_replace":
		v := b.value(a.Value)
		if !v.t.Tuple() {
			for i, x := range args {
				if x != nil {
					v.v = b.codec.Write(b.Builder, b.wire(v.t, n), v.v, i, nil, b.pack(b.want(x, f.Params[i].Type)))
				}
			}
			return b.as(value{t: b.Bytes, v: v.v}, v.t)
		}
		v.parts = append([]value{}, v.parts...)
		for i, x := range args {
			if x != nil {
				v.parts[i] = b.want(x, b.Types[n].Parts()[i])
			}
		}
		return v
	case f.User || f.Name == "object.__init__" || f.Name == check.Router:
		router := f.Name == check.Router
		if f = b.dispatch(n, f); f == nil && router {
			return b.routed()
		} else if f == nil {
			return value{}
		}
		if f.Class != nil && f.Def.Name == "approval_program" && b.contract.Init != nil {
			b.create(b.contract.Init) // PuyaPy does this in front of each approval program
		}
		in := &ir.Instr{Op: ir.OpCall, Callee: b.function(f)}
		b.nested(in)
		b.ran++
		for i, x := range args {
			b.want(x, f.Params[i].Type).leaves(&in.Args)
		}
		out := b.Add(in, in.Callee.Results...)
		result := b.shape(f.Result, &out)
		for _, i := range f.Outs {
			b.back(args[i], b.shape(f.Params[i].Type, &out))
		}
		return result
	case member && b.Types[a.Value].Class != nil && f.Self:
		return b.method(n, f, a.Value, args)
	case strings.HasSuffix(f.Name, ".__init__"):
		return b.construct(n, f, args)
	}
	t := b.Types[n]
	switch f.Name {
	case "algopy.arc4.encode":
		return value{t: t, v: b.encode(b.value(args[0]))}
	case "algopy.arc4.decode":
		raw := b.word(args[1], b.Bytes)
		if k := b.Consts[args[2]]; args[2] == nil || k.True() {
			b.checked(t, raw)
		}
		return b.decode(t, raw)
	case "algopy.ensure_budget":
		want, payer := b.word(args[0], b.Word64), (*ir.Value)(nil)
		if args[1] != nil {
			payer = b.word(args[1], b.Word64)
		} else {
			payer = b.Word(ir.Uint, 0)
		}
		b.codec.Budget(b.Builder, want, payer)
		return value{}
	case "algopy.size_of":
		of := b.Types[args[0]]
		if of.Is("builtins.type") {
			of = of.Args[0]
		}
		if !of.Fixed() || of.Python() {
			b.Fail(args[0], "E_TYPE", "%s has no fixed size", of)
		}
		return value{t: t, v: b.Word(ir.Uint, b.length(of))}
	case "algopy.zero_bytes":
		if t.Is("algopy.arc4.Bool") {
			return value{t: t, v: b.Text(b.kind(t, n), "\x00")}
		}
		if to := b.wire(t, n); to.Kind() == avm.Word {
			return value{t: t, v: b.Word(to, 0)}
		} else {
			return b.unpack(t, b.zero(to))
		}
	case "algopy.FixedArray.full", "algopy.ImmutableFixedArray.full":
		of, size, _ := t.Array()
		x := b.want(args[0], of)
		return b.array(t, value{t: check.Type{Class: b.Tuple()}, parts: slices.Repeat([]value{x}, int(size))})
	case "algopy.FixedBytes.from_bytes", "algopy.arc4._ABI.from_bytes":
		raw := b.word(args[0], b.Bytes)
		if to := b.kind(t, n); raw.Type != to { // never b.as, which gives a text its length
			raw = b.Op(ir.OpView, to, raw)
		}
		return value{t: t, v: raw}
	case "algopy.arc4._ABI.from_log":
		return b.returned(b.word(args[0], b.Bytes), t)
	case "algopy.log":
		b.log(n)
		return value{}
	case "algopy.logged_assert", "algopy.logged_err":
		b.report(n, f, args)
		return value{t: f.Result}
	case "algopy.op.err":
		b.trap(b.text(args[0]))
		return value{t: f.Result}
	case "algopy.op.exit":
		b.Leave(ir.Finish, []*ir.Value{b.Op("!=", ir.Bool, b.word(args[0], b.Word64), b.Word(ir.Uint, 0))})
		return value{t: f.Result}
	case "algopy.Bytes.from_hex", "algopy.Bytes.from_base32", "algopy.Bytes.from_base64":
		return value{t: f.Result, v: b.Text(ir.Bytes, b.decoded(f.Name, args[0]))}
	case "algopy.FixedBytes.from_hex", "algopy.FixedBytes.from_base32", "algopy.FixedBytes.from_base64":
		text := b.decoded(f.Name, args[0])
		if uint64(len(text)) != t.Args[0].Size {
			b.Fail(args[0], "E_TYPE", "want %d bytes, got %d", t.Args[0].Size, len(text))
		}
		return value{t: t, v: b.Text(b.kind(t, n), text)}
	}
	return b.operation(f, args)
}

// trap ends the program with an error.
func (b *body) trap(message string) {
	b.Cur.Text = message
	b.Leave(ir.Trap, nil)
}

// back gives the variables behind an argument the values that a function left.
// Nobody has the value of another argument.
func (b *body) back(e parser.Expr, v value) {
	switch n := e.(type) {
	case *parser.Name:
		if t := b.Types[n]; t.Mutable() {
			b.set(b.locals[n.Id], v)
		}
	case *parser.Tuple:
		for i, x := range n.Elts {
			b.back(x, v.parts[i])
		}
	}
}

// elements reads all n elements of an array.
func (b *body) elements(v value, n int) (out []value) {
	of, _, array := v.t.Array()
	for i := range n {
		if !array { // FixedBytes
			out = append(out, value{t: b.Bytes, v: b.Op("extract3", ir.Bytes, v.v, b.Word(ir.Uint, uint64(i)), b.Word(ir.Uint, 1))})
			continue
		}
		out = append(out, b.unpack(of, b.codec.Item(b.Builder, b.wire(v.t, b.At), v.v, b.Word(ir.Uint, uint64(i)))))
	}
	return out
}

// text reads an argument that must be one constant str.
func (b *body) text(e parser.Expr) string {
	if e == nil {
		return ""
	}
	k, ok := b.Consts[e]
	if !ok || !k.Known() {
		b.Fail(e, "E_TYPE", "this must be a constant")
	}
	return k.Text
}

func (b *body) decoded(name string, e parser.Expr) string {
	out, err := check.Decode(name[strings.LastIndex(name, ".")+1:], b.text(e))
	if err != nil {
		b.Fail(e, "E_TYPE", "%v", err)
	}
	return out
}

// log writes all its arguments as one entry.
func (b *body) log(n *parser.Call) {
	var all, sep *ir.Value
	add := func(v *ir.Value) {
		if all == nil {
			all = v
		} else {
			all = b.Op("concat", ir.Bytes, all, v)
		}
	}
	for i, a := range n.Args {
		if i > 0 && sep != nil {
			add(sep)
		}
		add(b.raw(a))
		if i == 0 && len(n.Args) > 1 && len(n.Keywords) > 0 {
			sep = b.raw(n.Keywords[0].Value)
		}
	}
	if all == nil {
		all = b.Text(ir.Bytes, "")
	}
	b.Do("log", all)
}

// raw evaluates an expression as bytes. A number takes 8 of them.
func (b *body) raw(e parser.Expr) *ir.Value { return b.rawValue(b.value(e), e) }

func (b *body) rawValue(v value, e parser.Expr) *ir.Value {
	if v.k != nil {
		if v.t.Is("builtins.int") || v.t.Is("builtins.bool") {
			v = b.literal(*v.k, b.Word64)
		} else {
			return b.texts(*v.k, b.Bytes, func(text string) string { return text }).v
		}
	}
	switch {
	case v.v.Type.Kind() == avm.Word:
		return b.Op("itob", ir.Bytes, v.v)
	case v.v.Type != ir.Bytes:
		return b.Op(ir.OpView, ir.Bytes, v.v)
	}
	return v.v
}

var code = regexp.MustCompile(`^[0-9A-Za-z]+$`)

// report logs why a call fails, then fails.
func (b *body) report(n *parser.Call, f *check.Func, args []parser.Expr) {
	end := &ir.Block{}
	if f.Name == "algopy.logged_assert" {
		bad := &ir.Block{}
		b.cond(args[0], end, bad)
		b.Start(bad)
		args = args[1:]
	}
	id, message, prefix := b.text(args[0]), b.text(args[1]), "ERR"
	if args[2] != nil {
		prefix = b.text(args[2])
	}
	switch {
	case !code.MatchString(id):
		b.Fail(args[0], "E_TYPE", "the code of an error has only letters and digits")
	case strings.Contains(message, ":"):
		b.Fail(args[1], "E_TYPE", "the text of an error cannot have a colon")
	case prefix != "ERR" && prefix != "AER":
		b.Fail(args[2], "E_TYPE", "the prefix of an error is ERR or AER")
	}
	text := prefix + ":" + id
	if message != "" {
		text += ":" + message
	}
	reason := text // of the failure, which only the notes about the program have
	if args[3] != nil {
		reason = b.text(args[3])
	}
	if b.Cur != nil {
		b.Do("log", b.Text(ir.Bytes, text))
		b.trap(reason)
	}
	b.Start(end)
}

// written gives the fields of a record in the order of the source, in which
// Python evaluates them. The arguments of functions are evaluated in the order
// of the parameters, like PuyaPy does it.
func written(n *parser.Call, args []parser.Expr) (order []int) {
	list := slices.Clone(n.Args)
	for _, k := range n.Keywords {
		list = append(list, k.Value)
	}
	for _, x := range list {
		order = append(order, slices.Index(args, x))
	}
	return order
}

// construct makes a value of a class.
func (b *body) construct(n *parser.Call, f *check.Func, args []parser.Expr) value {
	t := b.Types[n]
	single := func(v *ir.Value) value { return value{t: t, v: v} }
	if t.Proxy() {
		key := slices.IndexFunc(f.Params, func(p check.Param) bool { return p.Name == "key" || p.Name == "key_prefix" })
		if args[key] == nil {
			b.Fail(n, "E_TYPE", "a %s that is no member needs a key", t)
		}
		if f.Params[0].Name == "initial_value" {
			b.Fail(n, syntax.Unsupported, "only a member can have an initial value")
		}
		return single(b.raw(args[key]))
	}
	if _, record := record(t); record && !t.Tuple() && !t.Is("algopy.arc4.Tuple") {
		parts := make([]*ir.Value, len(args))
		for _, i := range written(n, args) {
			parts[i] = b.pack(b.want(args[i], f.Params[i].Type))
		}
		return single(b.Op(ir.OpView, b.kind(t, n), b.codec.Join(b.Builder, "", parts)))
	}
	if f.Code == "make" {
		v := value{t: check.Type{Class: b.Tuple()}}
		if of, _, _ := t.Array(); f.Many.Class != nil || f.Many.Param != "" {
			for _, x := range args {
				v.parts = append(v.parts, b.want(x, of))
			}
		} else if args[0] != nil {
			v = b.value(args[0])
		}
		return b.array(t, v)
	}
	if t.Tuple() {
		v := value{t: t, parts: make([]value, len(args))}
		for _, i := range written(n, args) {
			v.parts[i] = b.want(args[i], t.Parts()[i])
		}
		return v
	}
	if len(args) == 0 || args[0] == nil {
		switch f.Name {
		case "algopy.Account.__init__":
			return single(b.Imm("global", ir.Bytes, []string{"ZeroAddress"}))
		case "algopy.arc4.Address.__init__":
			return single(b.Imm("global", b.kind(t, n), []string{"ZeroAddress"}))
		case "algopy.arc4.Bool.__init__":
			return single(b.Text(b.kind(t, n), "\x00"))
		}
		if kind := b.kind(t, n); t.Encoded() || t.Is("algopy.FixedBytes") {
			return single(b.zero(kind))
		} else if kind.Kind() == avm.Word {
			return single(b.Word(kind, 0))
		} else {
			return single(b.Text(kind, ""))
		}
	}
	k, constant := b.Consts[args[0]]
	switch f.Name {
	case "builtins.bool.__init__":
		return single(b.flag(args[0]))
	case "algopy.Account.__init__":
		if constant {
			return b.want(args[0], t)
		}
		v := b.word(args[0], f.Params[0].Type)
		b.Do("assert", b.Op("==", ir.Bool, b.Op("len", ir.Uint, v), b.Word(ir.Uint, 32))).Message = "Address length is 32 bytes"
		return single(v)
	case "algopy.arc4._Number.__init__":
		return single(b.numeral(t, args[0]))
	case "algopy.arc4.UFixedNxM.__init__", "algopy.arc4.BigUFixedNxM.__init__":
		if !constant {
			b.Fail(args[0], "E_TYPE", "this must be a constant")
		}
		return b.texts(k, t, func(text string) string { return b.decimal(args[0], text, t) })
	case "algopy.arc4.Address.__init__", "algopy.FixedBytes.__init__":
		if constant && k.Type.Is("builtins.str") {
			return b.want(args[0], t)
		}
		size, message := uint64(32), "Address length is 32 bytes"
		if t.Is("algopy.FixedBytes") {
			size, message = t.Args[0].Size, bytesOf(t.Args[0].Size)
		}
		if constant {
			return b.texts(k, t, func(text string) string {
				if uint64(len(text)) != size {
					b.Fail(args[0], "E_TYPE", "want %d bytes, got %d", size, len(text))
				}
				return text
			})
		}
		v := b.value(args[0])
		if v.t.Is("algopy.Bytes") {
			b.long(v.v, size, message)
		}
		return b.as(v, t)
	case "algopy.arc4.DynamicBytes.__init__":
		if len(f.Params) > 0 {
			return b.want(args[0], t)
		}
		v := value{t: check.Type{Class: b.Tuple()}}
		of, _, _ := t.Array()
		for _, x := range args {
			v.parts = append(v.parts, value{t: of, v: b.numeral(of, x)})
		}
		return b.array(t, v)
	case "algopy.arc4.String.__init__", "algopy.arc4.Bool.__init__":
		return b.want(args[0], t)
	case "algopy.UInt64.__init__", "algopy.BigUInt.__init__", "algopy.String.__init__", "algopy.Bytes.__init__",
		"algopy.Asset.__init__", "algopy.Application.__init__":
		return single(b.word(args[0], t))
	}
	b.Fail(n, syntax.Unsupported, "%s is not supported here yet", t)
	return value{}
}

// address reads the 58 characters that people use for an account.
func (u *unit) address(e any, text string) string {
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(text)
	if err != nil || len(raw) != 36 || len(text) != 58 { // the decoder skips line breaks
		u.Fail(e, "E_TYPE", "this is no address of an account")
	}
	if sum := sha512.Sum512_256(raw[:32]); string(sum[28:]) != string(raw[32:]) {
		u.Fail(e, "E_TYPE", "the checksum of the address is wrong")
	}
	return string(raw[:32])
}

// method uses a member of a value that algopy declares.
func (b *body) method(n parser.Expr, f *check.Func, on parser.Expr, args []parser.Expr) value {
	t := b.Types[on]
	_, _, array := t.Array()
	op, _ := words(f.Code + " ...")
	if h, ok := b.bytesInBox(on); ok && (op == "len" || f.Name == "algopy.FixedBytes.length") {
		return value{t: f.Result, v: b.inBox(h)}
	}
	switch {
	case t.Proxy():
		return b.storage(n, f, b.value(on), args)
	case array && f.Code != "", f.Code == "copy" || f.Code == "validate", t.Class.Struct:
		return b.parts(n, f, on, args)
	}
	v := b.value(on)
	switch {
	case op == "btoi" && t.Up("algopy.arc4.BigUIntN").Class != nil && t.Up("algopy.arc4.BigUIntN").Args[0].Size > 64:
		b.fits(b.Op("<=", ir.Bool, b.Op("bitlen", ir.Uint, v.v), b.Word(ir.Uint, 64)))
		size := t.Up("algopy.arc4.BigUIntN").Args[0].Size / 8
		return value{t: f.Result, v: b.Op("extract_uint64", ir.Uint, v.v, b.Word(ir.Uint, size-8))}
	case op == "getbit":
		return value{t: f.Result, v: b.pack(v)}
	case op == "assert":
		var in []*ir.Value
		for i, x := range args {
			in = append(in, b.word(x, f.Params[i].Type))
		}
		return b.existing(f, append(in, v.v))
	case f.Name == "algopy.Account.is_opted_in":
		return value{t: f.Result, v: b.holder(v.v, b.value(args[0]))}
	case op != "...":
		in := []*ir.Value{v.v}
		for i, x := range args {
			in = append(in, b.word(x, f.Params[i].Type))
		}
		return b.run(f, in)
	}
	uint := func(op string, x, y *ir.Value) *ir.Value { return b.Op(op, ir.Uint, x, y) }
	switch f.Name {
	case "algopy.FixedBytes.length":
		return value{t: f.Result, v: b.Word(ir.Uint, t.Args[0].Size)}
	case "algopy.arc4.Tuple.native":
		return b.unpack(b.Types[n], v.v)
	case "algopy.arc4.DynamicBytes.native":
		return value{t: f.Result, v: b.Imm("extract", ir.Bytes, []string{"2", "0"}, v.v)}
	case "algopy.arc4.String.native":
		return value{t: f.Result, v: b.Imm("extract", ir.String, []string{"2", "0"}, v.v)}
	case "algopy.String.startswith", "algopy.String.endswith":
		part := b.word(args[0], v.t)
		size, all := b.Op("len", ir.Uint, part), b.Op("len", ir.Uint, v.v)
		yes, no := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{b.Op("<=", ir.Bool, size, all)}, yes, no)
		return b.choose(f.Result, yes, no, func() value {
			from := b.Word(ir.Uint, 0)
			if f.Name == "algopy.String.endswith" {
				from = uint("-", all, size)
			}
			return value{t: f.Result, v: b.Op("==", ir.Bool, b.Op("extract3", ir.String, v.v, from, size), part)}
		}, func() value { return value{t: f.Result, v: b.Word(ir.Bool, 0)} })
	case "algopy.String.join":
		out := b.Text(ir.String, "")
		for i, p := range b.value(args[0]).parts {
			switch p = b.as(p, v.t); i {
			case 0:
				out = p.v
			default:
				out = b.Op("concat", ir.String, b.Op("concat", ir.String, out, v.v), p.v)
			}
		}
		return value{t: v.t, v: out}
	case "algopy.Account.validate":
		b.Do("assert", b.Op("==", ir.Bool, b.Op("len", ir.Uint, v.v), b.Word(ir.Uint, 32))).Message = "invalid number of bytes for account"
		return value{}
	}
	b.Fail(n, syntax.Unsupported, "%s is not supported here yet", f.Name)
	return value{}
}

// contains looks for a value in a tuple, or for a byte string in another one.
func (b *body) contains(all, item value) *ir.Value {
	yes, no := &ir.Block{}, &ir.Block{}
	switch {
	case all.t.Is("algopy.LocalMap"):
		return b.exists(b.entry(all, item.parts...))
	case all.t.Proxy():
		return b.exists(b.entry(all, item))
	case all.t.Is("algopy.FixedBytes"):
		all = b.as(all, b.Bytes)
	}
	if all.t.Tuple() {
		for _, p := range all.parts {
			if b.Comparable(item.t, p.t) { // else never equal
				next := &ir.Block{}
				b.Leave(ir.Branch, []*ir.Value{b.equal(item, p)}, yes, next)
				b.Start(next)
			}
		}
		b.Leave(ir.Jump, nil, no)
		return b.either(yes, no)
	}
	return b.Add(&ir.Instr{Op: ir.OpCall, Callee: b.search(), Args: []*ir.Value{b.Op(ir.OpView, ir.Bytes, all.v), b.Op(ir.OpView, ir.Bytes, b.as(item, all.t).v)}}, ir.Bool)[0]
}

// search is the function that looks for bytes in others. A call whose result
// nobody uses goes away, unlike a loop of the source.
func (b *body) search() *ir.Func {
	if b.within != nil {
		return b.within
	}
	n := &body{unit: b.unit, Builder: ir.NewBuilder(&ir.Func{Name: "algopy.Bytes.in", Results: []ir.Type{ir.Bool}})}
	n.At, b.within = b.At, n.Fn
	all, item := n.NewLocal("all", ir.Bytes), n.NewLocal("item", ir.Bytes)
	n.Fn.Params = []*ir.Local{all, item}
	x, y := n.Get(all), n.Get(item)
	yes, no := &ir.Block{}, &ir.Block{}
	uint := func(op string, x, y *ir.Value) *ir.Value { return n.Op(op, ir.Uint, x, y) }
	size, length := n.Op("len", ir.Uint, y), n.Op("len", ir.Uint, x)
	i := n.NewLocal("a place", ir.Uint)
	fits, head, more, next := &ir.Block{}, &ir.Block{Turns: avm.Unbounded, Loop: b.At}, &ir.Block{}, &ir.Block{}
	n.Set(i, n.Word(ir.Uint, 0))
	n.Leave(ir.Branch, []*ir.Value{n.Op("<=", ir.Bool, size, length)}, fits, no)
	n.Start(fits)
	n.Leave(ir.Jump, nil, head)
	n.Start(head)
	n.Leave(ir.Branch, []*ir.Value{n.Op("==", ir.Bool, n.Op("extract3", ir.Bytes, x, n.Get(i), size), y)}, yes, more)
	n.Start(more)
	n.Leave(ir.Branch, []*ir.Value{n.Op("==", ir.Bool, n.Get(i), uint("-", length, size))}, no, next)
	n.Start(next)
	n.Set(i, uint("+", n.Get(i), n.Word(ir.Uint, 1)))
	n.Leave(ir.Jump, nil, head)
	n.Leave(ir.Return, []*ir.Value{n.either(yes, no)})
	return n.Fn
}

// part takes one or several parts of a value.
func (b *body) part(n *parser.Subscript) value {
	t := b.Types[n]
	s, cut := n.Slice.(*parser.Slice)
	h, inBox := b.bytesInBox(n.Value)
	var v value
	if inBox = inBox && (!cut || !h.t.Is("algopy.String")); !inBox {
		v = b.value(n.Value)
	}
	place := func(e parser.Expr, other int) int {
		if k, ok := b.Consts[e]; ok && e != nil {
			return int(max(min(k.Int.Int64(), 1<<30), -1<<30))
		}
		return other
	}
	if v.t.Tuple() {
		if cut {
			from, to := check.Cut(place(s.Lower, 0), place(s.Upper, len(v.parts)), len(v.parts))
			return value{t: t, parts: v.parts[from:to]}
		}
		i := place(n.Slice, 0)
		if i < 0 {
			i += len(v.parts)
		}
		return v.parts[i]
	}
	var size *ir.Value
	switch k, constant := b.Consts[n.Slice]; {
	case !inBox:
		size = b.extent(v)
	case cut || constant && k.Known() && k.Int.Sign() < 0:
		size = b.inBox(h)
	}
	// at gives a place, counted from the end if it is a negative constant.
	at := func(e parser.Expr, clamp bool) *ir.Value {
		k, constant := b.Consts[e]
		if constant && k.Known() && k.Int.Sign() < 0 {
			k = check.Const{Type: k.Type, Int: k.Int.Neg(k.Int)}
			x := b.literal(k, b.Word64).v
			if !clamp {
				return b.Op("-", ir.Uint, size, x)
			}
			yes, no := &ir.Block{}, &ir.Block{}
			b.Leave(ir.Branch, []*ir.Value{b.Op("<", ir.Bool, x, size)}, yes, no)
			return b.choose(b.Word64, yes, no, func() value { return value{t: b.Word64, v: b.Op("-", ir.Uint, size, x)} },
				func() value { return value{t: b.Word64, v: b.Word(ir.Uint, 0)} }).v
		}
		x := b.word(e, b.Word64)
		if !clamp {
			return x
		}
		return b.Op("select", ir.Uint, size, x, b.Op("<", ir.Bool, x, size))
	}
	if !cut && inBox {
		return value{t: t, v: b.Op("box_extract", ir.Bytes, h.key, at(n.Slice, false), b.Word(ir.Uint, 1))}
	}
	if !cut {
		return value{t: t, v: b.Op("extract3", ir.Bytes, v.v, at(n.Slice, false), b.Word(ir.Uint, 1))}
	}
	from, to := b.Word(ir.Uint, 0), size
	if s.Lower != nil {
		from = at(s.Lower, true)
	}
	if s.Upper != nil {
		if to = at(s.Upper, true); s.Lower != nil {
			to = b.Op("select", ir.Uint, from, to, b.Op("<", ir.Bool, from, to))
		}
	}
	if inBox {
		return value{t: t, v: b.Op("box_extract", ir.Bytes, h.key, from, b.Op("-", ir.Uint, to, from))}
	}
	return value{t: t, v: b.Op("substring3", ir.Bytes, v.v, from, to)}
}

func prefix(s string) string {
	return string(binary.BigEndian.AppendUint16(nil, uint16(len(s)))) + s
}

// sized puts the length in front of a string.
func (b *body) sized(v *ir.Value) *ir.Value {
	size := b.Imm("extract", ir.Bytes, []string{"6", "2"}, b.Op("itob", ir.Bytes, b.Op("len", ir.Uint, v)))
	return b.Op("concat", ir.Bytes, size, v)
}

// selector is the start of the hash of a method signature.
func selector(signature string) string {
	hash := sha512.Sum512_256([]byte(signature))
	return string(hash[:4])
}

// numeral makes a number of arc4.
func (b *body) numeral(t check.Type, e parser.Expr) *ir.Value {
	if _, constant := b.Consts[e]; constant {
		return b.word(e, t)
	}
	return b.count(b.value(e).v, t)
}

// whole makes a constant number of arc4.
func (b *body) whole(k check.Const, t check.Type, e any) *ir.Value {
	to := b.kind(t, e)
	size, _ := b.codec.Size(to)
	if k.Int.Sign() < 0 || uint64(k.Int.BitLen()) > 8*size {
		b.Fail(e, "E_TYPE", "%s does not fit %s", k.Int, b.named(t))
	}
	return b.Text(to, string(k.Int.FillBytes(make([]byte, size))))
}

// count makes a number of arc4 of one of the AVM.
func (b *body) count(v *ir.Value, t check.Type) *ir.Value {
	to := b.kind(t, b.At)
	size, _ := b.codec.Size(to)
	switch {
	case v.Type.Kind() == avm.Bytes:
		return b.wide(v, size, to)
	case size > 8:
		return b.Op("b|", to, b.Op("itob", ir.Bytes, v), b.Op("bzero", ir.Bytes, b.Word(ir.Uint, size)))
	case size == 8:
		return b.Op("itob", to, v)
	}
	b.fits(b.Op("<=", ir.Bool, b.Op("bitlen", ir.Uint, v), b.Word(ir.Uint, 8*size)))
	return b.Imm("extract", to, []string{strconv.Itoa(int(8 - size)), strconv.Itoa(int(size))}, b.Op("itob", ir.Bytes, v))
}

var decimal = regexp.MustCompile(`^([0-9]+)(?:\.([0-9]*))?(?:[eE]([+-]?[0-9]{1,3}))?$`)

// decimal reads the text of a number with a fixed point.
func bytesOf(size uint64) string { return fmt.Sprintf("expected bytes to be length %d", size) }

// long checks a length.
func (b *body) long(v *ir.Value, size uint64, message string) {
	b.Do("assert", b.Op("==", ir.Bool, b.Op("len", ir.Uint, v), b.Word(ir.Uint, size))).Message = message
}

// texts makes a value of one constant text or of several that a test chooses.
func (b *body) texts(k check.Const, t check.Type, data func(string) string) value {
	if !k.Known() {
		yes, no := &ir.Block{}, &ir.Block{}
		b.cond(k.If, yes, no)
		return b.choose(t, yes, no, func() value { return b.texts(*k.Yes, t, data) }, func() value { return b.texts(*k.No, t, data) })
	}
	return value{t: t, v: b.Text(b.kind(t, b.At), data(k.Text))}
}

func (b *body) decimal(e any, text string, t check.Type) string {
	size, places := t.Args[0].Size/8, int(t.Args[1].Size)
	m := decimal.FindStringSubmatch(text)
	if m == nil {
		b.Fail(e, "E_TYPE", "%q is no decimal number", text)
	}
	shift := places - len(m[2])
	if m[3] != "" {
		x, _ := strconv.Atoi(m[3])
		shift += x
	}
	n, ok := new(big.Int).SetString(m[1]+m[2]+strings.Repeat("0", max(shift, 0)), 10)
	if !ok || shift < 0 || uint64(n.BitLen()) > 8*size {
		b.Fail(e, "E_TYPE", "%q does not fit %s", text, b.named(t))
	}
	return string(n.FillBytes(make([]byte, size)))
}

// zero is the encoding of the smallest value of a type. A long one takes less
// code as an operation than as a constant.
func (b *body) zero(t ir.Type) *ir.Value {
	if size, fixed := b.codec.Size(t); fixed && size > 32 {
		return b.Op("bzero", t, b.Word(ir.Uint, size))
	}
	return b.Text(t, b.codec.Zero(t))
}
