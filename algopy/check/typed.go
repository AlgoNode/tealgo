package check

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// Typed is a call of a method of another contract, an event, or a contract
// that a program holds.
type Typed struct {
	Method    *Method // nil if the source gives a signature or a name
	Signature string  // as the source gives it, or only the name
	Params    []Type  // transactions included
	Args      []parser.Expr
	Index     bool // resources come as places in the arrays of the call
	Fields    []Field
	Result    Type // that the source wants, or nothing
	Returns   *Type
	Of        *Class     // that this creates, updates or holds
	Signs     *Signature // that this holds
	Values    []Given    // for the templates of what this holds
	Action    int        // on completion, or -1 for a field that the source gives
	Compiled  parser.Expr
}

// Given is the value of a template in the source.
type Given struct {
	Name  string // with the prefix
	Value parser.Expr
}

// Field is a parameter of a call by its name.
type Field struct {
	Param Param
	Value parser.Expr
}

// fieldsOf lists the parameters that the calls of methods take by name.
var fieldsOf = map[string][]string{
	"algopy.arc4.arc4_create": {"on_completion"},
	"algopy.arc4.arc4_update": {"app_id", "reject_version"},
	"algopy.arc4.abi_call": {"app_id", "on_completion", "approval_program", "clear_state_program", "global_num_uint", "global_num_bytes",
		"local_num_uint", "local_num_bytes", "extra_program_pages", "reject_version"},
}

// records adds the classes that no declaration can describe.
func records(all map[string]*module) {
	top, itxn := all["algopy"].names, all["algopy.itxn"].names
	number, bytes, tuple := Type{Class: top["UInt64"].(*Class)}, Type{Class: top["Bytes"].(*Class)}, all["builtins"].names["tuple"].(*Class)
	record := func(name string, fields ...Param) {
		k := top[name].(*Class)
		for i := range fields {
			fields[i].Position, fields[i].Named = true, true
		}
		k.Record, k.Fields = true, fields
		k.Members["__init__"] = []*Func{{Name: k.Name + ".__init__", Class: k, Params: fields}}
	}
	pages := Type{Class: tuple, Args: []Type{bytes, bytes, bytes, bytes}} // of 4096 bytes, the last ones empty
	record("CompiledContract", Param{Name: "approval_program", Type: pages}, Param{Name: "clear_state_program", Type: pages}, Param{Name: "extra_program_pages", Type: number},
		Param{Name: "global_uints", Type: number}, Param{Name: "global_bytes", Type: number}, Param{Name: "local_uints", Type: number}, Param{Name: "local_bytes", Type: number})
	record("CompiledLogicSig", Param{Name: "account", Type: Type{Class: top["Account"].(*Class)}})
	out := &Class{Name: "algopy.itxn.ABIApplicationCallInnerTransaction", Params: []string{"T"}, Members: map[string][]*Func{},
		Base: Type{Class: itxn["ApplicationCallInnerTransaction"].(*Class)}}
	out.Members["result"] = []*Func{{Name: out.Name + ".result", Class: out, Property: true, Self: true, Result: Type{Param: "T"}, Code: "LastLog"}}
	for name, list := range out.Base.Class.Members {
		out.Members[name] = list
	}
	set := &Class{Name: "algopy.itxn.ABIApplicationCall", Params: []string{"T"}, Members: map[string][]*Func{}, Base: Type{Class: itxn["_Set"].(*Class)}}
	for _, name := range []string{"submit", "copy", "stage"} {
		f := *itxn["ApplicationCall"].(*Class).Members[name][0]
		f.Name, f.Class = set.Name+"."+name, set
		switch name {
		case "submit":
			f.Result = Type{Class: out, Args: []Type{{Param: "T"}}}
		case "copy":
			f.Result = Type{Class: set, Args: []Type{{Param: "T"}}}
		}
		set.Members[name] = []*Func{&f}
	}
	itxn["ABIApplicationCallInnerTransaction"], itxn["ABIApplicationCall"] = out, set
}

