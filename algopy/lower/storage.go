package lower

import (
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// slot is one key of the storage.
type slot struct {
	scope        string // global, local or box
	t            check.Type
	key, account *ir.Value
	name         string // for the message where it does not exist
}

// scopes gives the scope behind each class of the storage.
var scopes = map[byte]string{'G': "global", 'L': "local", 'B': "box"}

// kept reports whether e stands for one value in the storage.
func (b *body) kept(e parser.Expr) bool {
	switch n := e.(type) {
	case *parser.Attribute:
		s := b.field(n)
		return s != nil && !s.Proxy || n.Attr == "value" && b.Types[n.Value].Proxy()
	case *parser.Subscript:
		return b.Types[n.Value].Proxy()
	}
	return false
}

// slot finds the key behind an expression for that kept is true.
func (b *body) slot(e parser.Expr) slot {
	if s := b.field(e); s != nil {
		return slot{scope: "global", t: s.Type, key: b.Text(ir.Bytes, s.Key), name: "self." + s.Name}
	}
	if n, ok := e.(*parser.Subscript); ok {
		p := b.value(n.Value)
		if p.t.Is("algopy.LocalMap") {
			at := b.value(n.Slice)
			return b.entry(p, at.parts[0], at.parts[1])
		}
		return b.entry(p, b.value(n.Slice))
	}
	return b.entry(b.value(e.(*parser.Attribute).Value))
}

// entry finds the key of a proxy with the account and the key of a map that it
// needs.
func (b *body) entry(p value, at ...value) slot {
	class := strings.TrimPrefix(p.t.Class.Name, "algopy.")
	s := slot{scope: scopes[class[0]], key: p.v, name: p.name}
	if len(p.t.Args) > 0 {
		s.t = p.t.Args[len(p.t.Args)-1]
	} else {
		s.t = b.Bytes
	}
	if s.name == "" {
		s.name = class
	}
	if s.scope == "local" && len(at) > 0 {
		if s.account = at[0].v; at[0].k != nil {
			s.account = b.as(at[0], b.Word64).v
		}
		at = at[1:]
	}
	if strings.HasSuffix(class, "Map") {
		s.key = b.join(p.v, b.stored(b.as(at[0], p.t.Args[0]), true))
		s.name += " entry"
	}
	return s
}

func (b *body) join(x, y *ir.Value) *ir.Value { return b.Op("concat", ir.Bytes, x, y) }

// stored gives a value the form that it has in the storage. Only the state can
// hold words.
func (b *body) stored(v value, raw bool) *ir.Value {
	switch {
	case v.t.Tuple():
		return b.pack(v)
	case v.v.Type.Kind() == avm.Word && raw:
		return b.Op("itob", ir.Bytes, v.v)
	case v.v.Type.Kind() == avm.Word:
		return v.v
	}
	return b.Op(ir.OpView, ir.Bytes, v.v)
}

func (b *body) put(s slot, v value) {
	x := b.stored(v, s.scope == "box")
	switch s.scope {
	case "global":
		b.Do("app_global_put", s.key, x)
	case "local":
		b.Do("app_local_put", s.account, s.key, x)
	default:
		if !s.t.Fixed() { // the size can change
			b.Op("box_del", ir.Bool, s.key)
		}
		b.Do("box_put", s.key, x)
	}
}

func (b *body) del(s slot) {
	switch s.scope {
	case "global":
		b.Do("app_global_del", s.key)
	case "local":
		b.Do("app_local_del", s.account, s.key)
	default:
		b.Op("box_del", ir.Bool, s.key)
	}
}

// find reads a key and whether it exists.
func (b *body) find(s slot) (raw, exists *ir.Value) {
	in := &ir.Instr{Op: "box_get", Args: []*ir.Value{s.key}}
	cell := ir.Bytes
	switch s.scope {
	case "global":
		in, cell = &ir.Instr{Op: "app_global_get_ex", Args: []*ir.Value{b.Word(ir.Uint, 0), s.key}}, ir.Cell
	case "local":
		in, cell = &ir.Instr{Op: "app_local_get_ex", Args: []*ir.Value{s.account, b.Word(ir.Uint, 0), s.key}}, ir.Cell
	}
	r := b.Add(in, cell, ir.Bool)
	return r[0], r[1]
}

// exists asks only whether there is a value.
func (b *body) exists(s slot) *ir.Value {
	if s.scope == "box" {
		return b.Add(&ir.Instr{Op: "box_len", Args: []*ir.Value{s.key}}, ir.Uint, ir.Bool)[1]
	}
	_, exists := b.find(s)
	return exists
}

// typed gives what find read its type. Like PuyaPy it does not check the kind
// of a value in the state.
func (b *body) typed(s slot, raw *ir.Value) value {
	if s.t.Tuple() {
		if raw.Type == ir.Cell {
			raw = b.Op(ir.OpTrust, ir.Bytes, raw)
		}
		return b.unpack(s.t, raw)
	}
	kind := b.kind(s.t, b.At)
	switch {
	case raw.Type == ir.Cell:
		raw = b.Op(ir.OpTrust, kind, raw)
	case kind.Kind() == avm.Word:
		raw = b.Op("btoi", kind, raw)
	case kind != raw.Type:
		raw = b.Op(ir.OpView, kind, raw)
	}
	return value{t: s.t, v: raw}
}

func (b *body) missing(s slot) string {
	if s.scope == "local" {
		return "check " + s.name + " exists for account"
	}
	return "check " + s.name + " exists"
}

func (b *body) load(s slot) value {
	if s.scope == "box" && s.t.Fixed() && !b.small(s.t) {
		b.Fail(b.At, syntax.Unsupported, "%s has %d bytes, but a value outside of a box has at most 4096: read and change its parts in the box", s.name, b.length(s.t))
	}
	raw, exists := b.find(s)
	check := b.Do("assert", exists)
	check.Message = b.missing(s)
	if s.scope == "box" { // PuyaPy checks this only for a value that is used
		b.found[check] = raw
	}
	return b.typed(s, raw)
}

// other reads a value or takes another one if there is none.
func (b *body) other(s slot, instead value) value {
	raw, exists := b.find(s)
	if !s.t.Tuple() {
		v := b.typed(s, raw)
		v.v = b.Op("select", v.v.Type, b.as(instead, s.t).v, v.v, exists)
		return v
	}
	yes, no := &ir.Block{}, &ir.Block{}
	b.Leave(ir.Branch, []*ir.Value{exists}, yes, no)
	return b.choose(s.t, yes, no, func() value { return b.typed(s, raw) }, func() value { return instead })
}

// maybe reads a value and whether it exists. The parts of a tuple that does
// not exist have the wrong kind, so that the first operation on one fails.
func (b *body) maybe(s slot, t check.Type) value {
	raw, exists := b.find(s)
	found := value{t: t.Args[1], v: exists}
	if !s.t.Tuple() {
		return value{t: t, parts: []value{b.typed(s, raw), found}}
	}
	yes, no := &ir.Block{}, &ir.Block{}
	b.Leave(ir.Branch, []*ir.Value{exists}, yes, no)
	v := b.choose(s.t, yes, no, func() value { return b.typed(s, raw) }, func() value {
		var wrong []*ir.Value
		for _, k := range b.kinds(s.t, b.At) {
			x := b.Word(ir.Uint, 0)
			if k.Kind() == avm.Word {
				x = b.Text(ir.Bytes, "")
			}
			cell := b.Add(&ir.Instr{Op: "select", Args: []*ir.Value{x, x, b.Word(ir.Uint, 0)}}, ir.Cell)
			wrong = append(wrong, b.Op(ir.OpTrust, k, cell[0]))
		}
		return b.shape(s.t, &wrong)
	})
	return value{t: t, parts: []value{v, found}}
}

// size reads the length of a box.
func (b *body) size(s slot) *ir.Value {
	r := b.Add(&ir.Instr{Op: "box_len", Args: []*ir.Value{s.key}}, ir.Uint, ir.Bool)
	b.Do("assert", r[1]).Message = b.missing(s)
	return r[0]
}

// bytesInBox finds the box of a value of type Bytes or FixedBytes, or of the
// bytes of a String. It can be longer than a value outside of a box.
func (b *body) bytesInBox(e parser.Expr) (slot, bool) {
	if n, ok := e.(*parser.Attribute); ok && n.Attr == "bytes" && b.Types[n.Value].Is("algopy.String") {
		e = n.Value
	}
	if t := b.Types[e]; !b.kept(e) || !t.Is("algopy.Bytes") && !t.Is("algopy.FixedBytes") && !t.Is("algopy.String") {
		return slot{}, false
	}
	var class check.Type
	switch n := e.(type) {
	case *parser.Attribute:
		class = b.Types[n.Value]
	case *parser.Subscript:
		class = b.Types[n.Value]
	}
	if !class.Is("algopy.Box") && !class.Is("algopy.BoxMap") {
		return slot{}, false
	}
	return b.slot(e), true
}

// extent is the length of Bytes. That of FixedBytes is the one of the type, also
// if from_bytes put another number of bytes into the value.
func (b *body) extent(v value) *ir.Value {
	if v.t.Is("algopy.FixedBytes") {
		return b.Word(ir.Uint, v.t.Args[0].Size)
	}
	return b.Op("len", ir.Uint, v.v)
}

// inBox is the length of such a value.
func (b *body) inBox(s slot) *ir.Value {
	if s.t.Is("algopy.FixedBytes") {
		return b.Word(ir.Uint, s.t.Args[0].Size)
	}
	return b.size(s)
}

// storage uses a member of a class of the storage.
func (b *body) storage(n parser.Expr, f *check.Func, p value, args []parser.Expr) value {
	single := func(v *ir.Value) value { return value{t: f.Result, v: v} }
	name := f.Name[strings.LastIndexByte(f.Name, '.')+1:]
	if f.Code != "" {
		in := []*ir.Value{p.v}
		for i, x := range args {
			in = append(in, b.word(x, f.Params[i].Type))
		}
		return b.run(f, in)
	}
	var at []value
	var instead value
	for i, x := range args {
		switch q := f.Params[i]; q.Name {
		case "account":
			at = append(at, b.value(x))
		case "key":
			at = append(at, b.want(x, p.t.Args[0]))
		case "default":
			t := b.Bytes
			if len(p.t.Args) > 0 {
				t = p.t.Args[len(p.t.Args)-1]
			}
			instead = b.want(x, t)
		}
	}
	switch name {
	case "state", "box":
		s := value{t: b.Types[n], v: b.join(p.v, b.stored(at[0], true))}
		return s
	case "create":
		s := b.entry(p)
		size := (*ir.Value)(nil)
		if args[0] != nil {
			size = b.word(args[0], b.Word64)
		} else if !s.t.Fixed() {
			b.Fail(n, "E_TYPE", "a box with %s needs a size", s.t)
		} else {
			size = b.Word(ir.Uint, b.length(s.t))
		}
		return single(b.Op("box_create", ir.Bool, s.key, size))
	}
	s := b.entry(p, at...)
	switch name {
	case "value":
		return b.load(s)
	case "get":
		return b.other(s, instead)
	case "maybe":
		return b.maybe(s, b.Types[n])
	case "length":
		return single(b.size(s))
	}
	b.Fail(n, syntax.Unsupported, "%s is not supported here yet", f.Name)
	return value{}
}

// length is the number of bytes of a value of fixed size in a box.
func (b *body) length(t check.Type) uint64 {
	if !t.Tuple() && b.kind(t, b.At).Kind() == avm.Word {
		return 8
	}
	if t.Is("algopy.arc4.Bool") {
		return 1
	}
	n, _ := b.codec.Size(b.wire(t, b.At))
	return n
}
