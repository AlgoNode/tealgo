package check

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// MaxGroup is the number of transactions in one group.
const MaxGroup = 16

// Kind is one type of transactions by its names in algopy. Without a Number it
// stands for all of them.
type Kind struct {
	Set    string // of the parameters of an inner transaction
	Group  string // one of the group
	Result string // an inner transaction that ran
	Name   string // in ARC-4
	Number uint64 // of TypeEnum
}

// Transactions lists the types of transactions.
var Transactions = []Kind{
	{"Payment", "PaymentTransaction", "PaymentInnerTransaction", "pay", 1},
	{"KeyRegistration", "KeyRegistrationTransaction", "KeyRegistrationInnerTransaction", "keyreg", 2},
	{"AssetConfig", "AssetConfigTransaction", "AssetConfigInnerTransaction", "acfg", 3},
	{"AssetTransfer", "AssetTransferTransaction", "AssetTransferInnerTransaction", "axfer", 4},
	{"AssetFreeze", "AssetFreezeTransaction", "AssetFreezeInnerTransaction", "afrz", 5},
	{"ApplicationCall", "ApplicationCallTransaction", "ApplicationCallInnerTransaction", "appl", 6},
	{"InnerTransaction", "Transaction", "InnerTransactionResult", "txn", 0},
}

// Settable gives the field behind each parameter of an inner transaction.
var Settable = map[string]string{"type": "TypeEnum", "frozen": "FreezeAssetFrozen"}

// groups puts the classes of transactions together from the declarations.
func groups(all map[string]*module) {
	gtxn, itxn := all["algopy.gtxn"].names, all["algopy.itxn"].names
	class := func(from map[string]any, name string) *Class { return from[name].(*Class) }
	// give copies members into another class.
	give := func(to, from *Class) {
		for name, list := range from.Members {
			if name != "__init__" {
				f := *list[0]
				f.Class, f.Name = to, to.Name+"."+name
				to.Members[name] = []*Func{&f}
			}
		}
	}
	base, result := class(gtxn, "TransactionBase"), class(itxn, "_Result")
	result.Base = Type{}
	give(result, base)
	common, every := class(itxn, "_Common").Members["__init__"][0].Params, class(itxn, "InnerTransaction")
	for _, k := range Transactions[:6] {
		from, set := class(gtxn, k.Group), class(itxn, k.Set)
		give(class(gtxn, "Transaction"), from)
		for _, p := range set.Members["__init__"][0].Params {
			if f := from.find(p.Name); f != nil {
				Settable[p.Name] = f[0].Code
			}
			p.Optional = true
			every.Members["__init__"][0].Params = append(every.Members["__init__"][0].Params, p)
		}
	}
	Settable["approval_program"], Settable["clear_state_program"] = "ApprovalProgramPages", "ClearStateProgramPages"
	for _, p := range common {
		Settable[p.Name] = base.find(p.Name)[0].Code
	}
	for _, k := range Transactions {
		set, out := class(itxn, k.Set), &Class{Name: "algopy.itxn." + k.Result, Members: map[string][]*Func{}, Base: Type{Class: result}}
		give(out, class(gtxn, k.Group))
		itxn[k.Result] = out
		start := set.Members["__init__"][0]
		start.Params = append(start.Params, common...)
		var some []Param
		for _, p := range start.Params {
			p.Optional = true
			some = append(some, p)
		}
		boolean := Type{Class: all["builtins"].names["bool"].(*Class)}
		for _, f := range []*Func{
			{Name: "set", Params: some}, {Name: "submit", Result: Type{Class: out}}, {Name: "copy", Result: Type{Class: set}},
			{Name: "stage", Params: []Param{{Name: "begin_group", Type: boolean, Optional: true, Named: true}}},
		} {
			name := f.Name
			f.Name, f.Class, f.Self = set.Name+"."+name, set, true
			set.Members[name] = []*Func{f}
		}
	}
	records(all)
	top := all["algopy"].names
	top["gtxn"], top["itxn"] = all["algopy.gtxn"], all["algopy.itxn"]
}

// Set reports whether t holds the parameters of an inner transaction.
func (t Type) Set() bool { return t.Up("algopy.itxn._Set").Class != nil }

// Sent reports whether t is an inner transaction that ran, or several.
func (t Type) Sent() bool {
	if t.Is("builtins.tuple") && len(t.Args) > 0 {
		return !slices.ContainsFunc(t.Args, func(t Type) bool { return !t.Sent() })
	}
	return t.Up("algopy.itxn._Result").Class != nil
}

