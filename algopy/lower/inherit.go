package lower

import (
	"maps"
	"slices"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// member tells whether a function belongs to the contract, or to a class that
// it is derived from.
func (u *unit) member(f *check.Func) bool {
	return f.Class == nil || slices.Contains(u.contract.Order, f.Class)
}

// dispatch finds the function that a call runs in this contract. It returns
// nil for the __init__ of Python itself.
func (b *body) dispatch(n *parser.Call, f *check.Func) *check.Func {
	name := n.Func
	a, _ := name.(*parser.Attribute)
	if f.Class == nil || a == nil || b.Exact[n] {
		return f
	}
	to := b.contract.Of(a.Attr)
	if of := b.Super[n]; of != nil {
		if to = b.contract.Next(of, a.Attr); to == nil && f.User || to != nil && to.Abstract {
			b.Fail(n, "E_NAME", "%s has no such method behind %s", b.contract.Name, of.Name)
		}
	}
	if to == nil {
		return nil
	}
	if f.User && !to.Alike(f) {
		b.Fail(n, "E_TYPE", "%s has other parameters in %s, which this call would run", a.Attr, to.Class.Name)
	}
	for _, k := range n.Keywords {
		if !slices.ContainsFunc(to.Params, func(p check.Param) bool { return p.Name == k.Arg }) {
			b.Fail(k, "E_TYPE", "%s has no parameter %s in %s", a.Attr, k.Arg, to.Class.Name)
		}
	}
	return to
}

// routed calls the router that an ARC4Contract inherits.
func (b *body) routed() value {
	if b.router == nil {
		b.router = b.approval(b.app, true)
	}
	in := &ir.Instr{Op: ir.OpCall, Callee: b.router}
	return value{t: check.Type{Class: b.Bool()}, v: b.Add(in, in.Callee.Results...)[0]}
}

// field finds the member behind an expression as this contract declares it.
func (b *body) field(e parser.Expr) *check.State {
	s := b.Fields[e]
	if s == nil {
		return nil
	}
	own := b.contract.State(s.Name)
	if own == nil {
		b.Fail(e, "E_NAME", "%s has no value for self.%s", b.contract.Name, s.Name)
	}
	return own
}

// describe names records of several modules that have the same name. The first
// one in the order of the full names keeps the short name.
func (u *unit) describe(app *front.App) object {
	u.interfaces(app)
	used := map[string]bool{}
	for _, full := range slices.Sorted(maps.Keys(u.titles)) {
		if short := u.titles[full]; used[short] {
			u.titles[full] = full
		} else {
			used[short] = true
		}
	}
	return u.interfaces(app)
}

func (u *unit) title(k *check.Class) string {
	if u.titles == nil {
		u.titles = map[string]string{}
	}
	if u.titles[k.Full()] == "" {
		u.titles[k.Full()] = k.Name
	}
	return u.titles[k.Full()]
}
