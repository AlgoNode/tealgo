// Package check resolves the names and types of an Algorand Python module. It
// knows algopy from its own declarations in the directory decl, which are
// Python too, and never runs any Python.
package check

import (
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/tamnd/gopapy/parser"
)

// Info is all that lowering needs to know about a module.
type Info struct {
	*syntax.Reporter
	Contracts  []*Contract
	Signatures []*Signature
	Templates  map[*parser.Call]*Template
	Functions  []*Func               // all of the source
	Types      map[parser.Expr]Type  // of each value
	Consts     map[parser.Expr]Const // the values that Python computes
	Calls      map[Op]*Func          // the function behind a call or an operator
	Fixed      map[Op]Const          // comparisons of constants in a chain
	Fields     map[parser.Expr]*State
	Args       map[*parser.Call][]parser.Expr // in the order of the parameters, nil for a default
	Rest       map[*parser.BoolOp][]parser.Expr
	Patterns   map[parser.Pattern]parser.Expr // the value behind a class in a case
	Locals     map[*Func][]Local
	Inner      map[Var]*Inner
	Typed      map[*parser.Call]*Typed
	Embedded   map[*Class]*Contract
	Super      map[*parser.Call]*Class   // calls of super() by the class that has them
	Exact      map[*parser.Call]bool     // calls that name the class of the method
	Changed    map[*Func]map[string]bool // variables whose value changes in place
	Replaced   map[*Func]map[string]bool // parameters that get another value
	known
	Word64 Type // UInt64
	Bytes  Type
}

// Tuple is the class of tuples.
func (i *Info) Tuple() *Class { return library()["builtins"].names["tuple"].(*Class) }

// Bool is the class bool of Python.
func (i *Info) Bool() *Class { return library()["builtins"].names["bool"].(*Class) }

// Classes of the declarations that the lowering makes values of.
type known struct {
	Sent    *Class // an inner call of an application
	Holds   *Class // the programs of a contract
	Dynamic *Class // DynamicBytes
}

// Local is a variable of a function. The first are its parameters.
type Local struct {
	Name string
	Type Type
}

// Op is one operation of a node. At counts the comparisons of a chain.
type Op struct {
	Node any
	At   int
}

type checker struct {
	*Info
	module   *module
	library  map[string]*module
	declares bool // reads our own declarations

	class *Class // of the function being checked
	fn    *Func
	vars  map[string]Type
	loops int

	main      func() // reads the source itself, once
	loader    Loader
	loaded    map[string]*module
	order     []*module      // all sources in the order of their text
	classes   []*Class       // the contracts, each after its base classes
	overrides [][2]*Func     // methods and those that they take the place of
	named     []named        // imports to look at when all is read
	typing    bool           // the names are only for the types
	scope     map[string]any // imports of the function

	moved    [][2]string     // inner transactions of one assignment, to and from
	embedded map[*Class]bool // contracts whose programs others hold
	direct   parser.Expr     // of a typed call, a tuple whose parts can be a choice between constants
	seconds  []parser.Expr   // that give an array a second name, see references
	defaults []*Func         // for arguments, see computes
	computed int             // bytes of constants, see fits

	passed  []passes
	asserts bool                 // in the condition of an assert
	checked map[*Func]bool       // whose bodies are read
	shared  map[parser.Expr]bool // tuples that can refer to a value that can change
	parts   map[any]part         // of new values that have the first one without a copy
}

func newInfo(f *syntax.File) *Info {
	return &Info{Reporter: &syntax.Reporter{File: f}, Types: map[parser.Expr]Type{}, Consts: map[parser.Expr]Const{}, Calls: map[Op]*Func{}, Fixed: map[Op]Const{},
		Fields: map[parser.Expr]*State{}, Args: map[*parser.Call][]parser.Expr{}, Templates: map[*parser.Call]*Template{}, Rest: map[*parser.BoolOp][]parser.Expr{},
		Patterns: map[parser.Pattern]parser.Expr{}, Locals: map[*Func][]Local{}, Inner: map[Var]*Inner{}, Typed: map[*parser.Call]*Typed{}, Embedded: map[*Class]*Contract{}, Super: map[*parser.Call]*Class{}, Exact: map[*parser.Call]bool{}, Changed: map[*Func]map[string]bool{}, Replaced: map[*Func]map[string]bool{}}
}