// methodOf finds the entry of the interface behind Contract.name.
func (k *Class) methodOf(name string) *Method {
	for _, o := range k.Order {
		if o.Contract == nil {
			continue
		}
		for _, m := range o.Contract.Methods {
			if m.name() == name && k.find(name)[0] == m.Func {
				return m
			}
		}
	}
	return nil
}

// entries lists the methods of a contract that suit a call.
func (k *Class) entries(suits func(*Method) bool) (all []*Method) {
	for _, o := range k.Order {
		if o.Contract == nil {
			continue
		}
		for _, m := range o.Contract.Methods {
			if k.find(m.name())[0] == m.Func && suits(m) {
				all = append(all, m)
			}
		}
	}
	return all
}

func creates(m *Method) bool { return m.Create != "disallow" }
func updates(m *Method) bool { return slices.Contains(m.Actions, 4) }

// remote checks abi_call, arc4_create and arc4_update. The result is the type
// in the brackets, if there are any.
func (c *checker) remote(n *parser.Call, f *Func, result *Type) Type {
	name := f.Name
	t := &Typed{Returns: result}
	c.Calls[Op{n, 0}], c.Typed[n] = f, t
	if len(n.Args) == 0 {
		c.Fail(n, "E_TYPE", "the method is missing")
	}
	t.Args = n.Args[1:]
	for _, a := range n.Args {
		if _, star := a.(*parser.Starred); star {
			c.Fail(a, "E_TYPE", "arguments cannot come from a sequence")
		}
	}
	for _, a := range t.Args {
		c.direct = a
		c.expr(a)
	}
	c.keywords(n, name, t)
	app := c.given(t, "app_id")
	k, constant := c.Consts[app]
	fresh := name == "algopy.arc4.arc4_create" || app == nil || constant && k.Known() && k.Int.Sign() == 0
	inside := name == "algopy.arc4.arc4_create" || name == "algopy.arc4.arc4_update"
	c.called(n.Args[0], name, t)
	if name == "algopy.arc4.arc4_update" && app == nil {
		c.Fail(n, "E_TYPE", "the argument app_id is missing")
	}
	if !inside && fresh && (c.given(t, "approval_program") == nil || c.given(t, "clear_state_program") == nil) {
		c.Fail(n, "E_INNER", "a call without app_id creates an application, which needs approval_program and clear_state_program")
	}
	if m := t.Method; m != nil && name != "algopy.arc4.arc4_update" && fresh && !creates(m) {
		c.Fail(n.Args[0], "E_ROUTE", "%s cannot create an application", m.name())
	}
	c.completes(n, name, t)
	if t.Method != nil {
		t.Result = t.Method.Result
	} else if result != nil {
		t.Result = *result
	}
	if t.Result.Is("builtins.Never") || t.Result.Class != nil && !c.runs(t.Result) {
		c.Fail(n, "E_TYPE", "a call cannot return %s", t.Result)
	}
	c.takes(n, t)
	if inside && t.Result.Class != nil {
		// The documentation promises the result and the transaction. PuyaPy
		// reads no result and refuses every use, so there is no value here.
		// With only the class it gives the transaction.
		if t.Result = (Type{}); c.classOf(n.Args[0]) == nil {
			return Type{}
		}
	}
	if f.Name == "algopy.itxn.abi_call" {
		return Type{Class: c.library["algopy.itxn"].names["ABIApplicationCall"].(*Class), Args: []Type{t.Result}}
	}
	sent := Type{Class: c.library["algopy.itxn"].names["ApplicationCallInnerTransaction"].(*Class)}
	if t.Result.Class == nil {
		return sent
	}
	return Type{Class: c.builtin("tuple").Class, Args: []Type{t.Result, sent}}
}