// Flows reports whether t has an inner transaction, or the parameters of one.
// Such a value only goes from one variable of a function to another.
func (t Type) Flows() bool {
	return t.Set() || t.Sent() || t.Tuple() && slices.ContainsFunc(t.Parts(), Type.Flows)
}

// Group gives the kind of a transaction of the group, or nil for another type.
func (t Type) Group() *Kind {
	if t.Up("algopy.gtxn.TransactionBase").Class == nil {
		return nil
	}
	for i, k := range Transactions {
		if t.Class.Name == "algopy.gtxn."+k.Group {
			return &Transactions[i]
		}
	}
	return &Transactions[6]
}

// Kind gives the kind of the parameters or the result of an inner transaction.
func (t Type) Kind() Kind {
	name := strings.TrimPrefix(t.Class.Name[strings.LastIndex(t.Class.Name, ".")+1:], "ABI")
	return Transactions[slices.IndexFunc(Transactions, func(k Kind) bool { return k.Set == name || k.Result == name })]
}

// Var is a variable of a function that holds an inner transaction.
type Var struct {
	Func *Func
	Name string
}

// Inner says what a function does with such a variable.
type Inner struct {
	Sizes map[string]Size // of the parameters that it can hold
	Reads map[string]bool // members of the results that the function uses
	from  []string        // variables that it is a copy of
	Group []parser.Expr   // variables with the transactions that an abi_call takes
	made  bool
}

// Size gives the least and the largest number of values of a parameter. One
// that is no array has one value, or none if it can be left out.
type Size struct{ Least, Most int }

func (c *checker) inner(name string) *Inner {
	v := Var{c.fn, name}
	if c.Inner[v] == nil {
		c.Inner[v] = &Inner{Sizes: map[string]Size{}, Reads: map[string]bool{}}
	}
	return c.Inner[v]
}

// parameters finds the number of values that a call gives to each parameter.
func (c *checker) parameters(n *parser.Call) map[string]int {
	if t := c.Typed[n]; t != nil {
		return t.counts(c)
	}
	out := map[string]int{}
	for i, a := range c.Args[n] {
		if a != nil {
			p := c.Calls[Op{n, 0}].Params[i]
			out[p.Name] = c.count(p, a)
		}
	}
	return out
}

func (c *checker) count(p Param, a parser.Expr) int {
	t := c.Types[a]
	if !p.Type.holds("builtins.tuple") || !t.Tuple() {
		return 1
	}
	if len(t.Parts()) > MaxGroup {
		c.Fail(a, "E_INNER", "%s takes at most %d values", p.Name, MaxGroup)
	}
	for _, x := range t.Parts() {
		if p.Name == "app_args" && !c.argument(x) {
			c.Fail(a, "E_TYPE", "%s cannot be an argument of a call", x)
		}
	}
	return len(t.Parts())
}

// argument reports whether a call can take a value of type t as it is.
func (c *checker) argument(t Type) bool {
	switch {
	case t.Is("builtins.str"), t.Is("builtins.bytes"), t.Is("builtins.bool"):
		return true
	case t.Python(), t.Tuple(), t.Proxy(), t.Is("algopy.ReferenceArray"), t.Group() != nil:
		return false
	}
	return c.runs(t)
}

func (t Type) holds(name string) bool {
	return t.Is(name) || t.Class == nil && slices.ContainsFunc(t.Args, func(a Type) bool { return a.Is(name) })
}

// size widens what a parameter of a variable can hold.
func (v *Inner) size(given map[string]int, start bool) (changed bool) {
	names := maps.Clone(given)
	if start {
		for name := range v.Sizes {
			names[name] = given[name]
		}
	}
	for name, n := range names {
		old, known := v.Sizes[name]
		now := Size{min(old.Least, n), max(old.Most, n)}
		if !known && start && !v.made {
			now.Least = n
		}
		if v.Sizes[name] = now; now != old {
			changed = true
		}
	}
	v.made = v.made || start
	return changed
}