// Module checks one source without imports of others.
func Module(f *syntax.File) (*Info, error) { return Program(f, "", false, nil) }

// Program checks a source and all that it imports. The full name of the
// source tells which package it belongs to.
func Program(f *syntax.File, full string, pack bool, loader Loader) (*Info, error) {
	info := newInfo(f)
	c := &checker{Info: info, library: library(), loader: loader, loaded: map[string]*module{}, embedded: map[*Class]bool{}, checked: map[*Func]bool{}}
	c.Word64.Class = c.library["algopy"].names["UInt64"].(*Class)
	c.Bytes.Class = c.library["algopy"].names["Bytes"].(*Class)
	c.Sent, c.Holds, c.Dynamic = c.library["algopy.itxn"].names["ApplicationCallInnerTransaction"].(*Class), c.library["algopy"].names["CompiledContract"].(*Class), c.library["algopy.arc4"].names["DynamicBytes"].(*Class)
	main := c.enter(full, pack)
	read := false
	c.main = func() { // again inside of itself if modules import each other
		if !read {
			read = true
			c.within(main, func() { c.tops(f.Body) })
		}
	}
	if i := strings.LastIndex(full, "."); i > 0 && loader != nil {
		c.Guard(func() { c.load(avm.Span{}, full) }) // the packages around it, which can read the source
	}
	c.main()
	for _, m := range c.order {
		c.within(m, c.declare)
	}
	c.settle()
	for _, k := range c.classes { // state first, because every method can use it
		if init := k.Contract.Init; init != nil && !init.Abstract {
			c.within(k.module, func() { c.body(init) })
		}
	}
	for _, f := range append(slices.Clone(c.Functions), c.defaults...) {
		if f.Def.Name != "__init__" && !f.Abstract {
			c.within(f.module, func() { c.body(f) })
		}
	}
	for _, t := range c.Typed {
		c.Guard(func() { c.values(t) })
	}
	c.outs()
	c.references()
	c.inners()
	for _, k := range c.classes {
		if k.Contract.Client || k.module != main && !c.embedded[k] {
			continue
		}
		c.Guard(func() {
			all := c.finish(k)
			if all == nil && c.embedded[k] {
				c.Fail(k.Contract.Def, "E_TYPE", "%s has no programs, because it is abstract", k.Name)
			} else if all == nil {
				return
			}
			if c.Embedded[k] = all; k.module == main {
				c.Contracts = append(c.Contracts, all)
			}
		})
	}
	info.Signatures = slices.DeleteFunc(info.Signatures, func(s *Signature) bool { return s.module != main })
	return info, c.Failures()
}

// body checks a function with its own variables.
func (c *checker) body(f *Func) {
	if c.checked[f] {
		return
	}
	c.checked[f] = true
	c.class, c.fn, c.vars, c.loops, c.scope = f.Class, f, map[string]Type{}, 0, map[string]any{}
	defer func() { c.vars, c.fn, c.scope = nil, nil, nil }()
	if f.Self {
		all := slices.Concat(f.Def.Args.PosOnly, f.Def.Args.Args)
		c.vars[all[0].Name] = Type{Class: f.Class}
	}
	for _, p := range f.Params {
		c.local(p.Name, p.Type)
	}
	c.stmts(f.Def.Body)
}

// later checks the methods that give a member of a contract its first value,
// because a method that reads it can stand in front of them.
func (c *checker) later(k *Class, name string) *State {
	for _, f := range c.Functions {
		if f.Class == nil || !f.Self || f.Abstract || c.checked[f] || !slices.Contains(k.Order, f.Class) || !assigns(f.Def.Body, slices.Concat(f.Def.Args.PosOnly, f.Def.Args.Args)[0].Name, name) {
			continue
		}
		class, loops, moved, asserts := c.class, c.loops, c.moved, c.asserts
		c.asserts = false
		c.within(f.module, func() { c.body(f) })
		c.class, c.loops, c.moved, c.asserts = class, loops, moved, asserts
		if s := k.field(name); s != nil {
			return s
		}
	}
	return nil
}

