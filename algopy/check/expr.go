package check

import (
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// expr finds the type of a value.
func (c *checker) expr(e parser.Expr) Type {
	t := c.small(e, c.typed(e))
	c.Types[e] = t
	return t
}

// test checks a value that is only asked whether it is true. The parts of an
// "and" or an "or" can then have different types.
func (c *checker) test(e parser.Expr) {
	if n, ok := e.(*parser.BoolOp); ok {
		for _, x := range n.Values {
			c.test(x)
		}
		c.Types[e] = c.builtin("bool")
		for _, x := range n.Values {
			k, constant := c.Consts[x]
			if !constant || !k.Known() {
				return
			}
			if on := k.True(); on == (n.Op == "Or") { // decides alone
				c.Consts[e] = truth(c.Types[e], on)
				return
			}
		}
		c.Consts[e] = truth(c.Types[e], n.Op == "And")
		return
	}
	c.truth(e, c.expr(e))
}

// truth finds what decides whether a value of type t is true.
func (c *checker) truth(e parser.Expr, t Type) {
	if _, constant := c.Consts[e]; constant || t.Tuple() {
		return
	}
	if t.Class.find("__bool__") == nil {
		c.Fail(e, "E_TYPE", "%s is neither true nor false", t)
	}
}

func (c *checker) typed(e parser.Expr) Type {
	switch n := e.(type) {
	case *parser.Constant:
		return c.literal(n)
	case *parser.JoinedStr:
		return c.format(n)
	case *parser.Name:
		if t, ok := c.vars[n.Id]; ok {
			return t
		}
		switch v := c.entity(n).(type) {
		case *Const:
			return c.constant(e, *v)
		case *Class, *Type:
			return c.typeOf(e)
		case nil:
			c.Fail(e, "E_NAME", "%s is not defined", n.Id)
		}
		c.Fail(e, "E_TYPE", "%s is no value", n.Id)
	case *parser.Attribute:
		return c.attribute(n)
	case *parser.Subscript:
		return c.subscript(n)
	case *parser.Call:
		return c.call(n)
	case *parser.BinOp:
		return c.binary(n, n.Op, n.Left, n.Right)
	case *parser.UnaryOp:
		return c.unary(n)
	case *parser.BoolOp:
		return c.decide(n)
	case *parser.IfExp:
		return c.either(n)
	case *parser.Compare:
		c.share(append([]parser.Expr{n.Left}, n.Comparators...)...)
		c.expr(n.Left)
		left := n.Left
		for i, right := range n.Comparators {
			c.expr(right)
			if k, constant := c.compare(n, i, left, right); constant && len(n.Ops) == 1 {
				return c.constant(e, k)
			} else if constant {
				c.Fixed[Op{n, i}] = k
			}
			left = right
		}
		if c.fn == nil && len(n.Ops) > 1 {
			c.Fail(e, "E_TYPE", "a module cannot chain comparisons")
		}
		return c.builtin("bool")
	case *parser.Tuple:
		t, direct := c.builtin("tuple"), c.direct == e
		for _, x := range n.Elts {
			if c.direct = nil; direct {
				c.direct = x
			}
			if _, star := x.(*parser.Starred); star {
				c.Fail(x, "E_TYPE", "a tuple cannot be made with a star")
			}
			part := c.expr(x)
			if !c.shared[n] {
				c.put(n, x, "put into a tuple")
			}
			if k, constant := c.Consts[x]; constant && !k.Known() && !part.Is("builtins.bool") && !direct {
				c.Fail(x, syntax.Unsupported, "a choice between constants in a tuple is not supported")
			} else if !constant && !c.runs(part) && !part.Tuple() && !part.Flows() {
				c.Fail(x, "E_TYPE", "a tuple cannot hold %s", part)
			}
			t.Args = append(t.Args, part)
		}
		return t
	case *parser.NamedExpr:
		to := n.Target.(*parser.Name)
		c.asserts = false // what it keeps
		c.assign(to, c.stored(n.Value, []parser.Expr{to}), n.Value)
		c.whole(n.Value)
		if t := c.vars[to.Id]; t.Flows() {
			c.Fail(n, syntax.Unsupported, "an inner transaction needs an assignment of its own")
		}
		return c.vars[to.Id]
	case *parser.List, *parser.Dict, *parser.Set:
		c.Fail(e, "E_TYPE", "lists, dictionaries and sets of Python are not possible here")
	case *parser.Lambda, *parser.GeneratorExp, *parser.ListComp, *parser.SetComp, *parser.DictComp:
		c.Fail(e, "E_TYPE", "a program cannot hold a function, a generator or a comprehension")
	}
	c.Fail(e, syntax.Unsupported, "this expression is not supported yet")
	return Type{}
}

// typeOf is the type of an expression that names a type.
func (c *checker) typeOf(e parser.Expr) Type {
	return Type{Class: c.builtin("type").Class, Args: []Type{c.annotation(e, nil)}}
}

func (c *checker) attribute(n *parser.Attribute) Type {
	switch v := c.entity(n).(type) {
	case *Class, *Type:
		return c.typeOf(n)
	case *Const:
		return c.constant(n, *v)
	}
	if k, ok := c.entity(n.Value).(*Class); ok { // Txn.sender, OnCompleteAction.NoOp
		f := c.member(n, Type{Class: k})[0]
		if !f.Property || f.Self {
			c.Fail(n, "E_TYPE", "%s must be called", n.Attr)
		}
		c.Calls[Op{n, 0}] = f
		return f.Result
	}
	t := c.expr(n.Value)
	if _, constant := c.Consts[n.Value]; constant {
		c.Fail(n, "E_TYPE", "a constant %s has no member %s here", t, n.Attr)
	}
	if t.Class != nil && t.Class.Contract != nil {
		s := t.Class.field(n.Attr)
		if s == nil && t.Class.find(n.Attr) == nil {
			s = c.later(t.Class, n.Attr)
		}
		if s != nil {
			c.Fields[n] = s
			return s.Full
		}
	}
	if t.Class != nil {
		for _, f := range t.Class.Fields {
			if f.Name == n.Attr {
				return f.Type
			}
		}
	}
	f := c.member(n, t)[0]
	if !f.Property {
		c.Fail(n, "E_TYPE", "%s must be called", n.Attr)
	}
	c.Calls[Op{n, 0}] = f
	c.read(n.Value, t, n.Attr)
	if f.Name == "algopy.arc4.Tuple.native" {
		return Type{Class: c.builtin("tuple").Class, Args: t.Args}
	}
	return f.Result.with(t.up(f.Class).arguments())
}

func (c *checker) subscript(n *parser.Subscript) Type {
	switch c.entity(n.Value).(type) {
	case *Class, *Type:
		return c.typeOf(n)
	}
	t := c.expr(n.Value)
	s, cut := n.Slice.(*parser.Slice)
	if k, constant := c.Consts[n.Value]; constant {
		if c.fn == nil {
			c.Fail(n, "E_TYPE", "a module cannot take a part of a constant")
		}
		return c.slice(n, k)
	}
	if t.Proxy() {
		return c.entry(n, t)
	}
	if of, size, array := t.Array(); array && !cut {
		if got := c.expr(n.Slice); !(Type{Args: []Type{c.Word64, c.builtin("int")}}).accepts(got, nil) {
			c.Fail(n.Slice, "E_TYPE", "want UInt64 or int, got %s", got)
		}
		if k, constant := c.Consts[n.Slice]; constant && k.Known() && (!k.Int.IsInt64() || t.Sized() && (k.Int.Int64() < -int64(size) || k.Int.Int64() >= int64(size))) {
			c.Fail(n.Slice, "E_TYPE", "the index is out of range")
		}
		return of
	}
	if t.Is("algopy.Bytes") || t.Is("algopy.FixedBytes") {
		places := []parser.Expr{n.Slice}
		if cut {
			if places = []parser.Expr{s.Lower, s.Upper}; s.Step != nil {
				c.Fail(s.Step, "E_TYPE", "a slice cannot have a step")
			}
		}
		number := Type{Args: []Type{c.Word64, c.builtin("int")}}
		for _, e := range places {
			if e != nil && !number.accepts(c.expr(e), nil) {
				c.Fail(e, "E_TYPE", "want UInt64 or int, got %s", c.Types[e])
			}
		}
		return c.Bytes
	}
	if !t.Tuple() && !t.Is("algopy.arc4.Tuple") {
		c.Fail(n, "E_TYPE", "%s has no parts that an index can take", t)
	}
	size := len(t.Parts())
	if !cut {
		i := c.index(n.Slice, 0)
		if i < 0 {
			i += size
		}
		if i < 0 || i >= size {
			c.Fail(n, "E_TYPE", "the index is out of range")
		}
		if t.Parts()[i].Python() {
			c.Fail(n, "E_TYPE", "a Python %s cannot be used here", t.Parts()[i])
		}
		return t.Parts()[i]
	}
	if s.Step != nil {
		c.Fail(s.Step, "E_TYPE", "a slice cannot have a step")
	}
	if !t.Tuple() {
		c.Fail(n, "E_TYPE", "%s cannot be sliced, use .native", t)
	}
	from, to := Cut(c.index(s.Lower, 0), c.index(s.Upper, size), size)
	if from >= to {
		c.Fail(n, "E_TYPE", "the slice is empty")
	}
	return Type{Class: c.builtin("tuple").Class, Args: t.Parts()[from:to]}
}

// entry checks the access to one entry of a map, or to the value of an account.
func (c *checker) entry(n *parser.Subscript, t Type) Type {
	want := t.Class.find("__contains__")
	if want == nil {
		c.Fail(n, "E_TYPE", "%s has no entries, use .value", t)
	}
	if to := want[0].Params[0].Type.with(t.arguments()); !to.accepts(c.expr(n.Slice), map[string]Type{}) {
		c.Fail(n.Slice, "E_TYPE", "want %s, got %s", to, c.Types[n.Slice])
	}
	return t.Args[len(t.Args)-1]
}

// Cut gives the range of a slice within size parts.
func Cut(from, to, size int) (int, int) {
	bound := func(i int) int {
		if i < 0 {
			i += size
		}
		return min(max(i, 0), size)
	}
	return bound(from), bound(to)
}

// index reads a place in a tuple.
func (c *checker) index(e parser.Expr, other int) int {
	if e == nil {
		return other
	}
	c.expr(e)
	k, ok := c.Consts[e]
	if !ok || !k.Known() || k.Int == nil || !k.Int.IsInt64() {
		c.Fail(e, "E_TYPE", "the place in a tuple must be a constant int")
	}
	return int(max(min(k.Int.Int64(), 1<<30), -1<<30))
}

// member finds the functions behind a value and a name.
func (c *checker) member(n *parser.Attribute, t Type) []*Func {
	if f := t.Class.find(n.Attr); f != nil {
		return f
	}
	if t.Class != nil && strings.HasPrefix(t.Class.Name, "algopy.") {
		c.Fail(n, syntax.Unsupported, "%s.%s is not supported yet", t, n.Attr)
	}
	c.Fail(n, "E_NAME", "%s has no member %s", t, n.Attr)
	return nil
}

func (c *checker) call(n *parser.Call) Type {
	switch f := c.entity(n.Func).(type) {
	case *Class:
		return c.construct(n, Type{Class: f})
	case *Type:
		return c.construct(n, *f)
	case []*Func:
		if len(f) > 0 && f[0].Signature != nil {
			c.Fail(n, "E_TYPE", "a signature program cannot be called")
		}
		if len(f) == 0 || !f[0].User && (f[0].Name == "algopy.subroutine" || f[0].Name == "algopy.logicsig" || strings.HasSuffix(f[0].Name, "method")) {
			c.Fail(n, "E_TYPE", "this cannot be called here")
		}
		return c.function(n, f)
	case nil:
		switch a := n.Func.(type) {
		case *parser.Subscript: // tuple[UInt64, Bytes](...)
			if f, ok := c.entity(a.Value).([]*Func); ok && len(f) == 1 && !f[0].User && strings.HasSuffix(f[0].Name, ".abi_call") {
				t := c.annotation(a.Slice, nil)
				return c.remote(n, f[0], &t)
			}
			if _, ok := c.entity(a.Value).(*Class); ok {
				t := c.annotation(a, nil)
				if t.Is("algopy.TemplateVar") {
					return c.template(n, t)
				}
				if got := c.construct(n, t); !t.accepts(got, nil) {
					c.Fail(n, "E_TYPE", "want %s, got %s", t, got)
				}
				return t
			}
		case *parser.Attribute:
			if f := c.inherited(n, a); f != nil {
				return f.Result
			}
			if t := c.static(a.Value); t.Class != nil { // Bytes.from_hex("ff")
				f := c.member(a, t)
				if f[0].Property || f[0].Self {
					c.Fail(n, "E_TYPE", "%s cannot be called without a value", a.Attr)
				}
				if t.Is("algopy.FixedBytes") && len(t.Args) == 0 { // the constant tells the size
					t = c.sized(n, a.Attr, t)
				}
				known := t.up(f[0].Class).arguments()
				known["Self"] = t
				return c.choose(n, f, known).Result.with(known)
			}
			t := c.expr(a.Value)
			if k, constant := c.Consts[a.Value]; constant {
				return c.known(n, a, k)
			}
			if (t.Tuple() && t.Class.Record || t.Class.Struct && !t.Mutable()) && a.Attr == "_replace" && len(n.Args) == 0 {
				var some []Param
				for _, p := range t.Class.Fields {
					given := slices.ContainsFunc(n.Keywords, func(k *parser.Keyword) bool { return k.Arg == p.Name })
					if p.Type.Mutable() && !given && c.refers(a.Value) {
						c.Fail(n, "E_TYPE", "the field %s can change and needs a copy as an argument", p.Name)
					}
					p.Optional = true
					some = append(some, p)
				}
				c.choose(n, []*Func{{Name: "_replace", Params: some}}, map[string]Type{})
				return t
			}
			f := c.member(a, t)
			if f[0].Property || strings.HasPrefix(a.Attr, "__") {
				c.Fail(n, "E_TYPE", "%s cannot be called", a.Attr)
			}
			known := map[string]Type{}
			if f[0].User {
				c.share(n.Args...)
			} else {
				known = t.up(f[0].Class).arguments()
				known["Self"] = t
			}
			got := c.choose(n, f, known).Result.with(known)
			c.edited(n, a, t, f[0].Code)
			if f[0].Name == "algopy.String.join" {
				if t, ok := n.Args[0].(*parser.Tuple); ok && len(t.Elts) > 0 && c.meets(a.Value, t.Elts[0]) {
					c.Fail(a.Value, "E_TYPE", "the separator runs after the first text, give it a name first")
				}
			}
			if c.read(a.Value, t, a.Attr); t.Set() {
				c.changes(n, a, t)
			}
			if f[0].User {
				c.pass(f[0], c.Args[n])
			}
			return got
		}
		c.expr(n.Func) // for an unknown name
	}
	c.Fail(n, "E_TYPE", "this cannot be called")
	return Type{}
}

// sized gives FixedBytes the length of the constant that it is made of.
func (c *checker) sized(n *parser.Call, name string, t Type) Type {
	if len(n.Args) == 1 && len(n.Keywords) == 0 {
		c.expr(n.Args[0])
		e := n.Args[0]
		if inner, ok := e.(*parser.Call); ok && name == "from_bytes" && c.Calls[Op{e, 0}] != nil {
			if from, bytes := strings.CutPrefix(c.Calls[Op{e, 0}].Name, "algopy.Bytes."); bytes && len(inner.Args) == 1 {
				if e = inner.Args[0]; from != "__init__" {
					name = from // Bytes.from_hex("ff")
				}
			}
		}
		if k, constant := c.Consts[e]; constant && k.Known() && k.Int == nil {
			text, err := k.Text, error(nil)
			if name != "from_bytes" {
				text, err = Decode(name, text)
			}
			if err == nil {
				t.Args = []Type{{Class: c.library["typing"].names["Literal"].(*Class), Size: uint64(len(text))}}
				return c.valid(n, t)
			}
		}
	}
	c.Fail(n, "E_TYPE", "FixedBytes needs its size in brackets here")
	return Type{}
}

// Decode reads the constant of from_hex, from_base32 and from_base64. Python
// wants the padding of base32 and no line breaks, which the decoders of Go skip.
func Decode(name, text string) (string, error) {
	var out []byte
	var err error
	switch {
	case strings.ContainsAny(text, "\r\n"):
		err = errors.New("the text has a line break")
	case name == "from_hex":
		out, err = hex.DecodeString(text)
	case name == "from_base32":
		out, err = base32.StdEncoding.DecodeString(text)
	default:
		out, err = base64.StdEncoding.DecodeString(text)
	}
	return string(out), err
}

// static gives the type whose member an expression can name, or nothing.
func (c *checker) static(e parser.Expr) Type {
	switch n := e.(type) {
	case *parser.Subscript:
		if _, ok := c.entity(n.Value).(*Class); ok {
			return c.annotation(n, nil)
		}
	default:
		switch v := c.entity(e).(type) {
		case *Class:
			return Type{Class: v}
		case *Type:
			return *v
		}
	}
	return Type{}
}

// edited checks a call that puts a value into an array or takes one out.
func (c *checker) edited(n *parser.Call, on *parser.Attribute, t Type, code string) {
	switch code {
	case "append", "extend", "pop":
		c.changed(on.Value)
	}
	of, _, array := t.Array()
	for _, a := range n.Args {
		if array && (code != "extend" || of.Mutable()) {
			c.copied(a, "put into an array")
		}
	}
	if t.Proxy() || t.Tuple() {
		for _, k := range n.Keywords {
			c.copied(k.Value, "used in another place")
		}
	}
}

// construct makes a value of a class. Its type arguments can be unknown.
func (c *checker) construct(n *parser.Call, of Type) Type {
	f := of.Class
	switch f.Name {
	case "algopy.arc4.Tuple":
		if len(n.Args) != 1 || len(n.Keywords) > 0 || !c.expr(n.Args[0]).Tuple() {
			c.Fail(n, "E_TYPE", "want one tuple")
		}
		t := Type{Class: f, Args: c.Types[n.Args[0]].Parts()}
		if len(of.Args) > 0 && !t.equal(of) {
			c.Fail(n, "E_TYPE", "want %s, got %s", of, t)
		}
		return c.valid(n, t)
	case "algopy.arc4.StaticArray", "algopy.arc4.DynamicArray":
		known := of.arguments()
		for _, a := range n.Args {
			if got := c.expr(a); !(Type{Param: "T"}).accepts(got, known) {
				c.Fail(a, "E_TYPE", "want %s, got %s", known["T"], got)
			}
			c.put(n, a, "put into an array")
		}
		size := Type{Class: c.library["typing"].names["Literal"].(*Class), Size: uint64(len(n.Args))}
		if known["T"].Class == nil || len(n.Keywords) > 0 || len(of.Args) == 2 && !of.Args[1].equal(size) {
			c.Fail(n, "E_TYPE", "the elements do not make a %s", of)
		}
		c.Calls[Op{n, 0}], c.Args[n] = f.Members["__init__"][0], n.Args
		t := Type{Class: f, Args: []Type{known["T"], size}[:len(f.Params)]}
		return c.valid(n, t)
	case "builtins.tuple":
		if len(n.Args) > 1 || len(n.Keywords) > 0 {
			c.Fail(n, "E_TYPE", "tuple takes one argument")
		}
		if len(n.Args) == 0 {
			return Type{Class: f}
		}
		t := c.expr(n.Args[0])
		if k, constant := c.Consts[n.Args[0]]; constant && k.Known() && k.Int == nil {
			out, size, part := Type{Class: f}, len(k.Text), c.builtin("int")
			if t.Is("builtins.str") {
				size, part = len([]rune(k.Text)), t
			}
			out.Args = slices.Repeat([]Type{part}, size)
			return out
		}
		if of, size, _ := t.Array(); t.Sized() && size <= 64 {
			return Type{Class: f, Args: slices.Repeat([]Type{of}, int(size))}
		}
		if t.Is("algopy.FixedBytes") && t.Args[0].Size <= 64 {
			return Type{Class: f, Args: slices.Repeat([]Type{c.Bytes}, int(t.Args[0].Size))}
		}
		if !t.Tuple() {
			c.Fail(n.Args[0], "E_TYPE", "a tuple cannot be made of %s", t)
		}
		return Type{Class: f, Args: t.Parts()}
	case "algopy.urange", "algopy.uenumerate", "builtins.reversed":
		c.Fail(n, "E_TYPE", "%s can only be the source of a for loop", strings.TrimPrefix(strings.TrimPrefix(f.Name, "algopy."), "builtins."))
	}
	c.fields(f)
	init := f.find("__init__")
	if len(init) == 0 {
		c.Fail(n, syntax.Unsupported, "%s cannot be called here", f.Name)
	}
	known := map[string]Type{}
	if f.Name == "builtins.bool" && len(n.Args) == 1 && len(n.Keywords) == 0 {
		c.test(n.Args[0]) // of any type, also of several
		c.Calls[Op{n, 0}], c.Args[n] = init[0], n.Args
		return Type{Class: f}
	}
	if f.Name == "algopy.FixedBytes" && len(of.Args) == 0 {
		of = c.sized(n, "from_bytes", Type{Class: f})
	}
	if len(of.Args) > 0 {
		known = of.arguments()
	}
	c.choose(n, init, known)
	if (Type{Class: f}).Set() {
		c.parameters(n)
	}
	if _, ok := known["N"]; !ok && len(n.Args) == 1 && arrays[f.Name].Fixed { // the source tells the length
		from := c.Types[n.Args[0]]
		_, size, _ := from.Array()
		if from.Tuple() {
			size = uint64(len(from.Parts()))
		}
		if from.Tuple() || from.Sized() {
			known["N"] = Type{Class: c.library["typing"].names["Literal"].(*Class), Size: size}
		}
	}
	t := Type{Class: f}
	for _, p := range f.Params {
		if known[p].Class == nil {
			c.Fail(n, "E_TYPE", "%s needs its types in brackets here", strings.TrimPrefix(f.Name, "algopy."))
		}
		t.Args = append(t.Args, known[p])
	}
	for _, a := range c.Args[n] {
		if e, _, array := t.Array(); a != nil && (!array || e.Mutable()) {
			c.put(n, a, "put into another value")
		}
	}
	return c.valid(n, t)
}

// function calls a function that is no member.
func (c *checker) function(n *parser.Call, f []*Func) Type {
	switch f[0].Name {
	case "typing.reveal_type":
		if len(n.Args) != 1 || len(n.Keywords) > 0 {
			c.Fail(n, "E_TYPE", "want one value")
		}
		c.expr(n.Args[0])
		c.Calls[Op{n, 0}] = f[0]
		return Type{} // only a statement
	case "algopy.arc4.abi_call", "algopy.itxn.abi_call", "algopy.arc4.arc4_create", "algopy.arc4.arc4_update":
		return c.remote(n, f[0], nil)
	case "algopy.arc4.arc4_signature":
		return c.selects(n, f[0])
	case "algopy.arc4.emit":
		c.emits(n, f[0])
		return Type{}
	case "algopy.compile_contract", "algopy.compile_logicsig":
		return c.compiles(n, f[0])
	case "algopy.itxn.submit_txns":
		c.Calls[Op{n, 0}] = f[0]
		return c.submission(n)
	case "algopy.log":
		for _, a := range n.Args {
			t := c.expr(a)
			if _, constant := c.Consts[a]; !constant && !t.Is("algopy.UInt64") && !t.Is("algopy.Asset") && !t.Is("algopy.Application") && !t.Is("builtins.bool") && !t.under(c.library["algopy"].names["BytesBacked"].(*Class)) &&
				!t.under(c.Word64.Class) && !strings.HasPrefix(t.Class.name(), "algopy.arc4.") {
				c.Fail(a, "E_TYPE", "log cannot write %s", t)
			}
		}
		c.choose(&parser.Call{P: n.P, Func: n.Func, Keywords: n.Keywords}, f, map[string]Type{})
		c.Calls[Op{n, 0}] = f[0]
		if len(n.Args) == 1 && len(n.Keywords) > 0 && c.acts(n.Keywords[0].Value) {
			c.Fail(n.Keywords[0].Value, "E_TYPE", "the separator does not run with a single value, give it a name first")
		}
		for i, a := range n.Args {
			if i > 0 && len(n.Keywords) > 0 && c.meets(a, n.Keywords[0].Value) {
				c.Fail(a, "E_TYPE", "the separator runs before this value, give it a name first")
			}
		}
		return Type{}
	case "algopy.logged_assert":
		if len(n.Args) > 0 {
			c.test(n.Args[0])
		}
	}
	known := map[string]Type{}
	if f[0].User {
		c.share(n.Args...)
	}
	got := c.choose(n, f, known).Result.with(known)
	if f[0].User {
		c.pass(f[0], c.Args[n])
	}
	if f[0].Name == "algopy.arc4.decode" || f[0].Name == "algopy.zero_bytes" {
		c.element(n, got)
		if f[0].Name == "algopy.zero_bytes" && !got.fixed() {
			c.Fail(n, "E_TYPE", "a value of type %s has no fixed size", got)
		}
	}
	return got
}

func (k *Class) name() string {
	if k == nil {
		return ""
	}
	return k.Name
}

// choose finds the form of a function that takes the arguments of a call, puts
// them in the order of its parameters and learns type parameters.
func (c *checker) choose(n *parser.Call, forms []*Func, known map[string]Type) *Func {
	for _, a := range n.Args {
		if _, star := a.(*parser.Starred); star {
			c.Fail(a, "E_TYPE", "arguments cannot come from a sequence")
		}
		if _, tested := c.Types[a]; !tested {
			c.expr(a)
		}
	}
	for _, k := range n.Keywords {
		if k.Arg == "" {
			c.Fail(k, "E_TYPE", "arguments cannot come from a mapping")
		}
		c.expr(k.Value)
	}
	at, reason := any(n), ""
	for _, f := range forms {
		learned := maps.Clone(known)
		args, place, why := f.bind(n)
		for i, a := range args {
			want := f.Many
			if i < len(f.Params) {
				want = f.Params[i].Type
			}
			if a != nil && why == "" && !want.accepts(c.Types[a], learned) {
				place, why = a, "want "+want.with(known).String()+", got "+c.Types[a].String()
			}
		}
		if why == "" {
			maps.Copy(known, learned)
			c.Calls[Op{n, 0}], c.Args[n] = f, args
			return f
		}
		at, reason = place, why
	}
	if len(forms) > 1 {
		c.Fail(n, "E_TYPE", "no form of the call takes these arguments: %s", reason)
	}
	c.Fail(at, "E_TYPE", "%s", reason)
	return nil
}

// bind gives each parameter its argument. It returns a reason if that fails.
func (f *Func) bind(n *parser.Call) (args []parser.Expr, at any, reason string) {
	if f.Many.Class != nil || len(f.Many.Args) > 0 {
		if len(n.Args) == 0 || len(n.Keywords) > 0 {
			return nil, n, "want only values"
		}
		return n.Args, nil, ""
	}
	args = make([]parser.Expr, len(f.Params))
	for i, a := range n.Args {
		if i >= len(f.Params) || !f.Params[i].Position {
			return nil, a, "too many arguments"
		}
		args[i] = a
	}
	for _, k := range n.Keywords {
		i := slices.IndexFunc(f.Params, func(p Param) bool { return p.Named && p.Name == k.Arg })
		if i < 0 {
			return nil, k, "there is no parameter " + k.Arg
		}
		if args[i] != nil {
			return nil, k, k.Arg + " is given twice"
		}
		args[i] = k.Value
	}
	for i, p := range f.Params {
		if args[i] == nil && !p.Optional {
			return nil, n, "the argument " + p.Name + " is missing"
		}
	}
	return args, nil, ""
}

// operators gives the method of each operator.
var operators = map[string]string{"Add": "add", "Sub": "sub", "Mult": "mul", "FloorDiv": "floordiv", "Mod": "mod", "Pow": "pow",
	"LShift": "lshift", "RShift": "rshift", "BitAnd": "and", "BitOr": "or", "BitXor": "xor",
	"Eq": "eq", "NotEq": "ne", "Lt": "lt", "LtE": "le", "Gt": "gt", "GtE": "ge", "In": "contains", "NotIn": "contains"}

// mirrored gives the method that the right side of a comparison needs.
var mirrored = map[string]string{"eq": "eq", "ne": "ne", "lt": "gt", "le": "ge", "gt": "lt", "ge": "le"}

func (c *checker) binary(node any, op string, l, r parser.Expr) Type {
	left, right := c.expr(l), c.expr(r)
	x, isLeft := c.Consts[l]
	y, isRight := c.Consts[r]
	name := operators[op]
	if name == "" {
		c.Fail(node, "E_TYPE", "there is no operation %s, use // for a division", map[string]string{"Div": "/", "MatMult": "@"}[op])
	}
	if e, ok := node.(parser.Expr); ok && isLeft && isRight {
		k, reason := c.fold(name, x, y)
		if reason != "" {
			c.Fail(node, "E_TYPE", "%s", reason)
		}
		return c.constant(e, k)
	}
	if left.Flows() || right.Flows() {
		c.Fail(node, "E_TYPE", "an inner transaction is no operand")
	}
	if left.Tuple() || right.Tuple() {
		out := c.builtin("tuple")
		switch {
		case name == "add" && left.Tuple() && right.Tuple():
			out.Args = slices.Concat(left.Parts(), right.Parts())
			return out
		case name == "mul" && (isLeft && x.Int != nil || isRight && y.Int != nil):
			tuple, n := left, y
			if isLeft {
				tuple, n = right, x
			}
			parts := tuple.Parts()
			if !n.Known() || n.Int.Sign() > 0 && (!n.Int.IsInt64() || n.Int.Int64() > int64(maxParts/max(len(parts), 1))) {
				c.Fail(node, "E_TYPE", "a tuple cannot be repeated that often, it can have %d values", maxParts)
			}
			out.Args = slices.Repeat(parts, max(int(n.Int.Int64()), 0))
			return out
		}
	}
	f := c.Operator(name, c.plain(l, r), c.plain(r, l))
	if f == nil {
		c.Fail(node, "E_TYPE", "%s has no such operation with %s", left, right)
	}
	c.Calls[Op{node, 0}] = f
	self := left
	if !left.under(f.Class) {
		self = right
	}
	if of, _, array := self.Array(); array && of.Mutable() {
		c.copied(r, "put into an array")
	}
	return f.Result.with(self.up(f.Class).arguments())
}

// compare checks one comparison. It returns the result if Python knows it.
func (c *checker) compare(n *parser.Compare, i int, l, r parser.Expr) (Const, bool) {
	left, right := c.Types[l], c.Types[r]
	x, isLeft := c.Consts[l]
	y, isRight := c.Consts[r]
	op, name := n.Ops[i], operators[n.Ops[i]]
	negate := func(k Const) Const {
		if op == "NotIn" && k.Known() {
			return truth(k.Type, !k.True())
		}
		return k
	}
	switch {
	case name == "":
		c.Fail(n, "E_TYPE", "use == or != to compare values")
	case isLeft && isRight:
		if name == "contains" {
			x, y = y, x
		}
		k, reason := c.fold(name, x, y)
		if reason != "" || name == "contains" && !k.Known() {
			c.Fail(n, "E_TYPE", "the constants cannot be compared: %s", reason)
		}
		return negate(k), true
	case name == "contains" && right.Proxy():
		if t := right.Class.find("__contains__"); t == nil || !t[0].Params[0].Type.with(right.arguments()).accepts(left, map[string]Type{}) {
			c.Fail(n, "E_TYPE", "%s cannot be in %s", left, right)
		}
		return Const{}, false
	case name == "contains" && right.Tuple():
		if isLeft && !left.Is("builtins.bool") {
			c.Fail(l, "E_TYPE", "a Python %s cannot be used here", left)
		}
		if !slices.ContainsFunc(right.Parts(), func(t Type) bool { return c.Comparable(left, t) }) {
			c.Fail(n, "E_TYPE", "no part of %s can be equal to %s", right, left)
		}
		c.among(l, r)
		return Const{}, false
	case name == "contains":
		l, r = r, l
	case left.Tuple() && right.Tuple() && (name == "eq" || name == "ne"):
		if !c.Comparable(left, right) {
			c.Fail(n, "E_TYPE", "%s cannot be compared with %s", left, right)
		}
		c.paired(l, r)
		return Const{}, false
	}
	f := c.Operator(name, c.plain(l, r), c.plain(r, l))
	if f == nil {
		c.Fail(n, "E_TYPE", "%s has no such operation with %s", c.Types[l], c.Types[r])
	}
	c.Calls[Op{n, i}] = f
	return Const{}, false
}

// plain is the type of an operand. A constant bool is an int like any other.
func (c *checker) plain(e, other parser.Expr) Type {
	if _, constant := c.Consts[e]; constant && c.Types[e].Is("builtins.bool") && !c.Types[other].Is("algopy.arc4.Bool") {
		return c.builtin("int")
	}
	return c.Types[e]
}

// Comparable reports whether == works for all parts of two tuples.
func (i *Info) Comparable(x, y Type) bool {
	if x.Tuple() && y.Tuple() {
		for n := range min(len(x.Parts()), len(y.Parts())) {
			if !i.Comparable(x.Parts()[n], y.Parts()[n]) {
				return false
			}
		}
		return true
	}
	return x.Python() && y.Python() && x.Class == y.Class || i.Operator("eq", x, y) != nil
}

// Operator finds the function of an operator, on the left side or else on the
// right one. It returns nil if there is none.
func (i *Info) Operator(name string, left, right Type) *Func {
	other := "__r" + name + "__"
	if mirrored[name] != "" {
		other = "__" + mirrored[name] + "__"
		// A bool is an int for Python, but not in these comparisons.
		for _, name := range []string{"algopy.BigUInt", "algopy.Asset", "algopy.Application"} {
			if left.Is(name) && right.Is("builtins.bool") || right.Is(name) && left.Is("builtins.bool") {
				return nil
			}
		}
	}
	for _, try := range []struct {
		self, arg Type
		name      string
	}{{left, right, "__" + name + "__"}, {right, left, other}} {
		for _, f := range try.self.Class.find(try.name) {
			if f.Params[0].Type.accepts(try.arg, try.self.up(f.Class).arguments()) {
				return f
			}
		}
	}
	return nil
}

func (c *checker) unary(n *parser.UnaryOp) Type {
	if n.Op == "Not" {
		c.test(n.Operand)
	} else {
		c.expr(n.Operand)
	}
	if k, ok := c.Consts[n.Operand]; ok {
		return c.signed(n, k)
	}
	if n.Op == "Not" {
		return c.builtin("bool")
	}
	t := c.Types[n.Operand]
	if f := t.Class.find(map[string]string{"Invert": "__invert__", "UAdd": "__pos__"}[n.Op]); f != nil {
		c.Calls[Op{n, 0}] = f[0]
		return f[0].Result.with(t.up(f[0].Class).arguments())
	}
	c.Fail(n, "E_TYPE", "%s has no such operation", t)
	return Type{}
}

// Common finds the type that takes values of both, or else nothing.
func (i *Info) Common(x, y Type) Type {
	switch {
	case x.accepts(y, nil):
		return x
	case y.accepts(x, nil):
		return y
	case x.under(i.Word64.Class) && y.under(i.Word64.Class):
		return i.Word64
	}
	return Type{}
}

// decide finds the type of an "and" or an "or" as a value. A constant that
// decides nothing goes away, and so does all behind one that decides.
func (c *checker) decide(n *parser.BoolOp) Type {
	var kept []parser.Expr
	t := Type{}
	for _, e := range n.Values {
		got := c.expr(e)
		c.truth(e, got)
		if len(kept) == 0 {
			kept, t = []parser.Expr{e}, got
			continue
		}
		last := kept[len(kept)-1]
		if k, constant := c.Consts[last]; constant && k.Known() {
			if k.True() == (n.Op == "Or") {
				continue
			}
			if kept = append(kept[:len(kept)-1], e); len(kept) == 1 {
				t = got
				continue
			}
		} else {
			kept = append(kept, e)
		}
		if both := c.Common(t, got); both.Class != nil && t.Python() == got.Python() {
			t = both
		} else {
			t = Type{Args: []Type{t, got}}
		}
	}
	if c.Rest[n] = kept; len(kept) > 1 {
		all := Const{Type: c.builtin("bool")}
		for i := len(kept) - 1; i >= 0; i-- {
			k, constant := c.Consts[kept[i]]
			if !constant {
				return t
			}
			if i == len(kept)-1 {
				all = k
				continue
			}
			var reason string
			if all, reason = k.each(func(k Const) (Const, string) {
				if k.True() == (n.Op == "Or") {
					return k, ""
				}
				return all, ""
			}); reason != "" {
				c.Fail(n, "E_TYPE", "%s", reason)
			}
		}
		return c.constant(n, all)
	}
	if k, constant := c.Consts[kept[0]]; constant {
		return c.constant(n, k)
	}
	return t
}

// either checks a choice between two values.
func (c *checker) either(n *parser.IfExp) Type {
	c.test(n.Test)
	yes, no := c.expr(n.Body), c.expr(n.OrElse)
	x, isYes := c.Consts[n.Body]
	y, isNo := c.Consts[n.OrElse]
	if test := c.Consts[n.Test]; c.fn == nil && (test.Type.Class == nil || !test.Known()) {
		c.Fail(n.Test, "E_TYPE", "a module can only test constants")
	}
	if isYes && isNo && (c.fn == nil || !(yes.Is("builtins.bool") && no.Is("builtins.bool"))) {
		k := Const{Type: yes, If: n.Test, Yes: &x, No: &y}
		if test, constant := c.Consts[n.Test]; constant && test.Known() {
			if k = y; test.True() {
				k = x
			}
		} else if !yes.equal(no) {
			c.Fail(n, "E_TYPE", "a choice between %s and %s", yes, no)
		}
		return c.constant(n, k)
	}
	t := c.Common(yes, no)
	if t.Class == nil || t.Python() || yes.Python() || no.Python() || t.Flows() {
		c.Fail(n, "E_TYPE", "a choice between %s and %s", yes, no)
	}
	return t
}