// keeps checks the assignment of an inner transaction to variables. It reports
// whether value has one.
func (c *checker) keeps(value parser.Expr, t Type, to []parser.Expr) bool {
	if !t.Flows() {
		return false
	}
	if len(to) != 1 {
		c.Fail(value, syntax.Unsupported, "an inner transaction cannot have several names")
	}
	c.moved = nil
	c.moves(to[0], c.from(value), t)
	for i, m := range c.moved { // PuyaPy gives s its new value too early in s, t = t, s
		if slices.ContainsFunc(c.moved[:i], func(o [2]string) bool { return o[0] == m[1] }) {
			c.Fail(value, syntax.Unsupported, "inner transactions cannot change places, use another variable")
		}
	}
	return true
}

// flow tells where a value with inner transactions comes from: a variable or a
// part of it, or an expression that makes the value. A nil expression is a call
// with a result.
type flow struct {
	path string
	e    parser.Expr
	at   parser.Expr
}

func (c *checker) from(e parser.Expr) flow {
	if path, ok := c.Origin(e); ok {
		return flow{path: path, at: e}
	}
	switch n := e.(type) {
	case *parser.Subscript: // f()[0]
		if _, cut := n.Slice.(*parser.Slice); !cut {
			return c.item(c.from(n.Value), c.at(n), e)
		}
	case *parser.Attribute:
		if t := c.Types[n.Value]; t.Tuple() {
			return c.item(c.from(n.Value), t.at(n.Attr), e)
		}
	}
	return flow{e: e, at: e}
}

// item is the way to one part of a tuple.
func (c *checker) item(f flow, i int, at parser.Expr) flow {
	if f.path != "" {
		return flow{path: f.path + "." + strconv.Itoa(i), at: f.at}
	}
	switch n := f.e.(type) {
	case nil:
		return f
	case *parser.Tuple:
		return c.from(n.Elts[i])
	case *parser.Subscript: // a slice
		s := n.Slice.(*parser.Slice)
		size := len(c.Types[n.Value].Parts())
		first, _ := Cut(c.index(s.Lower, 0), c.index(s.Upper, size), size)
		return c.item(c.from(n.Value), first+i, at)
	case *parser.Call:
		if t := c.Types[n]; t.Class.Record && c.Typed[n] == nil && c.Calls[Op{n, 0}] == nil {
			return c.from(c.Args[n][i])
		}
		return flow{at: f.at}
	}
	c.Fail(at, syntax.Unsupported, "an inner transaction cannot be assigned from here")
	return f
}

// moves notes what an assignment gives to its targets.
func (c *checker) moves(to parser.Expr, f flow, t Type) {
	switch n := to.(type) {
	case *parser.Name:
		c.link(n.Id, f, t)
	case *parser.Tuple:
		for i, p := range t.Parts() {
			if i < len(n.Elts) && p.Flows() {
				c.moves(n.Elts[i], c.item(f, i, n.Elts[i]), p)
			}
		}
	default:
		c.Fail(to, "E_TYPE", "an inner transaction can only be the value of a variable")
	}
}

func (c *checker) link(name string, f flow, t Type) {
	switch {
	case !t.Flows():
	case t.Tuple():
		for i, p := range t.Parts() {
			if p.Flows() {
				c.link(name+"."+strconv.Itoa(i), c.item(f, i, f.at), p)
			}
		}
	case t.Set():
		call, made := f.e.(*parser.Call)
		if !made {
			c.Fail(f.at, "E_TYPE", "the parameters of an inner transaction need .copy() when they are assigned")
		}
		c.filled(name, call)
	case f.path != "":
		v := c.inner(name)
		v.from, c.moved = append(v.from, f.path), append(c.moved, [2]string{name, f.path})
		c.inner(f.path)
	}
}

// filled notes what a new set of parameters holds.
func (c *checker) filled(name string, call *parser.Call) {
	v := c.inner(name)
	if a, ok := call.Func.(*parser.Attribute); ok && a.Attr == "copy" && c.Types[a.Value].Set() {
		switch f := c.from(a.Value); of := f.e.(type) {
		case *parser.Call:
			c.filled(name, of)
		default:
			v.from, c.moved = append(v.from, f.path), append(c.moved, [2]string{name, f.path})
		}
		return
	}
	if group := c.group(call); group != nil || v.Group != nil {
		if v.made {
			c.Fail(call, syntax.Unsupported, "a call with transactions as arguments needs a variable of its own")
		}
		for _, a := range group {
			if _, variable := c.Origin(a); !variable {
				c.Fail(a, syntax.Unsupported, "give these parameters to a variable first")
			}
		}
		v.Group = group
	}
	given := c.parameters(call)
	given["fee"] = 1 // which is 0 if the source does not set it
	v.size(given, true)
}