// keywords checks the arguments with a name.
func (c *checker) keywords(n *parser.Call, name string, t *Typed) {
	known := fieldsOf[strings.Replace(name, "algopy.itxn", "algopy.arc4", 1)]
	all := c.library["algopy.itxn"].names["ApplicationCall"].(*Class).Members["__init__"][0].Params
	for _, k := range n.Keywords {
		if k.Arg == "compiled" && len(known) < 3 {
			if t.Compiled = k.Value; !c.expr(k.Value).Is("algopy.CompiledContract") {
				c.Fail(k.Value, "E_TYPE", "want a CompiledContract, got %s", c.Types[k.Value])
			}
			continue
		}
		i := slices.IndexFunc(all, func(p Param) bool { return p.Name == k.Arg })
		if i < 0 || !slices.Contains(append([]string{"fee", "sender", "note", "rekey_to"}, known...), k.Arg) {
			c.Fail(k, "E_TYPE", "there is no parameter %s", k.Arg)
		}
		if got := c.expr(k.Value); !all[i].Type.accepts(got, map[string]Type{}) {
			c.Fail(k.Value, "E_TYPE", "want %s, got %s", all[i].Type, got)
		}
		if c.given(t, k.Arg) != nil {
			c.Fail(k, "E_TYPE", "%s is given twice", k.Arg)
		}
		t.Fields = append(t.Fields, Field{all[i], k.Value})
	}
}

func (c *checker) given(t *Typed, name string) parser.Expr {
	for _, f := range t.Fields {
		if f.Param.Name == name {
			return f.Value
		}
	}
	return nil
}

// called finds what a call names: a method, a contract or a text.
func (c *checker) called(e parser.Expr, name string, t *Typed) {
	inside := name == "algopy.arc4.arc4_create" || name == "algopy.arc4.arc4_update"
	suits, does := creates, "create"
	if name == "algopy.arc4.arc4_update" {
		suits, does = updates, "update"
	}
	if k, ok := c.entity(e).(*Class); ok && inside && k.Contract != nil && !k.Contract.Client {
		t.Of = k
		if k.plain() {
			c.Fail(e, "E_TYPE", "%s is no ARC4Contract", k.Name)
		}
		list := k.entries(suits)
		if len(list) > 1 || len(list) == 0 && does == "update" {
			c.Fail(e, "E_ROUTE", "%s has %d methods that %s an application, name one", k.Name, len(list), does)
		}
		if len(list) == 1 {
			t.Method = list[0]
		} else {
			t.Method = &Method{Func: &Func{Name: "__init__"}, Create: "require", Actions: []int{0}}
		}
	} else if a, ok := e.(*parser.Attribute); ok && c.classOf(a.Value) != nil {
		k := c.classOf(a.Value)
		if t.Method = k.methodOf(a.Attr); t.Method == nil {
			c.Fail(e, "E_NAME", "%s has no method %s for a call", k.Name, a.Attr)
		}
		if inside {
			if t.Of = k; k.Contract.Client {
				c.Fail(e, "E_TYPE", "%s has no programs", k.Name)
			}
			if !suits(t.Method) {
				c.Fail(e, "E_ROUTE", "%s cannot %s an application", a.Attr, does)
			}
		} else if t.Method.Title == "" {
			c.Fail(e, syntax.Unsupported, "a bare method cannot be called like this, use itxn.ApplicationCall")
		}
	} else {
		got := c.expr(e)
		k, constant := c.Consts[e]
		if inside || !got.Is("builtins.str") || !constant || !k.Known() {
			c.Fail(e, "E_TYPE", "want a method of a contract, or its signature as a constant str")
		}
		t.Signature = k.Text
		c.described(e, t, false)
		return
	}
	if t.Of != nil {
		c.embedded[t.Of] = true
	}
	for _, p := range t.Method.Params {
		t.Params = append(t.Params, p.Type)
	}
	t.Index = t.Method.Index
	if t.Returns != nil {
		c.Fail(e, "E_TYPE", "the method tells the type of the result already")
	}
}

// classOf gives the contract behind a name.
func (c *checker) classOf(e parser.Expr) *Class {
	if k, ok := c.entity(e).(*Class); ok && k.Contract != nil && k.Order != nil {
		return k
	}
	return nil
}

