package check

import (
	"regexp"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

const kinds = "a class can only be a Contract, an ARC4Contract, a NamedTuple or a Struct so far"

// bases reads what a class of the source is made of.
func (c *checker) bases(k *Class, n *parser.ClassDef) {
	k.module = c.module
	var lists [][]*Class
	var direct []*Class
	for _, e := range n.Bases {
		base, _ := c.entity(e).(*Class)
		switch {
		case base == nil:
			c.Fail(e, syntax.Unsupported, "this base class is not supported yet")
		case base.Name == "typing.NamedTuple" && len(n.Bases) == 1:
			k.Record, k.Def, k.source = true, n, n
			return
		case (base.Name == "algopy.Struct" || base.Name == "algopy.arc4.Struct") && len(n.Bases) == 1:
			k.Struct, k.Base, k.Def, k.source = true, Type{Class: base}, n, n
			return
		case base.Name == "abc.ABC", base.Name == "typing.Protocol" && c.client(n):
			continue // only says that the class can have abstract methods
		case base.Name == "algopy.ARC4Contract":
			lists = append(lists, []*Class{base, base.Base.Class})
		case base.Name == "algopy.Contract", base.Name == "algopy.arc4.ARC4Client":
			lists = append(lists, []*Class{base})
		case base.Contract != nil && base.Order != nil:
			lists = append(lists, base.Order)
		default:
			c.Fail(e, syntax.Unsupported, "%s", kinds)
		}
		direct = append(direct, base)
	}
	if len(direct) == 0 {
		c.Fail(n, syntax.Unsupported, "%s", kinds)
	}
	rest, ok := merge(append(slices.Clone(lists), direct))
	if !ok {
		c.Fail(n, "E_TYPE", "the base classes have no order that suits all of them")
	}
	k.Order = append([]*Class{k}, rest...)
	k.Contract = &Contract{Class: k, Title: n.Name, Def: n, Client: k.has("algopy.arc4.ARC4Client")}
	if k.Contract.Client && (k.has("algopy.Contract")) {
		c.Fail(n, "E_TYPE", "a client only tells how to call a contract")
	}
}

// client reports whether a class only describes the methods of a contract.
func (c *checker) client(n *parser.ClassDef) bool {
	return slices.ContainsFunc(n.Bases, func(e parser.Expr) bool {
		k, _ := c.entity(e).(*Class)
		return k != nil && (k.Name == "algopy.arc4.ARC4Client" || k.Contract != nil && k.Contract.Client)
	})
}

func (k *Class) has(name string) bool {
	return slices.ContainsFunc(k.Order, func(o *Class) bool { return o.Name == name })
}

// merge puts classes in the order of Python: each before its own base classes
// and before those that a list names later.
func merge(lists [][]*Class) (out []*Class, ok bool) {
	for {
		lists = slices.DeleteFunc(lists, func(l []*Class) bool { return len(l) == 0 })
		if len(lists) == 0 {
			return out, true
		}
		at := slices.IndexFunc(lists, func(l []*Class) bool {
			return !slices.ContainsFunc(lists, func(o []*Class) bool { return slices.Contains(o[1:], l[0]) })
		})
		if at < 0 {
			return nil, false
		}
		next := lists[at][0]
		out = append(out, next)
		for i, l := range lists {
			if l[0] == next {
				lists[i] = l[1:]
			}
		}
	}
}

// Plain reports whether a contract has no router.
func (k *Contract) Plain() bool { return k.plain() }

// plain reports whether a contract has its own approval program.
func (k *Class) plain() bool {
	return !k.has("algopy.ARC4Contract") && !k.has("algopy.arc4.ARC4Client")
}

// field finds a member that the ledger keeps, also one of a base class. Its
// type alone counts only if nothing else declares it.
func (k *Class) field(name string) (open *State) {
	for _, s := range k.states() {
		if s.Name == name && (!s.Open || open == nil) {
			if open = s; !s.Open {
				break
			}
		}
	}
	return open
}

func (k *Class) states() (all []*State) {
	for _, o := range k.Order {
		if o.Contract != nil {
			all = append(all, o.Contract.States...)
		}
	}
	return all
}

// contract reads a contract after its base classes.
func (c *checker) contract(k *Class, d *parser.ClassDef) {
	if k.Contract.Def == nil {
		return // read already
	}
	if len(d.DecoratorList)+len(d.TypeParams) > 0 {
		c.Fail(d, syntax.Unsupported, "decorators and type parameters of a class are not supported yet")
	}
	c.classes = append(c.classes, k)
	for _, o := range d.Keywords {
		if c.common(&k.Contract.Options, o) {
			continue
		}
		if o.Arg == "state_totals" {
			k.Contract.Totals = c.totals(o.Value)
			continue
		}
		c.expr(o.Value)
		name, ok := c.Consts[o.Value]
		if o.Arg != "name" || !ok || !name.Known() || !name.Type.Is("builtins.str") {
			c.Fail(o, syntax.Unsupported, "the option %s of a contract is not supported yet", o.Arg)
		}
		k.Contract.Title = name.Text
	}
	for i, s := range d.Body {
		c.Guard(func() {
			switch n := s.(type) {
			case *parser.FunctionDef:
				c.method(k, n, k.plain())
			case *parser.AnnAssign:
				c.declared(k, n)
			case *parser.Pass:
			case *parser.ExprStmt:
				if t := text(n); t != nil {
					if i == 0 {
						k.Contract.Desc = *t // as it is
					}
					return
				}
				if e, ok := n.Value.(*parser.Constant); ok && e.Kind == "Ellipsis" {
					return
				}
				c.Fail(n, syntax.Unsupported, "a class cannot run statements so far")
			default:
				c.Fail(s, syntax.Unsupported, "this statement is not supported in a class yet")
			}
		})
	}
}

// declared reads the type of a member without a value. One without a class
// such as GlobalState is a key of the global state then.
func (c *checker) declared(k *Class, n *parser.AnnAssign) {
	name, ok := n.Target.(*parser.Name)
	if !ok || n.Value != nil {
		c.Fail(n, "E_TYPE", "a class cannot give its members values")
	}
	t := c.annotation(n.Annotation, nil)
	if !c.runs(t) {
		c.Fail(n.Annotation, "E_TYPE", "a member cannot have the type %s", t)
	}
	if k.field(name.Id) != nil {
		c.Fail(n, syntax.Unsupported, "a second declaration of %s is not supported", name.Id)
	}
	c.announce(k, name.Id, n, t)
}

// promise reads self.x: T in a method. It gives a member its type, which it can
// have already.
func (c *checker) promise(n *parser.AnnAssign, t Type) {
	to, ok := n.Target.(*parser.Attribute)
	if ok {
		var self *parser.Name
		self, ok = to.Value.(*parser.Name)
		ok = ok && c.class != nil && c.vars[self.Id].Class == c.class
	}
	if !ok {
		c.Fail(n, "E_TYPE", "only variables and members of self are declared without a value")
	}
	switch s := c.class.field(to.Attr); {
	case s == nil && len(c.class.find(to.Attr)) > 0:
		c.Fail(n, "E_NAME", "%s is already defined", to.Attr)
	case s == nil:
		c.announce(c.class, to.Attr, n, t)
	case !s.Full.equal(t):
		c.Fail(n, "E_TYPE", "%s already has the type %s", to.Attr, s.Full)
	}
}

// announce gives a contract a member without a value.
func (c *checker) announce(k *Class, name string, n *parser.AnnAssign, t Type) {
	s := &State{Name: name, Key: name, Text: true, Full: t, Type: t, Scope: "global", Def: n.Target, Proxy: t.Proxy(), Open: true}
	if !s.Proxy {
		c.element(n.Annotation, t)
	} else if s.Type = c.Bytes; len(t.Args) > 0 {
		s.Type = t.Args[len(t.Args)-1]
	}
	k.Contract.States = append(k.Contract.States, s)
}

// override checks a method against those that it takes the place of.
func (c *checker) override(f *Func, name string) {
	for _, o := range f.Class.Order[1:] {
		list := o.Members[name]
		if len(list) == 0 || !list[0].User || name == "__init__" {
			continue
		}
		b := list[0]
		if !f.Alike(b) {
			if c.ignores(f.Def) { // a call that does not know this fails, see dispatch
				continue
			}
			c.Fail(f.Def, "E_TYPE", "%s needs the parameters and the result that it has in %s, or the comment # type: ignore[override]", name, o.Name)
		}
		c.overrides = append(c.overrides, [2]*Func{f, b})
	}
}

// Alike reports whether a method can take the place of another one.
func (f *Func) Alike(b *Func) bool {
	return b.Result.equal(f.Result) && slices.EqualFunc(f.Params, b.Params, func(p, q Param) bool {
		return p.Type.equal(q.Type) && p.Position == q.Position && (p.Position || p.Name == q.Name)
	})
}

var ignored = regexp.MustCompile(`#\s*type:\s*ignore(\s*$|\s*#|\[[^\]]*\boverride\b[^\]]*\])`)

// ignores reports whether the source tells that a method has other parameters
// on purpose, with the comment that mypy and so PuyaPy need there.
func (c *checker) ignores(d *parser.FunctionDef) bool {
	line, _, _ := strings.Cut(string(c.File.Text[c.File.Start(d):]), "\n")
	return ignored.MatchString(line)
}

// marks takes the decorators away that only tell readers something.
func (c *checker) marks(f *Func, d *parser.FunctionDef) (rest []parser.Expr) {
	for _, e := range d.DecoratorList {
		list, _ := c.entity(e).([]*Func)
		switch {
		case len(list) > 0 && list[0].Name == "typing.override":
		case len(list) > 0 && list[0].Name == "abc.abstractmethod":
			f.Abstract = true
		default:
			rest = append(rest, e)
		}
	}
	return rest
}

// empty reports whether a function has no body of its own.
func empty(d *parser.FunctionDef) bool {
	for i, s := range d.Body {
		switch n := s.(type) {
		case *parser.Pass:
		case *parser.ExprStmt:
			if k, ok := n.Value.(*parser.Constant); !ok || k.Kind != "Ellipsis" && (i > 0 || k.Kind != "str") {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// Router is the name of the approval program that an ARC4Contract inherits.
const Router = "algopy.ARC4Contract.approval_program"

// Next finds the method that super() of a class means in a contract.
func (k *Contract) Next(of *Class, name string) *Func {
	for _, o := range k.Order[slices.Index(k.Order, of)+1:] {
		if f := o.Members[name]; len(f) > 0 {
			return f[0]
		}
	}
	return nil
}

// Of finds the method that a call on self means in a contract.
func (k *Contract) Of(name string) *Func {
	if f := k.find(name); len(f) > 0 {
		return f[0]
	}
	return nil
}

// inherited checks super().name(...) and Base.name(self, ...). It returns nil
// for every other call.
func (c *checker) inherited(n *parser.Call, a *parser.Attribute) *Func {
	if c.class == nil || c.fn == nil || !c.fn.Self {
		return nil
	}
	var f []*Func
	call := n
	if s, ok := a.Value.(*parser.Call); ok {
		k, _ := c.entity(s.Func).(*Class)
		if k == nil || k.Name != "builtins.super" {
			return nil
		}
		if len(s.Args)+len(s.Keywords) > 0 {
			c.Fail(s, "E_TYPE", "super takes no arguments here")
		}
		if a.Attr == "__init__" && c.fn.Def.Name == "__init__" || a.Attr != "__init__" {
			f = c.class.after(c.class, a.Attr)
		}
		if f == nil && a.Attr == "__init__" { // that of Python itself
			f = []*Func{{Name: "object.__init__", Class: c.class}}
		} else if f == nil && a.Attr == "approval_program" && !c.class.plain() {
			f = []*Func{{Name: Router, Class: c.class, Result: c.builtin("bool")}}
		}
	} else {
		k, _ := c.entity(a.Value).(*Class)
		if k == nil || k.Order == nil {
			return nil
		}
		if !slices.Contains(c.class.Order, k) {
			c.Fail(a.Value, "E_TYPE", "%s is no base class of %s", k.Name, c.class.Name)
		}
		f = k.find(a.Attr)
		self, ok := (*parser.Name)(nil), false
		if len(n.Args) > 0 {
			self, ok = n.Args[0].(*parser.Name)
		}
		if !ok || c.vars[self.Id].Class != c.class {
			c.Fail(n, "E_TYPE", "the first argument has to be self")
		}
		call = &parser.Call{P: n.P, Func: n.Func, Args: n.Args[1:], Keywords: n.Keywords}
		c.Exact[n] = true
	}
	if len(f) == 0 {
		c.Fail(a, "E_NAME", "no base class has the method %s", a.Attr)
	}
	if f[0].Abstract {
		c.Fail(a, "E_TYPE", "%s has no body in %s", a.Attr, f[0].Class.Name)
	}
	c.share(call.Args...)
	c.choose(call, f, map[string]Type{})
	c.Calls[Op{n, 0}], c.Args[n] = f[0], c.Args[call]
	if !c.Exact[n] {
		c.Super[n] = c.class
	}
	c.pass(f[0], c.Args[n])
	return f[0]
}

func (k *Class) after(of *Class, name string) []*Func {
	for _, o := range k.Order[slices.Index(k.Order, of)+1:] {
		if f := o.Members[name]; len(f) > 0 {
			return f
		}
	}
	return nil
}

// finish puts a contract and its base classes together for the lowering, unless
// it still needs a derived class.
func (c *checker) finish(k *Class) *Contract {
	all := *k.Contract
	all.States, all.Methods = nil, nil
	seen := map[string]bool{}
	for _, o := range k.Order {
		for _, list := range o.Members {
			f := k.find(list[0].name())
			if f[0].Abstract {
				return nil
			}
		}
		if o.Contract == nil {
			continue
		}
		if o != k { // methods of base classes keep their slots, but the version is not inherited
			all.Keep = append(slices.Clone(all.Keep), o.Contract.Keep...)
		}
		for _, m := range o.Contract.Methods {
			if k.find(m.name())[0] == m.Func {
				all.Methods = append(all.Methods, m)
			}
		}
		for _, s := range o.Contract.States {
			if len(k.find(s.Name)) > 0 {
				c.Fail(k.Contract.Def, "E_NAME", "%s is a method and a value", s.Name)
			}
			if !seen[s.Name] {
				seen[s.Name] = true
				all.States = append(all.States, s)
				continue
			}
			i := slices.IndexFunc(all.States, func(x *State) bool { return x.Name == s.Name })
			switch old := all.States[i]; {
			case !old.Full.equal(s.Full) || !old.Open && !s.Open && s.Proxy:
				c.Fail(k.Contract.Def, "E_NAME", "%s is declared twice", s.Name)
			case old.Open:
				all.States[i] = s
			}
		}
	}
	all.States = slices.DeleteFunc(all.States, func(s *State) bool { return s.Open && s.Proxy })
	one := func(name string) *Func {
		if f := k.find(name); len(f) > 0 {
			return f[0]
		}
		return nil
	}
	all.Init, all.Clear, all.Approval = one("__init__"), one("clear_state_program"), one("approval_program")
	if k.plain() && (all.Clear == nil || all.Approval == nil) {
		return nil // like an abstract class
	}
	return &all
}

// name is the name of a member without its class.
func (f *Func) name() string { return f.Name[strings.LastIndex(f.Name, ".")+1:] }