// group gives the transactions that itxn.abi_call takes as arguments. PuyaPy
// reads them when the call is submitted, not before.
func (c *checker) group(call *parser.Call) (list []parser.Expr) {
	if t := c.Typed[call]; t != nil {
		for i, p := range t.Params {
			if p.Group() != nil {
				list = append(list, t.Args[i])
			}
		}
	}
	return list
}

// lone refuses what PuyaPy cannot do with such a call.
func (c *checker) lone(e parser.Expr) {
	name, _ := c.Origin(e)
	v := c.Inner[Var{c.fn, name}]
	call, made := e.(*parser.Call)
	if v != nil && v.Group != nil || made && c.group(call) != nil {
		c.Fail(e, syntax.Unsupported, "a call with transactions as arguments can only be submitted alone")
	}
}

// Origin finds the variable behind an expression that gives an inner
// transaction, or the part of a variable, such as x.1.0.
func (i *Info) Origin(e parser.Expr) (string, bool) {
	on, at := e, 0
	switch n := e.(type) {
	case *parser.Name:
		return n.Id, true
	case *parser.Subscript:
		if _, cut := n.Slice.(*parser.Slice); cut || !i.Types[n.Value].Tuple() {
			return "", false
		}
		on, at = n.Value, i.at(n)
	case *parser.Attribute:
		if on = n.Value; !i.Types[on].Tuple() {
			return "", false
		}
		at = i.Types[on].at(n.Attr)
	default:
		return "", false
	}
	path, ok := i.Origin(on)
	return path + "." + strconv.Itoa(at), ok && at >= 0
}

// at gives the place of a constant index.
func (i *Info) at(n *parser.Subscript) int {
	at := int(i.Consts[n.Slice].Int.Int64())
	if at < 0 {
		at += len(i.Types[n.Value].Parts())
	}
	return at
}

// at gives the place of a field in a NamedTuple.
func (t Type) at(name string) int {
	return slices.IndexFunc(t.Class.Fields, func(p Param) bool { return p.Name == name })
}

// inners finds what each variable has from the others that it copies.
func (c *checker) inners() {
	for again := true; again; {
		again = false
		for v, i := range c.Inner {
			for _, name := range i.from {
				from := c.Inner[Var{v.Func, name}]
				if from == nil {
					continue
				}
				least, most := map[string]int{}, map[string]int{}
				for name, s := range from.Sizes {
					least[name], most[name] = s.Least, s.Most
				}
				if from.made {
					again = i.size(least, true) || again
					again = i.size(most, true) || again
				}
				for name := range i.Reads {
					if !from.Reads[name] {
						from.Reads[name], again = true, true
					}
				}
			}
		}
	}
}

// read notes the use of a member of an inner transaction.
func (c *checker) read(on parser.Expr, t Type, name string) {
	if v, ok := c.Origin(on); ok && t.Sent() {
		c.inner(v).Reads[name] = true
	}
}

// changes checks a call of a member of the parameters of an inner transaction.
func (c *checker) changes(n *parser.Call, a *parser.Attribute, t Type) {
	name, variable := c.Origin(a.Value)
	if _, call := a.Value.(*parser.Call); !variable && !call {
		c.Fail(a.Value, syntax.Unsupported, "these parameters cannot be used here")
	}
	if a.Attr == "copy" || a.Attr == "stage" {
		c.lone(a.Value)
	}
	if a.Attr != "set" {
		return
	}
	if !variable {
		c.Fail(n, "E_TYPE", "only a variable can keep new parameters")
	}
	c.inner(name).size(c.parameters(n), false)
}

// submission checks submit_txns.
func (c *checker) submission(n *parser.Call) Type {
	if len(n.Args) < 1 || len(n.Args) > MaxGroup || len(n.Keywords) > 0 {
		c.Fail(n, "E_INNER", "a group has 1 to %d transactions", MaxGroup)
	}
	out := c.builtin("tuple")
	for _, a := range n.Args {
		t := c.expr(a)
		if !t.Set() {
			c.Fail(a, "E_TYPE", "want the parameters of an inner transaction, got %s", t)
		}
		c.lone(a)
		out.Args = append(out.Args, t.Class.Members["submit"][0].Result)
	}
	return out
}