var word = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// described reads a signature, or makes the types of the parameters from the
// arguments if there is only a name.
func (c *checker) described(e parser.Expr, t *Typed, event bool) {
	name, rest, full := strings.Cut(t.Signature, "(")
	if !word.MatchString(name) {
		c.Fail(e, "E_ABI", "%q cannot be the name of a method or an event", name)
	}
	if !full {
		for _, a := range t.Args {
			t.Params = append(t.Params, c.implied(a, c.Types[a]))
		}
		t.Index = true
		return
	}
	in, out, ok := split(rest)
	if !ok {
		c.Fail(e, "E_ABI", "%q is no signature", t.Signature)
	}
	for _, p := range parts(in) {
		of, ok := c.abi(p)
		if !ok && !event {
			of, ok = c.parameter(p)
		}
		if !ok {
			c.Fail(e, "E_ABI", "%q is no type of a parameter", p)
		}
		t.Params = append(t.Params, of)
	}
	t.Index = true
	switch of, ok := c.abi(out); {
	case event && out != "":
		c.Fail(e, "E_ABI", "an event has no result")
	case event || out == "": // the brackets tell the result, or there is none
		if !event {
			t.Signature = name + "(" + in + ")"
		}
	case out == "void":
		if t.Returns != nil {
			c.Fail(e, "E_TYPE", "%s returns nothing", name)
		}
	case !ok:
		c.Fail(e, "E_ABI", "%q is no type of a result", out)
	case t.Returns != nil:
		t.Result = of // the lowering compares them
	}
}

// split takes the parameters of a signature apart from the result.
func split(text string) (in, out string, ok bool) {
	depth := 0
	for i, r := range text {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth == 0:
			return text[:i], text[i+1:], true
		case r == ')':
			depth--
		}
	}
	return "", "", false
}

// parts cuts a list of types at the commas that are not inside of a tuple.
func parts(text string) (all []string) {
	if text == "" {
		return nil
	}
	depth, from := 0, 0
	for i, r := range text {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == ',' && depth == 0:
			all, from = append(all, text[from:i]), i+1
		}
	}
	return append(all, text[from:])
}

// parameter reads the types that only parameters have.
func (c *checker) parameter(text string) (Type, bool) {
	for _, k := range Transactions {
		if k.Name == text {
			return Type{Class: c.library["algopy.gtxn"].names[k.Group].(*Class)}, true
		}
	}
	name := map[string]string{"account": "Account", "asset": "Asset", "application": "Application"}[text]
	if name == "" {
		return Type{}, false
	}
	return Type{Class: c.library["algopy"].names[name].(*Class)}, true
}

var (
	arrayType  = regexp.MustCompile(`^(.+)\[([1-9][0-9]*|0?)\]$`)
	numberType = regexp.MustCompile(`^(u?)(int|fixed)([1-9][0-9]*)(?:x([1-9][0-9]*))?$`)
)

// ABI gives the class of algopy.arc4 for the name of an ARC-4 type.
func (i *Info) ABI(text string) (Type, bool) { return abi(library(), text) }

func (c *checker) abi(text string) (Type, bool) { return abi(c.library, text) }

// The text of a type has limits, because each level in another reads the rest
// again.
const (
	maxType = 1 << 14 // bytes
	maxNest = 100     // levels
)

func abi(all map[string]*module, text string) (Type, bool) {
	if len(text) > maxType {
		return Type{}, false
	}
	return abiType(all, text, maxNest)
}

