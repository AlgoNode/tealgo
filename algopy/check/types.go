// Package check resolves the names and types of an Algorand Python module. It
// knows algopy from its own declarations in the directory decl, which are
// Python too, and never runs any Python.
package check

import (
	"embed"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"sync"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// Type is a type of the source: a class with the arguments of a generic one, a
// type parameter, a union of Args, or nothing.
type Type struct {
	Class *Class
	Param string // name of a type parameter
	Args  []Type
	Size  uint64 // of a Literal

	Shared bool // a ReferenceArray that can have two names, or a tuple with one
}

// Class is a class of the source or of the declarations.
type Class struct {
	Name     string // with its module, as in algopy.UInt64
	Params   []string
	Members  map[string][]*Func
	Contract *Contract // what a contract holds besides its functions
	Base     Type      // whose values these are too
	Record   bool      // a NamedTuple with Fields
	Struct   bool      // a Struct with Fields
	Frozen   bool      // the fields of a Struct cannot change
	Choice   string    // operation whose fields are the values, see Type.Choice
	Fields   []Param
	Text     *string          // its docstring
	Def      *parser.ClassDef // until the Fields are read
	source   *parser.ClassDef // of a NamedTuple or a Struct
	module   *module          // of the source
	Order    []*Class         // in which Python looks for a member of a contract, first the class itself
}

// Func is a function, or one form of a function that has several.
type Func struct {
	Name      string // with its class and module
	Params    []Param
	Result    Type
	Class     *Class // that has it, or nil
	User      bool   // from the source, not from the declarations
	Property  bool
	Outs      []int // parameters whose changes the caller sees
	Many      Type  // of any number of arguments
	Self      bool  // the first parameter is the value itself and not in Params
	Inline    *bool
	Signature *Signature // of a signature program
	Code      string     // operation of the AVM behind a declaration
	Number    *big.Int   // of an enumeration
	Def       *parser.FunctionDef
	Abstract  bool // without a body, for a derived class
	module    *module
}

// Param is one parameter of a function.
type Param struct {
	Name     string
	Type     Type
	Optional bool
	Position bool    // can be given by position
	Named    bool    // can be given by name
	Text     *string // the docstring of a field
}

// Full is the name of a class of the source with its module.
func (k *Class) Full() string {
	if k.module == nil || k.module.full == "" {
		return k.Name
	}
	return k.module.full + "." + k.Name
}

func (t Type) String() string {
	name := t.Param
	if t.Class != nil {
		name = strings.TrimPrefix(strings.TrimPrefix(t.Class.Name, "builtins."), "algopy.")
	}
	var args []string
	for _, a := range t.Args {
		args = append(args, a.String())
	}
	switch {
	case t.Is("builtins.tuple") && len(args) == 0:
		return "tuple[()]"
	case t.Is("typing.Literal"):
		return fmt.Sprintf("Literal[%d]", t.Size)
	case name != "" && len(args) > 0:
		return name + "[" + strings.Join(args, ", ") + "]"
	case name != "":
		return name
	case len(args) > 0:
		return strings.Join(args, " | ")
	}
	return "None"
}

// Is reports whether t is the class of that name.
func (t Type) Is(name string) bool { return t.Class != nil && t.Class.Name == name }

// Tuple reports whether a value of type t has parts.
func (t Type) Tuple() bool { return t.Is("builtins.tuple") || t.Class != nil && t.Class.Record }

// Parts gives the types of a tuple.
func (t Type) Parts() []Type {
	parts := t.Args
	if t.Class != nil && t.Class.Record {
		parts = nil
		for _, f := range t.Class.Fields {
			parts = append(parts, f.Type)
		}
	}
	if t.Shared {
		parts = slices.Clone(parts)
		for i := range parts {
			parts[i].Shared = parts[i].refs()
		}
	}
	return parts
}

// maxParts is the most values that one type can have inside, an array counts as
// one. A program has 256 slots and a value has 4096 bytes. Without a limit 30
// lines that put a tuple or a record into the next one twice make 2 to the 30.
const maxParts = 4096

// small refuses a type with too many values inside, before anything looks at
// all of them.
func (c *checker) small(e any, t Type) Type {
	left := maxParts
	var count func(t Type)
	count = func(t Type) {
		inside := t.Args
		if t.Class != nil && len(t.Class.Fields) > 0 {
			inside = nil
			for _, f := range t.Class.Fields {
				if left > 0 {
					count(f.Type)
				}
			}
		}
		for _, p := range inside {
			if left > 0 {
				count(p)
			}
		}
		if len(inside) == 0 && (t.Class == nil || len(t.Class.Fields) == 0) {
			left--
		}
	}
	if count(t); left <= 0 {
		c.Fail(e, "E_TYPE", "the type is too large, it can have less than %d values inside", maxParts)
	}
	return t
}

// Python reports whether a value of type t exists only while compiling. A bool
// can be both.
func (t Type) Python() bool {
	return t.Is("builtins.int") || t.Is("builtins.str") || t.Is("builtins.bytes") || t.Class == nil && slices.ContainsFunc(t.Args, Type.Python)
}

// under reports whether each value of t is one of class k too.
func (t Type) under(k *Class) bool {
	return t.up(k).Class != nil
}

// up gives the type of class k that t is too, or nothing.
func (t Type) up(k *Class) Type {
	for t.Class != nil && t.Class != k {
		t = t.Class.Base.with(t.arguments())
	}
	return t
}

// Up is up for a class of the declarations by its name.
func (t Type) Up(name string) Type {
	for t.Class != nil && t.Class.Name != name {
		t = t.Class.Base.with(t.arguments())
	}
	return t
}

// arguments gives the type parameters of a value of type t.
func (t Type) arguments() map[string]Type {
	known := map[string]Type{"Self": t}
	for i, p := range t.Class.Params {
		if i < len(t.Args) {
			known[p] = t.Args[i]
		}
	}
	return known
}

// find looks for a member in a class and in its base classes.
func (k *Class) find(name string) []*Func {
	if k != nil && k.Order != nil {
		for _, o := range k.Order {
			if f := o.Members[name]; len(f) > 0 {
				return f
			}
		}
		return nil
	}
	for ; k != nil; k = k.Base.Class {
		if f := k.Members[name]; len(f) > 0 {
			return f
		}
	}
	return nil
}

func (t Type) equal(o Type) bool {
	return t.Class == o.Class && t.Param == o.Param && t.Size == o.Size && slices.EqualFunc(t.Args, o.Args, Type.equal)
}

// with puts the known arguments in the place of type parameters.
func (t Type) with(known map[string]Type) Type {
	if t.Param != "" {
		if to, ok := known[t.Param]; ok {
			return to
		}
		return t
	}
	args := make([]Type, len(t.Args))
	for i, a := range t.Args {
		args[i] = a.with(known)
	}
	t.Args = args
	return t
}

// accepts reports whether a place of type t takes a value, and learns type
// parameters from it.
func (t Type) accepts(got Type, known map[string]Type) bool {
	switch {
	case t.Param != "":
		if want, ok := known[t.Param]; ok {
			return want.accepts(got, nil)
		}
		known[t.Param] = got
		return true
	case got.Class == nil && len(got.Args) > 0:
		return !slices.ContainsFunc(got.Args, func(a Type) bool { return !t.accepts(a, known) })
	case t.Class == nil && len(t.Args) > 0:
		return slices.ContainsFunc(t.Args, func(a Type) bool { return a.accepts(got, known) })
	case t.Is("builtins.object"):
		return true
	case t.Is("builtins.Iterable"):
		if of, _, ok := got.Array(); ok {
			return t.Args[0].accepts(of, known)
		}
		return (got.Tuple() || got.Is("algopy.arc4.Tuple")) && !slices.ContainsFunc(got.Parts(), func(a Type) bool { return !t.Args[0].accepts(a, known) })
	case t.Is("builtins.tuple") && got.Tuple() && len(t.Args) == 2 && t.Args[1].equal(more):
		return !slices.ContainsFunc(got.Parts(), func(a Type) bool { return !t.Args[0].accepts(a, known) })
	case t.Is("builtins.tuple") && got.Tuple():
		return slices.EqualFunc(t.Args, got.Parts(), func(a, b Type) bool { return a.accepts(b, known) })
	}
	if t.Class == nil || got.Class == nil {
		return t.Class == got.Class
	}
	got = got.up(t.Class)
	if len(t.Args) == 0 && len(t.Class.Params) > 0 { // a declaration takes all sizes
		return got.Class != nil
	}
	return got.Class != nil && t.Size == got.Size && slices.EqualFunc(t.Args, got.Args, func(a, b Type) bool { return a.accepts(b, known) })
}

// more is the ... of tuple[T, ...], which only declarations have.
var more = Type{Param: "..."}

//go:embed decl
var declarations embed.FS

// library holds the declared modules by name.
var library = sync.OnceValue(func() map[string]*module {
	all := map[string]*module{}
	for _, name := range []string{"builtins", "typing", "abc", "algopy", "arc4", "op", "gtxn", "itxn"} {
		text, err := declarations.ReadFile("decl/" + name + ".py")
		if err != nil {
			panic(err)
		}
		full := name
		if name == "arc4" || name == "op" || name == "gtxn" || name == "itxn" {
			full = "algopy." + name
		}
		f, err := syntax.Parse(name+".py", text)
		c := &checker{module: &module{name: full, names: map[string]any{}}, library: all, declares: true, Info: newInfo(f)}
		all[full] = c.module
		if err == nil {
			c.tops(f.Body)
			c.declare()
			err = c.Failures()
		}
		if err != nil {
			panic(fmt.Sprintf("decl/%s.py: %v", name, err))
		}
	}
	top, op, arc4 := all["algopy"].names, all["algopy.op"], all["algopy.arc4"]
	top["arc4"], top["op"], top["Txn"], top["Global"] = arc4, op, op.names["Txn"], op.names["Global"]
	all["typing"].names["Tuple"] = all["builtins"].names["tuple"]
	all["typing"].names["TYPE_CHECKING"] = &Const{Type: Type{Class: all["builtins"].names["bool"].(*Class)}, Int: new(big.Int)}
	groups(all)
	arc4.names["ARC4Contract"], top["public"] = top["ARC4Contract"], arc4.names["abimethod"]
	return all
})

// builtin returns the type of a built-in class.
func (c *checker) builtin(name string) Type {
	return Type{Class: c.library["builtins"].names[name].(*Class)}
}

// annotation reads a type.
func (c *checker) annotation(e parser.Expr, params []string) Type {
	switch n := e.(type) {
	case *parser.Constant:
		if n.Kind == "None" {
			return Type{}
		}
		if n.Kind == "Ellipsis" && c.declares {
			return more
		}
		if text, ok := n.Value.(string); ok && n.Kind == "str" {
			inner, err := syntax.Annotation(text, n)
			if err != nil {
				c.Fail(e, "E_TYPE", "%q is no type", text)
			}
			return c.annotation(inner, params)
		}
	case *parser.Name:
		if slices.Contains(params, n.Id) {
			return Type{Param: n.Id}
		}
	case *parser.BinOp:
		if n.Op == "BitOr" && c.declares {
			return Type{Args: []Type{c.annotation(n.Left, params), c.annotation(n.Right, params)}}
		}
		c.Fail(e, "E_TYPE", "a type cannot be a union")
	case *parser.Subscript:
		class, _ := c.entity(n.Value).(*Class)
		list := []parser.Expr{n.Slice}
		if t, ok := n.Slice.(*parser.Tuple); ok {
			list = t.Elts
		}
		if class != nil && class.Name == "typing.Literal" {
			c.expr(n.Slice)
			if k := c.Consts[n.Slice]; k.Int != nil && k.Int.IsUint64() {
				return Type{Class: class, Size: k.Int.Uint64()}
			}
			c.Fail(e, "E_TYPE", "this is no size")
		}
		t := Type{Class: class}
		if class != nil && (class.Name == "builtins.tuple" || class.Name == "algopy.arc4.Tuple") {
			for _, x := range list {
				t.Args = append(t.Args, c.part(x, params))
			}
			return c.valid(e, t)
		}
		if class == nil || len(class.Params) == 0 {
			c.Fail(e, syntax.Unsupported, "this type is not supported yet")
		}
		if len(class.Params) != len(list) {
			c.Fail(e, "E_TYPE", "%s needs %d arguments", t, len(class.Params))
		}
		for _, x := range list {
			t.Args = append(t.Args, c.annotation(x, params))
		}
		return c.valid(e, t)
	}
	switch v := c.entity(e).(type) {
	case *Type: // an alias
		return *v
	case *Class:
		if !c.declares && (len(v.Params) > 0 || v == c.library["builtins"].names["tuple"]) {
			c.Fail(e, "E_TYPE", "%s needs the type that it holds", strings.TrimPrefix(v.Name, "builtins."))
		}
		c.fields(v)
		return c.small(e, Type{Class: v})
	case nil:
		if name, ok := e.(*parser.Name); ok {
			c.Fail(e, "E_NAME", "%s is not defined", name.Id)
		}
	}
	c.Fail(e, syntax.Unsupported, "this type is not supported yet")
	return Type{}
}

// part reads the type of one part of a tuple.
func (c *checker) part(e parser.Expr, params []string) Type {
	t := c.annotation(e, params)
	if t.Class == nil && len(t.Args) == 0 && t.Param == "" || !c.declares && !c.runs(t) && !t.Flows() {
		c.Fail(e, "E_TYPE", "a tuple cannot hold %s", t)
	}
	return t
}

// runs reports whether the program can have a value of type t.
func (c *checker) runs(t Type) bool {
	if t.Tuple() {
		return !slices.ContainsFunc(t.Parts(), func(t Type) bool { return !c.runs(t) })
	}
	switch {
	case t.Class == nil || t.Python() || t.Class.Contract != nil:
		return false
	}
	return t.Is("algopy.FixedBytes") || t.Class.Struct || t.list().Class != nil || len(t.Class.find("__bool__")) > 0 || t.Up("algopy.arc4._ABI").Class != nil || t.Proxy() || t.Group() != nil
}

// signature reads the parameters and the result of a function.
func (c *checker) signature(d *parser.FunctionDef, owner *Class) *Func {
	f := &Func{Name: c.module.name + "." + d.Name, Class: owner, User: !c.declares, Def: d, Self: owner != nil, module: c.module}
	if len(d.TypeParams) > 0 && !c.declares {
		c.Fail(d, syntax.Unsupported, "generic functions are not supported yet")
	}
	if !c.declares && c.module != c.order[0] { // names of functions differ in a program
		f.Name = c.module.full + f.Name
	}
	var params []string
	for _, p := range d.TypeParams {
		params = append(params, p.(*parser.TypeVar).Name)
	}
	if owner != nil {
		f.Name, params = strings.TrimPrefix(strings.TrimSuffix(f.Name, d.Name)+owner.Name+"."+d.Name, c.module.name+"."), append(params, owner.Params...)
		if len(d.DecoratorList) > 0 && c.declares {
			f.Self = d.DecoratorList[0].(*parser.Name).Id != "staticmethod"
		}
	}
	if c.declares && owner != nil {
		params = append(slices.Clone(params), "Self")
	}
	if t := text(d.Body[0]); t != nil && c.declares {
		f.Code = *t
		f.Self = f.Self && (len(d.Args.PosOnly)+len(d.Args.Args) > 0 && slices.Concat(d.Args.PosOnly, d.Args.Args)[0].Name == "self")
	}
	a := d.Args
	if a.Vararg != nil && c.declares {
		f.Many = c.annotation(a.Vararg.Annotation, params)
	} else if a.Vararg != nil || a.Kwarg != nil {
		c.Fail(d, "E_TYPE", "%s cannot take a variable number of arguments", d.Name)
	}
	positional := slices.Concat(a.PosOnly, a.Args)
	for i, p := range slices.Concat(positional, a.KwOnly) {
		if i == 0 && f.Self {
			continue
		}
		if p.Annotation == nil {
			c.Fail(p, "E_TYPE", "parameter %s needs a type", p.Name)
		}
		q := Param{Name: p.Name, Type: c.annotation(p.Annotation, params), Position: i < len(positional), Named: i >= len(a.PosOnly)}
		if q.Position {
			q.Optional = i >= len(positional)-len(a.Defaults)
		} else {
			q.Optional = a.KwOnlyDef[i-len(positional)] != nil
		}
		if q.Optional && !c.declares {
			c.Fail(p, "E_TYPE", "parameter %s cannot have a default", p.Name)
		}
		if !c.declares && !c.runs(q.Type) {
			c.Fail(p.Annotation, "E_TYPE", "a parameter cannot have the type %s", q.Type)
		}
		f.Params = append(f.Params, q)
	}
	if f.Self && len(positional) == 0 {
		c.Fail(d, "E_TYPE", "%s needs the parameter self", d.Name)
	}
	if d.Returns == nil {
		c.Fail(d, "E_TYPE", "%s needs the type of its result, or None", d.Name)
	}
	if f.Result = c.annotation(d.Returns, params); f.Result.Is("typing.Never") || f.Result.Is("typing.NoReturn") {
		f.Result = c.builtin("Never")
	}
	if !c.declares && f.Result.Class != nil && !f.Result.Is("builtins.Never") && !c.runs(f.Result) {
		c.Fail(d.Returns, "E_TYPE", "a result cannot have the type %s", f.Result)
	}
	return f
}

// fields reads the parts of a NamedTuple or a Struct when a type first needs them.
func (c *checker) fields(k *Class) {
	d := k.Def
	if d == nil {
		return
	}
	k.Def = nil
	if !c.declares && k.module != c.module {
		k.Def = d
		c.within(k.module, func() { c.fields(k) })
		return
	}
	if len(d.DecoratorList)+len(d.TypeParams) > 0 || k.Record && len(d.Keywords) > 0 {
		c.Fail(d, syntax.Unsupported, "options, decorators and type parameters of these records are not supported")
	}
	named := false
	for _, o := range d.Keywords {
		on, _ := o.Value.(*parser.Constant)
		if on == nil || on.Kind != "True" && on.Kind != "False" || o.Arg != "frozen" && o.Arg != "kw_only" {
			c.Fail(o, "E_TYPE", "the options of a Struct are frozen and kw_only, with True or False")
		}
		if o.Arg == "frozen" {
			k.Frozen = on.Kind == "True"
		} else {
			named = on.Kind == "True"
		}
	}
	for i, s := range d.Body {
		if t := text(s); t != nil && i == 0 {
			k.Text = t
		} else if t != nil {
			if _, field := d.Body[i-1].(*parser.AnnAssign); field {
				k.Fields[len(k.Fields)-1].Text = t
			}
		}
		if _, pass := s.(*parser.Pass); pass || text(s) != nil {
			continue
		}
		n, ok := s.(*parser.AnnAssign)
		if !ok || n.Value != nil {
			c.Fail(s, "E_TYPE", "a record only has fields without a value")
		}
		name := n.Target.(*parser.Name).Id
		if strings.HasPrefix(name, "_") || slices.ContainsFunc(k.Fields, func(f Param) bool { return f.Name == name }) {
			c.Fail(s, "E_NAME", "%s cannot be the name of a field here", name)
		}
		if k.find(name) != nil || k.Record && (name == "count" || name == "index") {
			c.Fail(s, "E_TYPE", "%s is a member of every such record", name)
		}
		t := c.part(n.Annotation, nil)
		if k.Struct {
			c.element(n.Annotation, t)
		}
		k.Fields = append(k.Fields, Param{Name: name, Type: t, Position: !named, Named: true})
	}
	k.Members["__init__"] = []*Func{{Name: k.Name + ".__init__", Class: k, Params: k.Fields}}
}
