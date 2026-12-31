package check

import (
	"slices"

	"github.com/AlgoNode/tealgo/algopy/syntax"
	"github.com/tamnd/gopapy/parser"
)

// A ReferenceArray is a value as long as only one name has it. Arrays that can
// have a second name at some time are Shared: their values are places in
// scratch. The two forms cannot meet in one variable, parameter or result, so
// all that can hold the same array get the same form.

// links reports whether a value of type t can change only through references,
// so that a second name for it needs no copy.
func (t Type) links() bool {
	if !t.Tuple() {
		return t.Is("algopy.ReferenceArray")
	}
	return t.refs() && !slices.ContainsFunc(t.Parts(), func(p Type) bool { return p.Mutable() && !p.links() })
}

// refs reports whether a value of type t has a ReferenceArray.
func (t Type) refs() bool {
	return t.Is("algopy.ReferenceArray") || t.Tuple() && slices.ContainsFunc(t.Parts(), Type.refs)
}

// Common is t for a value that gets several names.
func (t Type) Common() Type {
	t.Shared = t.refs()
	return t
}

// borrows reports whether the caller of the function has a name for e too.
func (c *checker) borrows(e parser.Expr) bool {
	switch n := e.(type) {
	case *parser.Name:
		return slices.ContainsFunc(c.fn.Params, func(p Param) bool { return p.Name == n.Id })
	case *parser.IfExp:
		return c.borrows(n.Body) || c.borrows(n.OrElse)
	case *parser.BoolOp:
		return slices.ContainsFunc(n.Values, c.borrows)
	case *parser.Subscript:
		return c.borrows(n.Value)
	case *parser.Attribute:
		return c.borrows(n.Value)
	}
	return false
}

// holder is a variable or a parameter of a function in sharing.
type holder struct {
	of   *Func
	name string
}

// sharing joins expressions, variables and the results of functions that can
// have the same array.
type sharing struct {
	*checker
	up     map[any]any
	second map[any]bool // groups with an array that has two names
}

func (g *sharing) find(x any) any {
	for g.up[x] != nil {
		x = g.up[x]
	}
	return x
}

func (g *sharing) join(x, y any) {
	if x, y = g.find(x), g.find(y); x != y {
		g.up[x], g.second[y] = y, g.second[x] || g.second[y]
	}
}

func (g *sharing) mark(x any) { g.second[g.find(x)] = true }

// fresh reports whether a call makes a new array, which has the cheap form
// until something takes it.
func (c *checker) fresh(e parser.Expr) bool {
	_, ok := e.(*parser.Call)
	f := c.Calls[Op{e, 0}]
	return ok && !c.Types[e].Tuple() && (f == nil || !f.User)
}

// flow joins what a statement assigns to with the value.
func (g *sharing) flow(f *Func, to, value parser.Expr) {
	if n, ok := to.(*parser.Tuple); ok {
		for _, x := range n.Elts {
			g.flow(f, x, value)
		}
	} else if name, ok := to.(*parser.Name); ok && g.Types[to].refs() {
		g.join(holder{f, name.Id}, value)
	}
}

// references finds the arrays that can have two names, and marks the types of
// all that can hold them.
func (c *checker) references() {
	g := &sharing{c, map[any]any{}, map[any]bool{}}
	all := append(slices.Clone(c.Functions), c.defaults...)
	for _, f := range all {
		c.Guard(func() { g.body(f) })
	}
	for _, o := range c.overrides {
		g.join(o[0], o[1])
		for i, p := range o[0].Params {
			g.join(holder{o[0], p.Name}, holder{o[1], o[1].Params[i].Name})
		}
	}
	for _, e := range c.seconds {
		g.mark(e)
	}
	shared := func(x any, t *Type) bool {
		if t.refs() && g.second[g.find(x)] {
			t.Shared = true
		}
		return t.Shared
	}
	for e, t := range c.Types {
		if !c.fresh(e) && shared(e, &t) {
			c.Types[e] = t
		}
	}
	for _, f := range all {
		shared(f, &f.Result)
		f.Params = slices.Clone(f.Params)
		for i := range f.Params {
			if shared(holder{f, f.Params[i].Name}, &f.Params[i].Type) && f.Params[i].Type.links() {
				f.Outs = slices.DeleteFunc(f.Outs, func(at int) bool { return at == i }) // the caller has the place
			}
		}
		for i := range c.Locals[f] {
			shared(holder{f, c.Locals[f][i].Name}, &c.Locals[f][i].Type)
		}
	}
}