func abiType(all map[string]*module, text string, levels int) (Type, bool) {
	if levels == 0 {
		return Type{}, false
	}
	arc4 := all["algopy.arc4"].names
	class := func(name string, args ...Type) Type { return Type{Class: arc4[name].(*Class), Args: args} }
	size := func(n uint64) Type {
		return Type{Class: all["typing"].names["Literal"].(*Class), Size: n}
	}
	if m := arrayType.FindStringSubmatch(text); m != nil {
		of, ok := abiType(all, m[1], levels-1)
		if !ok {
			return Type{}, false
		}
		if m[2] == "" && m[1] == "byte" {
			return class("DynamicBytes"), true
		}
		if m[2] == "" {
			return class("DynamicArray", of), true
		}
		n, err := strconv.ParseUint(m[2], 10, 16)
		return class("StaticArray", of, size(n)), err == nil
	}
	if in, ok := strings.CutPrefix(text, "("); ok && strings.HasSuffix(in, ")") {
		t := class("Tuple")
		for _, p := range parts(in[:len(in)-1]) {
			of, ok := abiType(all, p, levels-1)
			if !ok {
				return Type{}, false
			}
			t.Args = append(t.Args, of)
		}
		return t, len(t.Args) > 0
	}
	if m := numberType.FindStringSubmatch(text); m != nil && m[1] == "u" && (m[2] == "fixed") == (m[4] != "") {
		n, _ := strconv.ParseUint(m[3], 10, 16)
		names, args := []string{"UIntN", "BigUIntN"}, []Type{size(n)}
		if m[2] == "fixed" {
			places, _ := strconv.ParseUint(m[4], 10, 16)
			if names, args = []string{"UFixedNxM", "BigUFixedNxM"}, append(args, size(places)); places > 160 {
				return Type{}, false
			}
		}
		if n%8 != 0 || n == 0 || n > 512 {
			return Type{}, false
		}
		return class(names[map[bool]int{true: 1}[n > 64]], args...), true
	}
	name := map[string]string{"byte": "Byte", "bool": "Bool", "string": "String", "address": "Address"}[text]
	if name == "" {
		return Type{}, false
	}
	return class(name), true
}

// implied is the type of the parameter for an argument of type t.
func (c *checker) implied(e parser.Expr, t Type) Type {
	switch {
	case t.Set():
		name := "ApplicationCallTransaction"
		if !t.Is("algopy.itxn.ABIApplicationCall") {
			name = t.Kind().Group
		}
		return Type{Class: c.library["algopy.gtxn"].names[name].(*Class)}
	case t.Python():
		name := map[string]string{"builtins.int": "UInt64", "builtins.str": "String", "builtins.bytes": "DynamicBytes"}[t.Class.name()]
		if name == "" {
			c.Fail(e, "E_TYPE", "an argument cannot be %s", t)
		}
		t = Type{Class: c.library["algopy.arc4"].names["Bool"].(*Class)}
		if of, ok := c.library["algopy.arc4"].names[name].(*Type); ok {
			return *of
		}
		return Type{Class: c.library["algopy.arc4"].names[name].(*Class)}
	case t.Tuple():
		out := Type{Class: c.library["algopy.arc4"].names["Tuple"].(*Class)}
		python := false
		for _, p := range t.Parts() {
			python = python || p.Python()
			out.Args = append(out.Args, c.implied(e, p))
		}
		if python {
			return out
		}
	}
	return t
}

// takes checks the number and the kinds of the arguments. What fits an encoded
// type is up to the lowering.
func (c *checker) takes(n *parser.Call, t *Typed) {
	if len(t.Args) != len(t.Params) {
		c.Fail(n, "E_TYPE", "want %d arguments for the method, got %d", len(t.Params), len(t.Args))
	}
	group := 1
	for i, a := range t.Args {
		got, want := c.Types[a], t.Params[i]
		k := want.Group()
		switch {
		case k == nil && got.Set(), k != nil && !got.Set():
			c.Fail(a, "E_TYPE", "want %s, got %s", want, got)
		case k != nil:
			if group++; group > MaxGroup {
				c.Fail(a, "E_INNER", "a group has at most %d transactions", MaxGroup)
			}
			if got.Is("algopy.itxn.ABIApplicationCall") || k.Number != 0 && k.Number != got.Kind().Number {
				c.Fail(a, "E_TYPE", "want the parameters of %s, got %s", k.Set, got)
			}
			if _, variable := a.(*parser.Name); !variable {
				if _, made := a.(*parser.Call); !made {
					c.Fail(a, syntax.Unsupported, "these parameters cannot be used here")
				}
			}
		case !c.argument(got) && !got.Python() && !got.Tuple():
			c.Fail(a, "E_TYPE", "%s cannot be an argument of a call", got)
		}
	}
}