// assigns reports whether statements assign to self.name.
func assigns(list []parser.Stmt, self, name string) bool {
	to := func(e parser.Expr) bool {
		list := []parser.Expr{e}
		if t, ok := e.(*parser.Tuple); ok {
			list = t.Elts
		}
		return slices.ContainsFunc(list, func(e parser.Expr) bool {
			a, ok := e.(*parser.Attribute)
			if !ok || a.Attr != name {
				return false
			}
			of, ok := a.Value.(*parser.Name)
			return ok && of.Id == self
		})
	}
	return slices.ContainsFunc(list, func(s parser.Stmt) bool {
		switch n := s.(type) {
		case *parser.Assign:
			return slices.ContainsFunc(n.Targets, to)
		case *parser.AnnAssign:
			return to(n.Target)
		case *parser.If:
			return assigns(n.Body, self, name) || assigns(n.Orelse, self, name)
		case *parser.While:
			return assigns(n.Body, self, name) || assigns(n.Orelse, self, name)
		case *parser.For:
			return assigns(n.Body, self, name) || assigns(n.Orelse, self, name)
		case *parser.Match:
			return slices.ContainsFunc(n.Cases, func(m *parser.MatchCase) bool { return assigns(m.Body, self, name) })
		}
		return false
	})
}

func (c *checker) local(name string, t Type) {
	c.vars[name] = t
	c.Locals[c.fn] = append(c.Locals[c.fn], Local{name, t})
}

func (c *checker) stmts(list []parser.Stmt) {
	for i, s := range list {
		if i == 0 && text(s) != nil {
			continue
		}
		c.Guard(func() { c.stmt(s) })
	}
}

