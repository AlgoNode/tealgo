package check

import (
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// arrays tells of each array of the declarations whether its length is fixed
// and whether its elements can change.
var arrays = map[string]struct{ Fixed, Mutable bool }{
	"algopy.arc4.StaticArray":    {true, true},
	"algopy.arc4.DynamicArray":   {false, true},
	"algopy.FixedArray":          {true, true},
	"algopy.Array":               {false, true},
	"algopy.ReferenceArray":      {false, true},
	"algopy.ImmutableArray":      {false, false},
	"algopy.ImmutableFixedArray": {true, false},
}

// list gives the array of the declarations that t is.
func (t Type) list() Type {
	for t.Class != nil {
		if _, ok := arrays[t.Class.Name]; ok {
			return t
		}
		t = t.Class.Base.with(t.arguments())
	}
	return Type{}
}

// Array gives the type of the elements of an array and their number, which is
// 0 if it is not fixed.
func (t Type) Array() (of Type, n uint64, ok bool) {
	l := t.list()
	if l.Class == nil {
		return Type{}, 0, false
	}
	if len(l.Args) > 1 {
		n = l.Args[1].Size
	}
	return l.Args[0], n, true
}

// Sized reports whether t is an array whose type has its length, which can be 0.
func (t Type) Sized() bool { return len(t.list().Args) > 1 }

// Proxy reports whether t stands for a place in the storage. The value of such
// a type is the key, or the prefix of the keys.
func (t Type) Proxy() bool {
	return slices.ContainsFunc([]string{"GlobalState", "LocalState", "Box", "BoxRef", "GlobalMap", "LocalMap", "BoxMap"}, func(name string) bool { return t.Is("algopy." + name) })
}

// Mutable reports whether a value of type t can change in place.
func (t Type) Mutable() bool {
	switch {
	case t.Class == nil:
		return false
	case t.Tuple() || t.Is("algopy.arc4.Tuple"):
		return slices.ContainsFunc(t.Parts(), Type.Mutable)
	case t.Class.Struct:
		return !t.Class.Frozen || slices.ContainsFunc(t.Class.Fields, func(f Param) bool { return f.Type.Mutable() })
	}
	return t.changes()
}

// changes reports whether the elements of an array can be assigned.
func (t Type) changes() bool {
	l := t.list()
	return l.Class != nil && arrays[l.Class.Name].Mutable && !t.Is("algopy.arc4.Address")
}

// Encoded reports whether t is a type of arc4.
func (t Type) Encoded() bool { return t.Up("algopy.arc4._ABI").Class != nil }

// element checks the type of a part of an array or of a Struct.
func (c *checker) element(at parser.Expr, t Type) {
	switch {
	case t.Param != "" || c.declares:
	case !c.runs(t) || t.Proxy() || t.Is("algopy.ReferenceArray") || t.Group() != nil:
		c.Fail(at, "E_TYPE", "an array, a Struct or the storage cannot hold %s", t)
	case t.Is("algopy.FixedBytes") && t.Args[0].Size == 0:
		c.Fail(at, syntax.Unsupported, "an array of 0 elements is not supported")
	case t.Tuple():
		for _, p := range t.Parts() {
			c.element(at, p)
		}
	}
}

// valid checks the arguments of a generic type.
func (c *checker) valid(at parser.Expr, t Type) Type {
	c.small(at, t)
	if c.declares {
		return t
	}
	of, n, array := t.Array()
	size := func(least, most, step uint64) {
		if k := t.Args[0]; !k.Is("typing.Literal") || k.Size < least || k.Size > most || k.Size%step != 0 {
			c.Fail(at, "E_TYPE", "%s cannot have this size", t.Class.Name)
		}
	}
	switch {
	case t.Is("algopy.arc4.Tuple"):
		for _, p := range t.Args {
			c.element(at, p)
		}
	case array:
		c.element(at, of)
		if len(t.Args) > 1 && !t.Args[1].Is("typing.Literal") {
			c.Fail(at, "E_TYPE", "the length must be a Literal")
		} else if len(t.Args) > 1 && n > 65535 {
			c.Fail(at, syntax.Unsupported, "an array of %d elements is not supported", n)
		}
		if t.Is("algopy.ReferenceArray") && (of.Mutable() || !of.Fixed()) {
			c.Fail(at, "E_TYPE", "a ReferenceArray can only hold immutable elements of a fixed size")
		}
		if t.Is("algopy.ImmutableArray") && of.Mutable() {
			c.Fail(at, "E_TYPE", "an ImmutableArray can only hold immutable elements")
		}
	case t.Is("algopy.arc4.UIntN"), t.Is("algopy.arc4.UFixedNxM"):
		size(8, 64, 8)
	case t.Is("algopy.arc4.BigUIntN"), t.Is("algopy.arc4.BigUFixedNxM"):
		size(8, 512, 8)
	case t.Is("algopy.FixedBytes"):
		size(0, 32768, 1) // only a box can hold more than 4096
	case t.Proxy():
		for _, p := range t.Args {
			c.element(at, p)
		}
	}
	return t
}

// fixed reports whether all values of type t have the same size.
func (t Type) fixed() bool {
	of, _, array := t.Array()
	switch {
	case array:
		return t.Sized() && of.fixed()
	case t.Tuple() || t.Is("algopy.arc4.Tuple"):
		return !slices.ContainsFunc(t.Parts(), func(p Type) bool { return !p.fixed() })
	case t.Class.Struct:
		return !slices.ContainsFunc(t.Class.Fields, func(f Param) bool { return !f.Type.fixed() })
	}
	return !t.Is("algopy.Bytes") && !t.Is("algopy.String") && !t.Is("algopy.arc4.String")
}

// Fixed is fixed for other packages.
func (t Type) Fixed() bool { return t.fixed() }

// refers reports whether an expression gives a value that other names or a
// place in the storage still hold.
func (c *checker) refers(e parser.Expr) bool {
	switch n := e.(type) {
	case *parser.Subscript: // f()[0] is new
		return c.Types[n.Value].Proxy() || c.refers(n.Value)
	case *parser.Attribute:
		return !c.converts(e) && (c.Types[n.Value].Proxy() || c.refers(n.Value))
	case *parser.Name:
		return true
	case *parser.NamedExpr: // the value inside has its own copy
		return c.Types[e].links()
	case *parser.IfExp: // copies anything else
		return c.Types[e].links() && (c.refers(n.Body) || c.refers(n.OrElse))
	case *parser.BoolOp:
		return c.Types[e].links() && slices.ContainsFunc(n.Values, c.refers)
	case *parser.Call:
		a, ok := n.Func.(*parser.Attribute)
		return ok && (a.Attr == "get" || a.Attr == "maybe") && c.Types[a.Value].Proxy()
	}
	return false
}

// converts reports whether e is the native value of an arc4.Tuple, which is a
// new one.
func (c *checker) converts(e parser.Expr) bool {
	f := c.Calls[Op{e, 0}]
	return f != nil && f.Name == "algopy.arc4.Tuple.native"
}

// twice notes a second name for what e has, if that is a reference.
func (c *checker) twice(e parser.Expr) bool {
	if !c.Types[e].links() {
		return false
	}
	c.seconds = append(c.seconds, e)
	return true
}

// put is copied for a part of a new value. It only counts where the statement
// keeps something of the new value, see whole.
func (c *checker) put(into any, e parser.Expr, what string) {
	if t := c.Types[e]; t.Mutable() && c.refers(e) && !c.twice(e) {
		if c.parts == nil {
			c.parts = map[any]part{}
		}
		if _, first := c.parts[into]; !first {
			c.parts[into] = part{e, what}
		}
	}
}

// part is a value that a new one took without a copy.
type part struct {
	value parser.Expr
	what  string
}

func (c *checker) missing(p part) {
	c.Fail(p.value, "E_TYPE", "a value that can change needs .copy() when it is %s", p.what)
}

// whole requires the copies in what a statement assigns, returns, tests or
// loops over. As in PuyaPy the arguments of a function, of an operation and of
// a transaction need none.
func (c *checker) whole(e parser.Expr) {
	c.inside(e, func(p part) { c.missing(p) })
	c.brief(e)
}

// brief requires the copies in a value that lives only for a statement, if
// something can change the original before the statement uses the value.
func (c *checker) brief(e parser.Expr) {
	var before []part
	syntax.Walk(e, func(node any) { // what comes later here runs later
		if p, ok := c.parts[node]; ok {
			before = append(before, p)
		} else if c.action(node) {
			for _, p := range before {
				if of := c.root(p.value); of == "" || c.names(node, of) { // the storage, or this variable
					c.missing(p)
				}
			}
		}
	})
}

// names reports whether a variable is in an expression.
func (c *checker) names(e any, of string) (yes bool) {
	syntax.Walk(e, func(node any) {
		n, ok := node.(*parser.Name)
		yes = yes || ok && n.Id == of
	})
	return yes
}

// inside runs f for the parts without a copy in what e gives. What only gives
// a value another type or form goes on to its parts.
func (c *checker) inside(e parser.Expr, f func(part)) {
	syntax.Enter(e, func(node any) bool {
		if p, ok := c.parts[node]; ok {
			f(p)
		}
		switch n := node.(type) {
		case *parser.Call:
			if f := c.Calls[Op{n, 0}]; f != nil {
				form := !f.User && f.Class != nil && !strings.HasPrefix(f.Class.Name, "algopy.op.") && !f.Result.Flows()
				return c.Typed[n] == nil && (form || f.Class == nil && !f.User && f.Code == "") && !operates(f)
			}
			return c.Typed[n] == nil
		case *parser.Attribute:
			f := c.Calls[Op{n, 0}]
			return f == nil || !operates(f)
		}
		return true
	})
}

// operates reports whether a member of a type is an operation on its bytes or
// asks the ledger.
func operates(f *Func) bool {
	return f.Code == "len" || strings.HasPrefix(f.Code, "assert ") || strings.HasPrefix(f.Code, "box_")
}

// copied requires .copy() where two places would hold the same value. A
// program has only copies, so Python would do something else.
func (c *checker) copied(e parser.Expr, what string) {
	if t := c.Types[e]; t.Mutable() && c.refers(e) && !c.twice(e) {
		c.Fail(e, "E_TYPE", "a value that can change needs .copy() when it is %s", what)
	}
}

// acts reports whether an expression can change what another one reads.
func (c *checker) acts(e parser.Expr) (yes bool) {
	syntax.Walk(e, func(node any) { yes = yes || c.action(node) })
	return yes
}

// action reports whether one node changes something.
func (c *checker) action(node any) bool {
	switch n := node.(type) {
	case *parser.NamedExpr:
		return true
	case *parser.Call:
		f := c.Calls[Op{n, 0}]
		return f != nil && (f.User || slices.Contains([]string{"pop", "append", "extend", "submit", "abi_call"}, f.Name[strings.LastIndexByte(f.Name, '.')+1:]))
	}
	return false
}

// paired refuses the comparison of two tuples in the source if it matters when
// their parts run. Python runs all on the left first. PuyaPy takes the first
// part of both, then the second.
func (c *checker) paired(l, r parser.Expr) {
	left, ok := l.(*parser.Tuple)
	right, too := r.(*parser.Tuple)
	if !ok || !too {
		return
	}
	for i, x := range left.Elts {
		for _, y := range right.Elts[:min(i, len(right.Elts))] { // these change places
			if c.meets(x, y) {
				c.Fail(y, "E_TYPE", "this part of the comparison runs before the left side is complete, give it a name first")
			}
		}
	}
}

// among refuses x in (y, z) if := in y or z gives x another value. Python reads
// x first, PuyaPy last. It reads anything else than a plain name in time.
func (c *checker) among(x, list parser.Expr) {
	name, ok := x.(*parser.Name)
	syntax.Walk(list, func(node any) {
		if n, is := node.(*parser.NamedExpr); ok && is && n.Target.(*parser.Name).Id == name.Id {
			c.Fail(n, "E_TYPE", "%s gets another value here before in has read it, use a statement of its own", name.Id)
		}
	})
}

// meets reports whether the order of two expressions can matter.
func (c *checker) meets(x, y parser.Expr) bool {
	names := map[string]bool{} // that get a value in one of them, or can get one in a call
	syntax.Walk([]parser.Expr{x, y}, func(node any) {
		switch n := node.(type) {
		case *parser.NamedExpr:
			names[n.Target.(*parser.Name).Id] = true
		case *parser.Call:
			if c.acts(n) {
				syntax.Walk(n, func(node any) {
					if v, ok := node.(*parser.Name); ok && c.Types[v].Mutable() {
						names[v.Id] = true
					}
				})
			}
		}
	})
	still := func(e parser.Expr) bool { // the same at any time
		same := true
		syntax.Walk(e, func(node any) {
			switch n := node.(type) {
			case *parser.Call:
				f := c.Calls[Op{n, 0}]
				_, constant := c.Consts[n]
				same = same && (constant || f != nil && strings.HasSuffix(f.Name, ".__init__"))
			case *parser.Name:
				same = same && !names[n.Id] && !c.Types[n].links() && (c.class == nil || c.vars[n.Id].Class != c.class) // self has the state
			}
		})
		return same
	}
	return c.acts(x) && !still(y) || c.acts(y) && !still(x)
}

// ordered refuses several targets if it matters which one comes first. That is
// the first one in Python and the last one in PuyaPy.
func (c *checker) ordered(targets []parser.Expr) {
	if len(targets) < 2 {
		return
	}
	first := map[string]int{} // target of each variable or state
	var root func(e parser.Expr) string
	root = func(e parser.Expr) string {
		switch n := e.(type) {
		case *parser.Name:
			return n.Id
		case *parser.Subscript:
			return root(n.Value)
		case *parser.Attribute:
			if self, ok := n.Value.(*parser.Name); ok && c.class != nil && c.vars[self.Id].Class == c.class {
				return self.Id + "." + n.Attr
			}
			return root(n.Value)
		}
		return ""
	}
	tuple := slices.ContainsFunc(targets, func(e parser.Expr) bool { _, ok := e.(*parser.Tuple); return ok })
	var add func(i int, e parser.Expr)
	add = func(i int, e parser.Expr) {
		if t, ok := e.(*parser.Tuple); ok {
			for _, x := range t.Elts {
				add(i, x)
			}
			return
		}
		if at, twice := first[root(e)]; twice && at != i && tuple {
			c.Fail(e, "E_TYPE", "%s gets two values here, use two statements", root(e))
		}
		first[root(e)] = i
	}
	for i, to := range targets {
		add(i, to)
	}
	syntax.Walk(targets, func(node any) {
		at, ok := node.(*parser.Subscript)
		if !ok {
			return
		}
		syntax.Walk(at.Slice, func(node any) {
			e, ok := node.(parser.Expr)
			if !ok {
				return
			}
			if _, changes := first[root(e)]; changes || c.acts(e) {
				c.Fail(e, "E_TYPE", "an index that depends on the order of the targets needs a statement of its own")
			}
		})
	})
}

// changed checks that e is a place whose value can change, and notes the
// variable behind it.
func (c *checker) changed(e parser.Expr) {
	switch n := e.(type) {
	case *parser.Name:
		if _, ok := c.vars[n.Id]; ok {
			c.change(c.fn, n.Id)
			return
		}
	case *parser.Attribute:
		t := c.Types[n.Value]
		if c.Fields[n] != nil || t.Proxy() && n.Attr == "value" {
			return
		}
		if t.Class != nil && slices.ContainsFunc(t.Class.Fields, func(f Param) bool { return f.Name == n.Attr }) {
			c.changed(n.Value)
			return
		}
	case *parser.Subscript:
		t := c.Types[n.Value]
		if _, _, array := t.Array(); t.Proxy() {
			return
		} else if array && t.changes() || t.Tuple() || t.Is("algopy.arc4.Tuple") {
			c.changed(n.Value)
			return
		}
	}
	if c.twice(e) { // what a function gives can have a name elsewhere
		return
	}
	c.Fail(e, "E_TYPE", "this value cannot change")
}

// passes notes that a call gives variables to parameters that can change.
type passes struct {
	from, to *Func
	name     string
	at       int
	part     parser.Expr // of the variable, instead of its name
}

// share lets tuples among the operands of a comparison or the arguments of a
// call refer to values that can change, because nobody keeps them.
func (c *checker) share(list ...parser.Expr) {
	for _, e := range list {
		if t, ok := e.(*parser.Tuple); ok {
			if c.shared == nil {
				c.shared = map[parser.Expr]bool{}
			}
			c.shared[t] = true
			c.share(t.Elts...)
		}
	}
}

// pass checks the arguments of a call to a function of the source.
func (c *checker) pass(f *Func, args []parser.Expr) {
	seen := map[string]bool{}
	at, parts := map[string]int{}, map[string]parser.Expr{}
	var fresh []part // without a copy in new values
	var one func(a parser.Expr, i int)
	one = func(a parser.Expr, i int) {
		if t := c.Types[a]; !t.Mutable() {
			return
		}
		switch n := a.(type) {
		case *parser.Tuple:
			for _, x := range n.Elts {
				one(x, i)
			}
		case *parser.Name:
			if seen[n.Id] && !c.twice(a) {
				c.Fail(a, "E_TYPE", "a value that can change cannot be passed twice")
			}
			seen[n.Id], at[n.Id] = true, i
			c.passed = append(c.passed, passes{c.fn, f, n.Id, i, nil})
		default:
			if of := c.root(a); of != "" && c.asserts && !c.Types[a].links() {
				parts[of] = a
				c.passed = append(c.passed, passes{c.fn, f, "", i, a})
				return
			}
			c.copied(a, "passed to a function")
			c.inside(a, func(p part) { // of a new value
				if c.root(p.value) == "" { // the function can change the storage
					c.missing(p)
				}
				fresh = append(fresh, p)
				c.passed = append(c.passed, passes{c.fn, f, "", i, p.value})
			})
		}
	}
	for i, a := range args {
		one(a, i)
	}
	for _, p := range fresh {
		if i, ok := at[c.root(p.value)]; ok { // the same under two names
			c.passed = append(c.passed, passes{c.fn, f, "", i, p.value})
		}
	}
	for of, a := range parts {
		if seen[of] {
			c.copied(a, "passed to a function")
		}
	}
}

// root gives the variable that e is a part of. PuyaPy does not ask for a copy
// of a part in the condition of an assert, and nothing can keep it there.
func (c *checker) root(e parser.Expr) string {
	switch n := e.(type) {
	case *parser.Name:
		return n.Id
	case *parser.Subscript:
		if !c.Types[n.Value].Proxy() {
			return c.root(n.Value)
		}
	case *parser.Attribute:
		if _, state := c.Fields[n]; !state && !c.Types[n.Value].Proxy() && !c.converts(n) {
			return c.root(n.Value)
		}
	}
	return ""
}

// outs finds the parameters whose changes the caller sees.
func (c *checker) outs() {
	for again := true; again; {
		again = false
		for _, f := range c.Functions {
			for i, p := range f.Params {
				if p.Type.Mutable() && c.Changed[f][p.Name] && !slices.Contains(f.Outs, i) {
					f.Outs, again = append(f.Outs, i), true
				}
			}
		}
		for _, o := range c.overrides { // a caller does not know which one runs
			for i, f := range o {
				for _, at := range o[1-i].Outs {
					if name := f.Params[at].Name; !c.Changed[f][name] {
						c.change(f, name)
						again = true
					}
				}
			}
		}
		for _, p := range c.passed {
			if p.part == nil && slices.Contains(p.to.Outs, p.at) && !c.Changed[p.from][p.name] {
				c.change(p.from, p.name)
				again = true
			}
		}
	}
	for _, f := range c.Functions {
		slices.Sort(f.Outs)
	}
	for _, p := range c.passed {
		if p.part != nil && slices.Contains(p.to.Outs, p.at) {
			c.Guard(func() { c.copied(p.part, "passed to a function that changes it") })
		}
	}
}

func (c *checker) change(f *Func, name string) {
	if c.Changed[f] == nil {
		c.Changed[f] = map[string]bool{}
	}
	c.Changed[f][name] = true
}