// completes finds the action of a call.
func (c *checker) completes(n *parser.Call, name string, t *Typed) {
	if name == "algopy.arc4.arc4_update" {
		t.Action = 4
		return
	}
	if e := c.given(t, "on_completion"); e != nil {
		t.Action = -1
		if f := c.Calls[Op{e, 0}]; f != nil && f.Number != nil {
			at := int(f.Number.Int64())
			if t.Method != nil && !slices.Contains(t.Method.Actions, at) {
				c.Fail(e, "E_ROUTE", "%s does not allow this action", t.Method.name())
			}
			if at == 4 && (c.given(t, "approval_program") == nil || c.given(t, "clear_state_program") == nil) {
				c.Fail(n, "E_INNER", "an update needs approval_program and clear_state_program")
			}
		} else if !c.Types[e].Is("algopy.OnCompleteAction") {
			c.Fail(e, "E_TYPE", "want an OnCompleteAction, got %s", c.Types[e])
		}
		return
	}
	if t.Method == nil || slices.Contains(t.Method.Actions, 0) {
		return
	}
	if len(t.Method.Actions) > 1 {
		c.Fail(n, "E_ROUTE", "%s allows several actions, give one with on_completion", t.Method.name())
	}
	if t.Action = t.Method.Actions[0]; t.Action == 4 && c.given(t, "approval_program") == nil {
		c.Fail(n, "E_INNER", "an update needs approval_program and clear_state_program")
	}
}

// selects checks arc4_signature, which takes a method or a text.
func (c *checker) selects(n *parser.Call, f *Func) Type {
	t := &Typed{}
	c.Calls[Op{n, 0}], c.Typed[n] = f, t
	if len(n.Args) != 1 || len(n.Keywords) > 0 {
		c.Fail(n, "E_TYPE", "want one method, or its signature")
	}
	if a, ok := n.Args[0].(*parser.Attribute); ok && c.classOf(a.Value) != nil {
		if t.Method = c.classOf(a.Value).methodOf(a.Attr); t.Method == nil || t.Method.Title == "" {
			c.Fail(a, "E_NAME", "%s has no method %s for a call", c.classOf(a.Value).Name, a.Attr)
		}
		return f.Result
	}
	got := c.expr(n.Args[0])
	k, constant := c.Consts[n.Args[0]]
	if !got.Is("builtins.str") || !constant || !k.Known() {
		c.Fail(n.Args[0], "E_TYPE", "want a method of a contract, or its signature as a constant str")
	}
	t.Signature = k.Text
	return f.Result
}

// emits checks arc4.emit.
func (c *checker) emits(n *parser.Call, f *Func) {
	t := &Typed{}
	c.Calls[Op{n, 0}], c.Typed[n] = f, t
	if len(n.Args) == 0 || len(n.Keywords) > 0 {
		c.Fail(n, "E_TYPE", "want an event and its values")
	}
	for _, a := range n.Args {
		c.expr(a)
	}
	t.Args = n.Args[1:]
	of := c.Types[n.Args[0]]
	if of.Class != nil && of.Class.Struct {
		if len(t.Args) > 0 {
			c.Fail(t.Args[0], "E_TYPE", "a Struct has all values of the event")
		}
		t.Args, t.Params, t.Result = n.Args, []Type{of}, of
		return
	}
	k, constant := c.Consts[n.Args[0]]
	if !of.Is("builtins.str") || !constant || !k.Known() {
		c.Fail(n.Args[0], "E_TYPE", "an event is a Struct, or a constant str with its name or signature")
	}
	t.Signature = k.Text
	c.described(n.Args[0], t, true)
	if len(t.Params) == 0 {
		c.Fail(n, "E_ABI", "an event needs at least one value")
	}
	c.takes(n, t)
	for i, p := range t.Params {
		if p.Group() != nil {
			c.Fail(t.Args[i], "E_TYPE", "an event cannot have a transaction")
		}
	}
}