func (c *checker) stmt(s parser.Stmt) {
	switch n := s.(type) {
	case *parser.Assign:
		t := c.stored(n.Value, n.Targets)
		for _, to := range n.Targets {
			c.assign(to, t, n.Value)
		}
		c.ordered(n.Targets)
		c.whole(n.Value)
	case *parser.AnnAssign:
		t := c.annotation(n.Annotation, nil)
		if !c.runs(t) && !t.Flows() {
			c.Fail(n.Annotation, "E_TYPE", "a variable cannot have the type %s", t)
		}
		if name, ok := n.Target.(*parser.Name); ok && n.Value == nil {
			if old, known := c.vars[name.Id]; known && !old.equal(t) {
				c.Fail(n, "E_TYPE", "%s already has the type %s", name.Id, old)
			} else if !known {
				c.variable(name, t)
			}
			return
		} else if n.Value == nil {
			c.promise(n, t)
			return
		}
		if got := c.stored(n.Value, []parser.Expr{n.Target}); !t.accepts(got, map[string]Type{}) {
			c.Fail(n.Value, "E_TYPE", "want %s, got %s", t, got)
		}
		c.assign(n.Target, t, n.Value)
		c.whole(n.Value)
	case *parser.AugAssign:
		t := c.expr(n.Target)
		if _, ok := c.Consts[n.Target]; ok {
			c.Fail(n, "E_TYPE", "a constant cannot change")
		}
		c.place(n.Target)
		if t.Tuple() {
			c.Fail(n, "E_TYPE", "a tuple cannot change")
		}
		if t.Mutable() { // like extend
			c.changed(n.Target)
		}
		got := c.binary(n, n.Op, n.Target, n.Value)
		if r := c.Types[n.Value]; t.Is("algopy.FixedBytes") && strings.HasPrefix(n.Op, "Bit") && (r.Is("algopy.Bytes") || r.Is("builtins.bytes")) {
			if k, ok := c.Consts[n.Value]; ok && uint64(len(k.Text)) != t.Args[0].Size {
				c.Fail(n.Value, "E_TYPE", "want %d bytes, got %d", t.Args[0].Size, len(k.Text))
			}
			got = t // the lowering checks the length
		}
		if !t.accepts(got, nil) {
			c.Fail(n, "E_TYPE", "the result is %s, not %s", got, t)
		}
	case *parser.ExprStmt:
		if t := c.expr(n.Value); t.Class == nil && len(t.Args) > 0 {
			c.Fail(n.Value, "E_TYPE", "a value that is %s", t)
		}
		c.brief(n.Value)
	case *parser.Return:
		got := Type{}
		if n.Value != nil {
			got = c.expr(n.Value)
			c.whole(n.Value)
			if got.links() && c.borrows(n.Value) {
				c.twice(n.Value)
			}
		}
		switch want := c.fn.Result; {
		case want.Is("builtins.Never"):
			c.Fail(n, "E_TYPE", "%s never returns", c.fn.Def.Name)
		case want.Class == nil && got.Class != nil || want.Class != nil && got.Class == nil || want.Class != nil && !want.accepts(got, nil):
			c.Fail(n, "E_TYPE", "want a result of type %s, got %s", want, got)
		}
	case *parser.Assert:
		c.asserts = true
		c.test(n.Test)
		c.brief(n.Test)
		c.asserts = false
		if n.Msg != nil {
			if t := c.expr(n.Msg); !t.Is("builtins.str") || !c.Consts[n.Msg].Known() {
				c.Fail(n.Msg, "E_TYPE", "the message must be a constant str")
			}
		}
	case *parser.If:
		c.test(n.Test)
		c.whole(n.Test)
		c.stmts(n.Body)
		c.stmts(n.Orelse)
	case *parser.While:
		c.test(n.Test)
		c.whole(n.Test)
		c.loop(n.Body, n.Orelse)
	case *parser.For:
		t := c.iterable(n.Iter)
		c.whole(n.Iter)
		c.turn(n.Target)
		c.assign(n.Target, t, n.Iter)
		c.loop(n.Body, n.Orelse)
	case *parser.Match:
		c.match(n)
	case *parser.Break, *parser.Continue:
		if c.loops == 0 {
			c.Fail(s, "E_FLOW", "there is no loop to leave")
		}
	case *parser.Delete:
		for _, e := range n.Targets {
			c.expr(e)
			if !c.kept(e) {
				c.Fail(e, "E_TYPE", "only the value of a state or a box can be deleted")
			}
		}
	case *parser.Pass:
	case *parser.FunctionDef, *parser.ClassDef, *parser.AsyncFunctionDef:
		c.Fail(s, "E_TYPE", "a function cannot declare functions or classes")
	case *parser.Raise, *parser.Try, *parser.TryStar:
		c.Fail(s, "E_TYPE", "a program cannot catch errors, use assert or op.err()")
	case *parser.Import:
		for _, a := range n.Names {
			c.imports(a)
		}
	case *parser.ImportFrom:
		c.importsFrom(n)
	default:
		c.Fail(s, "E_TYPE", "this statement has no meaning in a contract")
	}
}

// turn checks the target of a loop.
func (c *checker) turn(e parser.Expr) {
	switch n := e.(type) {
	case *parser.Name:
	case *parser.Tuple:
		for _, x := range n.Elts {
			c.turn(x)
		}
	default:
		c.Fail(e, "E_TYPE", "a loop can only assign to variables")
	}
}

func (c *checker) loop(body, other []parser.Stmt) {
	c.loops++
	c.stmts(body)
	c.loops--
	c.stmts(other)
}

// iterable finds the type of the items that a for loop takes from e.
func (c *checker) iterable(e parser.Expr) Type {
	call, ok := e.(*parser.Call)
	if ok {
		k, _ := c.entity(call.Func).(*Class)
		switch {
		case k == nil:
		case k.Name == "algopy.urange":
			c.choose(call, k.Members["__init__"], map[string]Type{})
			c.Types[e] = Type{Class: k}
			return c.Word64
		case (k.Name == "algopy.uenumerate" || k.Name == "builtins.reversed") && len(call.Args) == 1 && len(call.Keywords) == 0:
			item := c.iterable(call.Args[0])
			if k.Name == "algopy.uenumerate" {
				item = Type{Class: c.builtin("tuple").Class, Args: []Type{c.Word64, item}}
			}
			c.Calls[Op{call, 0}], c.Types[e] = k.Members["__init__"][0], Type{Class: k}
			return item
		}
	}
	t := c.expr(e)
	switch {
	case t.Is("algopy.Bytes"):
		return t
	case t.Is("algopy.FixedBytes"):
		return c.Bytes
	case t.list().Class != nil:
		of, _, _ := t.Array()
		if of.Mutable() {
			c.Fail(e, "E_TYPE", "a loop cannot go over elements that can change, use urange and an index")
		}
		return of
	case t.Tuple() && len(t.Parts()) > 0 && c.runs(t):
		item := t.Parts()[0]
		for _, p := range t.Parts()[1:] {
			if item = c.Common(item, p); item.Class == nil {
				c.Fail(e, "E_TYPE", "the parts of %s have no type in common", t)
			}
		}
		return item
	}
	c.Fail(e, "E_TYPE", "a loop cannot go over %s", t)
	return Type{}
}