func (g *sharing) body(f *Func) {
	returns := false
	syntax.Walk(f.Def.Body, func(node any) {
		e, _ := node.(parser.Expr)
		held := e != nil && g.Types[e].refs()
		with := func(list ...parser.Expr) {
			for _, x := range list {
				if held && x != nil && g.Types[x].refs() {
					g.join(e, x)
				}
			}
		}
		switch n := node.(type) {
		case *parser.Name:
			if held {
				g.join(e, holder{f, n.Id})
			}
		case *parser.IfExp:
			with(n.Body, n.OrElse)
		case *parser.BoolOp:
			with(n.Values...)
		case *parser.Tuple:
			with(n.Elts...)
		case *parser.Subscript:
			with(n.Value)
		case *parser.Attribute:
			with(n.Value)
		case *parser.NamedExpr:
			with(n.Value)
			g.flow(f, n.Target, n.Value)
		case *parser.Call:
			to := g.Calls[Op{n, 0}]
			if to != nil && to.User {
				g.join(e, to)
				for i, a := range g.Args[n] {
					if g.Types[a].refs() {
						g.join(a, holder{to, to.Params[i].Name})
					}
				}
			} else if held && !g.fresh(n) { // makes a tuple
				with(append(slices.Clone(n.Args), g.Args[n]...)...)
			}
		case *parser.Assign:
			for _, to := range n.Targets {
				g.flow(f, to, n.Value)
			}
		case *parser.AnnAssign:
			if n.Value != nil {
				g.flow(f, n.Target, n.Value)
			}
		case *parser.For:
			from := source(n.Iter)
			g.flow(f, n.Target, from)
			if name, ok := from.(*parser.Name); ok && g.Types[from].refs() && names(n.Body)[name.Id] {
				g.mark(from) // the loop goes on with the old array
			}
		case *parser.Return:
			if returns = true; n.Value != nil {
				g.join(f, n.Value)
			}
		}
	})
	for _, p := range f.Params { // the caller has the old array, the name a new one
		if returns && p.Type.links() && g.Changed[f][p.Name] && g.Replaced[f][p.Name] {
			g.mark(holder{f, p.Name})
		}
	}
}

// source takes uenumerate and reversed away from what a loop goes over.
func source(e parser.Expr) parser.Expr {
	if n, ok := e.(*parser.Call); ok && len(n.Args) == 1 {
		if name, ok := n.Func.(*parser.Name); ok && (name.Id == "uenumerate" || name.Id == "reversed") {
			return source(n.Args[0])
		}
		if a, ok := n.Func.(*parser.Attribute); ok && a.Attr == "uenumerate" {
			return source(n.Args[0])
		}
	}
	return e
}

// names lists the variables that statements assign to.
func names(list []parser.Stmt) map[string]bool {
	out := map[string]bool{}
	var add func(e parser.Expr)
	add = func(e parser.Expr) {
		switch n := e.(type) {
		case *parser.Name:
			out[n.Id] = true
		case *parser.Tuple:
			for _, x := range n.Elts {
				add(x)
			}
		}
	}
	syntax.Walk(list, func(node any) {
		switch n := node.(type) {
		case *parser.Assign:
			for _, to := range n.Targets {
				add(to)
			}
		case *parser.AnnAssign:
			add(n.Target)
		case *parser.NamedExpr:
			add(n.Target)
		case *parser.For:
			add(n.Target)
		}
	})
	return out
}