// compiles checks compile_contract and compile_logicsig.
func (c *checker) compiles(n *parser.Call, f *Func) Type {
	t := &Typed{}
	c.Calls[Op{n, 0}], c.Typed[n] = f, t
	signs := f.Name == "algopy.compile_logicsig"
	if signs {
		if len(n.Args) == 1 {
			if list, _ := c.entity(n.Args[0]).([]*Func); len(list) == 1 {
				t.Signs = list[0].Signature
			}
		}
		if t.Signs == nil {
			c.Fail(n, "E_TYPE", "want a function with the decorator algopy.logicsig")
		}
	} else {
		if len(n.Args) != 1 || c.classOf(n.Args[0]) == nil || c.classOf(n.Args[0]).Contract.Client {
			c.Fail(n, "E_TYPE", "want the class of a contract")
		}
		t.Of = c.classOf(n.Args[0])
		c.embedded[t.Of] = true
	}
	var values *parser.Dict
	prefix := "TMPL_"
	number := Type{Args: []Type{c.Word64, c.builtin("int")}}
	for _, k := range n.Keywords {
		if signs && !strings.HasPrefix(k.Arg, "template_vars") {
			c.Fail(k, "E_TYPE", "there is no parameter %s", k.Arg)
		}
		switch k.Arg {
		case "extra_program_pages", "global_uints", "global_bytes", "local_uints", "local_bytes":
			if got := c.expr(k.Value); !number.accepts(got, nil) {
				c.Fail(k.Value, "E_TYPE", "want UInt64 or int, got %s", got)
			}
			if c.given(t, k.Arg) != nil {
				c.Fail(k, "E_TYPE", "%s is given twice", k.Arg)
			}
			t.Fields = append(t.Fields, Field{Param{Name: k.Arg, Type: c.Word64}, k.Value})
		case "template_vars":
			var ok bool
			if values, ok = k.Value.(*parser.Dict); !ok {
				c.Fail(k.Value, "E_TYPE", "want a dict with the names and values of templates")
			}
		case "template_vars_prefix":
			prefix = c.name(k.Value)
		default:
			c.Fail(k, "E_TYPE", "there is no parameter %s", k.Arg)
		}
	}
	if values == nil {
		return f.Result
	}
	for i, key := range values.Keys {
		if key == nil {
			c.Fail(values, syntax.Unsupported, "a dict inside of this one is not supported")
		}
		name := prefix + c.name(key)
		if c.expr(values.Values[i]); !settles(c.Types[values.Values[i]]) {
			c.Fail(values.Values[i], "E_TYPE", "a template cannot have a value of type %s, use one of algopy", c.Types[values.Values[i]])
		}
		if slices.ContainsFunc(t.Values, func(g Given) bool { return g.Name == name }) {
			c.Fail(key, "E_NAME", "the template has a value already")
		}
		t.Values = append(t.Values, Given{name, values.Values[i]})
	}
	return f.Result
}

// name reads the name of a template.
func (c *checker) name(e parser.Expr) string {
	c.expr(e)
	k, ok := c.Consts[e]
	if !ok || !k.Known() || !k.Type.Is("builtins.str") {
		c.Fail(e, "E_TYPE", "the name of a template is a constant str")
	}
	return k.Text
}

// values refuses values for templates that no source has.
func (c *checker) values(t *Typed) {
	for _, g := range t.Values {
		found := false
		for _, other := range c.Templates {
			found = found || other.Name == g.Name
		}
		if !found {
			c.Fail(g.Value, "E_NAME", "no template is named %q", g.Name)
		}
	}
}

// settles tells whether a template can get a value of type t from a source.
func settles(t Type) bool {
	return t.Is("builtins.bool") || t.Is("algopy.Account") || t.Is("algopy.UInt64") || t.Is("algopy.Bytes") || t.Is("algopy.String") || t.Is("algopy.BigUInt")
}

// counts finds how many values the variable of an abi_call holds.
func (t *Typed) counts(c *checker) map[string]int {
	out := map[string]int{"fee": 1, "app_args": 1}
	if t.Action > 0 {
		out["on_completion"] = 1
	}
	for _, p := range t.Params {
		switch {
		case p.Group() != nil:
			continue
		case t.Index && Resources[p.Class.name()] != "":
			out[Resources[p.Class.name()]]++
		}
		out["app_args"] = min(out["app_args"]+1, MaxGroup)
	}
	for _, f := range t.Fields {
		out[f.Param.Name] = c.count(f.Param, f.Value)
	}
	return out
}

// Resources gives the parameter of a call with the values that an argument can
// refer to by a place.
var Resources = map[string]string{"algopy.Account": "accounts", "algopy.Asset": "assets", "algopy.Application": "apps"}