// match checks the statement of that name. Each case is a value of the same
// type as the subject.
func (c *checker) match(n *parser.Match) {
	t := c.expr(n.Subject)
	if !c.runs(t) || t.Tuple() {
		c.Fail(n.Subject, "E_TYPE", "match cannot decide about %s", t)
	}
	last := false
	for _, k := range n.Cases {
		c.Guard(func() {
			if last {
				c.Fail(k.Pattern, "E_FLOW", "an earlier case takes all values")
			}
			if k.Guard != nil {
				c.Fail(k.Guard, "E_TYPE", "a case cannot have a condition")
			}
			if as, ok := k.Pattern.(*parser.MatchAs); ok && as.Pattern == nil && as.Name == "" {
				last = true
				return
			}
			list := []parser.Pattern{k.Pattern}
			if or, ok := k.Pattern.(*parser.MatchOr); ok {
				list = or.Patterns
			}
			for _, p := range list {
				e := c.pattern(p)
				c.Patterns[p] = e
				got := c.expr(e)
				if k, constant := c.Consts[e]; constant && !k.Known() {
					c.Fail(p, "E_TYPE", "a case needs one value")
				} else if !got.equal(t) && !(constant && c.stands(t, got)) {
					c.Fail(p, "E_TYPE", "want a case of type %s, got %s", t, got)
				} else if constant && t.Is("algopy.FixedBytes") && uint64(len(k.Text)) != t.Args[0].Size {
					c.Fail(p, "E_TYPE", "want %d bytes, got %d", t.Args[0].Size, len(k.Text))
				}
			}
		})
		c.stmts(k.Body)
	}
}

// stands reports whether a constant of Python can be a case for values of type
// t. These are the constants that == takes, and those that make such a value.
func (c *checker) stands(t, got Type) bool {
	switch {
	case t.Is("builtins.bool"):
		return false
	case t.Is("algopy.arc4.UFixedNxM"), t.Is("algopy.arc4.BigUFixedNxM"):
		return got.Is("builtins.str")
	case t.Is("algopy.arc4.DynamicBytes"):
		return got.Is("builtins.bytes")
	case t.Is("algopy.arc4.Bool"):
		return got.Is("builtins.bool")
	}
	return got.Python() && c.Operator("eq", t, got) != nil
}

// pattern reads a pattern as the value that it stands for.
func (c *checker) pattern(p parser.Pattern) parser.Expr {
	switch n := p.(type) {
	case *parser.MatchValue:
		return n.Value
	case *parser.MatchSingleton:
		kind := "None"
		if on, ok := n.Value.(bool); ok {
			kind = map[bool]string{true: "True", false: "False"}[on]
		}
		return &parser.Constant{P: n.P, Kind: kind}
	case *parser.MatchClass:
		call := &parser.Call{P: n.P, Func: n.Cls}
		for _, a := range n.Patterns {
			call.Args = append(call.Args, c.pattern(a))
		}
		if len(n.KwdAttrs) > 0 {
			c.Fail(p, "E_TYPE", "a case cannot name the attributes of a value")
		}
		return call
	}
	c.Fail(p, "E_TYPE", "a case can only be a value, several values with |, or _")
	return nil
}

// kept reports whether e stands for one value in the storage.
func (c *checker) kept(e parser.Expr) bool {
	switch n := e.(type) {
	case *parser.Attribute:
		s := c.Fields[n]
		return s != nil && !s.Proxy || n.Attr == "value" && c.Types[n.Value].Proxy()
	case *parser.Subscript:
		return c.Types[n.Value].Proxy()
	}
	return false
}

// place checks that something can be assigned to an expression.
func (c *checker) place(e parser.Expr) {
	switch n := e.(type) {
	case *parser.Name:
		if t := c.vars[n.Id]; t.Class != nil && t.Class.Contract != nil {
			c.Fail(e, "E_TYPE", "%s cannot be assigned", n.Id)
		}
		return
	case *parser.Attribute:
		if t := c.Types[n.Value]; t.Class != nil && t.Class.Struct {
			if t.Class.Frozen {
				c.Fail(e, "E_TYPE", "the fields of %s are frozen", t)
			}
			c.changed(n.Value)
			return
		}
	case *parser.Subscript:
		t := c.Types[n.Value]
		if _, _, array := t.Array(); array && t.changes() {
			c.changed(n.Value)
			return
		}
	}
	if !c.kept(e) {
		c.Fail(e, "E_TYPE", "this cannot be assigned")
	}
}

// stored checks a value that is about to be assigned.
func (c *checker) stored(value parser.Expr, to []parser.Expr) Type {
	t := c.expr(value)
	if c.keeps(value, t, to) {
		return t
	}
	switch {
	case t.Class == nil && len(t.Args) > 0:
		c.Fail(value, "E_TYPE", "a value that is %s", t)
	case !c.runs(t) && (t.Python() || t.Tuple()):
		c.Fail(value, "E_TYPE", "a Python %s cannot be stored, use a type of algopy", t)
	case !c.runs(t):
		c.Fail(value, "E_TYPE", "this is no value")
	case t.Proxy() && len(to) > 1:
		c.Fail(value, syntax.Unsupported, "a %s cannot have several names yet", t)
	}
	if c.copied(value, "assigned"); len(to) > 1 {
		c.twice(value)
	}
	return t
}

// variable declares a name of a function.
func (c *checker) variable(n *parser.Name, t Type) {
	if n.Id == "_" {
		c.Fail(n, "E_NAME", "_ cannot be the name of a variable")
	}
	c.local(n.Id, t)
}

func (c *checker) assign(to parser.Expr, t Type, value parser.Expr) {
	switch n := to.(type) {
	case *parser.Name:
		if _, known := c.vars[n.Id]; !known {
			c.variable(n, t)
		} else if c.Replaced[c.fn] == nil {
			c.Replaced[c.fn] = map[string]bool{n.Id: true}
		} else {
			c.Replaced[c.fn][n.Id] = true
		}
	case *parser.Tuple:
		if !t.Tuple() || len(t.Parts()) != len(n.Elts) {
			c.Fail(to, "E_TYPE", "%s has not %d parts", t, len(n.Elts))
		}
		if _, call := value.(*parser.Call); t.Mutable() && !call && !c.converts(value) && !(t.links() && (!c.refers(value) || c.twice(value))) {
			c.Fail(value, "E_TYPE", "a tuple with a value that can change cannot be unpacked, use an index")
		}
		for i, e := range n.Elts {
			if _, star := e.(*parser.Starred); star {
				c.Fail(e, "E_TYPE", "a target cannot have a star")
			}
			c.assign(e, t.Parts()[i], value)
		}
		c.Types[to] = t
		return
	case *parser.Attribute:
		if self, ok := n.Value.(*parser.Name); ok && c.class != nil && c.vars[self.Id].Class == c.class {
			switch s := c.class.field(n.Attr); {
			case s == nil:
				c.state(n, t, value)
			case s.Open && s.Proxy:
				if !s.Full.equal(t) {
					c.Fail(value, "E_TYPE", "want %s, got %s", s.Full, t)
				}
				c.state(n, t, value)
			}
		}
	}
	if want := c.expr(to); !want.accepts(t, map[string]Type{}) {
		c.Fail(value, "E_TYPE", "want %s, got %s", want, t)
	}
	if s := c.Fields[to]; s == nil || !s.Proxy {
		c.place(to)
	} else if s.Def != value {
		c.Fail(to, syntax.Unsupported, "%s cannot be replaced", s.Name)
	}
}
