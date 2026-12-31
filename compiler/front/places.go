package front

import (
	"go/ast"
	"go/token"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file lets storage read and write like the variables and maps of Go.
// Each form becomes calls of the methods that it stands for.

// stored is one value in storage that the source names without a method.
type stored struct {
	at   ast.Expr // the whole expression
	on   ast.Expr // the descriptor, with Other(app) or without
	d    *Slot
	keys []ast.Expr // the account and the key, as the methods take them
	bare bool       // no index stands in the source
	part bool       // an index is missing, so this is no value
}

// placeOf resolves total, credits[who], balances[k] and marks[who][k], or
// returns nil. Local state without an index is that of the sender.
func (b *body) placeOf(e ast.Expr) *stored {
	p := &stored{at: e, on: ast.Unparen(e)}
	for len(p.keys) < 2 {
		x, ok := p.on.(*ast.IndexExpr)
		if !ok {
			break
		}
		p.on, p.keys = ast.Unparen(x.X), append([]ast.Expr{x.Index}, p.keys...)
	}
	d, app := b.descriptorOf(p.on)
	if d == nil {
		if id, ok := p.on.(*ast.Ident); ok && b.broken[b.sym(id)] {
			if _, local := b.find(id.Name); !local {
				panic(bail{}) // its declaration is already refused
			}
		}
		return nil
	}
	takes := 0
	if d.KeyType != "" {
		takes++
	}
	if d.Scope == "local" {
		takes++
	}
	p.d, p.bare, p.part = d, len(p.keys) == 0, len(p.keys) < takes
	switch {
	case len(p.keys) > takes || app != nil && takes == 0:
		return nil // an element of the value, or Other without a method
	case p.bare && d.Scope == "local" && d.KeyType == "":
		p.keys, p.part = []ast.Expr{b.sender(e)}, false
	}
	return p
}

// sender is txn.Sender at the place of e.
func (b *body) sender(e ast.Expr) ast.Expr {
	name := func(s string) *ast.Ident { return &ast.Ident{NamePos: e.Pos(), Name: s} }
	sel := name("Sender")
	sel.NamePos = e.End() - token.Pos(len(sel.Name)) // both end at the same place
	return &ast.SelectorExpr{X: name("txn"), Sel: sel}
}

// form shows how the source names a value of p.
func (p *stored) form() string {
	switch {
	case p.d.Scope == "local" && p.d.KeyType != "":
		return p.d.Name + "[who][k]"
	case p.d.Scope == "local":
		return p.d.Name + "[who]"
	case p.d.KeyType != "":
		return p.d.Name + "[k]"
	}
	return p.d.Name
}

// call is the call of a method for p.
func (p *stored) call(method string, more ...ast.Expr) *ast.CallExpr {
	name := &ast.Ident{NamePos: p.at.Pos(), Name: method}
	end := p.at.End()
	if len(more) > 0 {
		end = more[len(more)-1].End()
	}
	args := append(append([]ast.Expr(nil), p.keys...), more...)
	return &ast.CallExpr{Fun: &ast.SelectorExpr{X: p.on, Sel: name}, Lparen: p.at.Pos(), Args: args, Rparen: end - 1}
}

// resizing is the method of an assignment that can change the size of a box. No
// source can write its name.
const resizing = "="

// setter is the method of an assignment to p. As in Go it stores any value, so a
// box gets the size of the new one. The method Set keeps it.
func (b *body) setter(p *stored) string {
	if p.d.Scope == "box" && b.layout(p.d.Type).dynamic {
		return resizing
	}
	return "Set"
}

// usable refuses a place that is not one value.
func (b *body) usable(p *stored, as string) {
	if p.part {
		b.fail(p.at.Pos(), "E_TYPE", "%s is a map in storage and not a value of its own, name one entry as in %s", p.d.Name, p.form())
	}
}

// noMap refuses a map in storage where Go takes a map.
func (b *body) noMap(e ast.Expr, reason string) {
	if p := b.placeOf(e); p != nil && p.part {
		b.fail(e.Pos(), "E_TYPE", "%s is a map in storage, %s", p.d.Name, reason)
	}
}

// fetch reads a place as d.Must does, so a missing entry fails.
func (b *body) fetch(p *stored) *ir.Value {
	b.usable(p, "value")
	return b.call(p.call("Must"))[0]
}

// results is list for so many targets. An entry with an index gives two of
// them its value and whether it exists.
func (b *body) results(targets int, es []ast.Expr, types []ir.Type) []*ir.Value {
	if targets == 2 && len(es) == 1 {
		if p := b.placeOf(es[0]); p != nil {
			b.usable(p, "value")
			if p.bare {
				b.fail(es[0].Pos(), "E_TYPE", "%s has no index, so write %s.Get() for its value and whether it exists", p.d.Name, p.d.Name)
			}
			return b.multi(p.call("Get"))
		}
	}
	return b.list(es, types)
}

// copied refuses to change a part of a value in storage.
func (b *body) copied(e ast.Expr) {
	for x := ast.Unparen(e); ; {
		switch s := x.(type) {
		case *ast.SelectorExpr:
			x = ast.Unparen(s.X)
		case *ast.IndexExpr:
			x = ast.Unparen(s.X)
		default:
			return
		}
		if p := b.placeOf(x); p != nil {
			b.usable(p, "variable")
			hint := ""
			if p.d.Scope == "box" {
				hint = ", or name the part with Part"
			}
			b.fail(e.Pos(), "E_TYPE", "%s gives a copy of what is stored: read it into a variable, change that and write it back%s", p.form(), hint)
		}
	}
}

// steady reports an expression that can be written twice in one statement. A
// name can also be storage, which other operands may change.
func (b *body) steady(e ast.Expr) bool { return again(e) && b.placeOf(e) == nil }

// once evaluates the operands of p that cannot be written twice, each into a
// local of its own, from left to right. So it does with a variable that the
// same statement changes, and with all of them if it calls a method that can.
func (b *body) once(p *stored, changed map[string]bool, calls bool) {
	keep := b.keeps(changed, calls)
	if call, ok := p.on.(*ast.CallExpr); ok { // d.Other(app)
		on := *call
		on.Args = []ast.Expr{keep(call.Args[0], ir.Uint)}
		p.on = &on
	}
	keys := append([]ast.Expr(nil), p.keys...)
	for i, e := range keys {
		switch {
		case p.bare: // the sender
		case i == 0 && p.d.Scope == "local":
			keys[i] = keep(e, ir.Address)
		default:
			keys[i] = keep(e, p.d.KeyType)
		}
	}
	p.keys = keys
}

// keeps returns the step of once for one operand.
func (b *body) keeps(changed map[string]bool, calls bool) func(ast.Expr, ir.Type) ast.Expr {
	return func(e ast.Expr, t ir.Type) ast.Expr {
		id, _ := ast.Unparen(e).(*ast.Ident)
		if b.steady(e) && (id == nil || !calls && !changed[id.Name]) {
			return e
		}
		l := b.hidden(t)
		b.set(l, b.want(e, t))
		return &held{Expr: e, local: l}
	}
}

// adjust lowers p op= y as p = p op y. The old value is read before y.
func (b *body) adjust(p *stored, op token.Token, at token.Pos, y ast.Expr) {
	b.usable(p, "variable")
	b.push()
	defer b.pop()
	b.once(p, nil, b.changes(y))
	b.call(p.call(b.setter(p), &ast.BinaryExpr{X: p.call("Must"), OpPos: at, Op: op, Y: y}))
}

// put lowers an assignment that writes to storage. It returns false for any
// other. As in Go, the operands of all targets and then all values come first,
// from left to right, and then the writes in the same order.
func (b *body) put(s *ast.AssignStmt) bool {
	to, found := make([]*stored, len(s.Lhs)), false
	parts, types := make([]ast.Expr, len(to)), make([]ir.Type, len(to))
	for i, e := range s.Lhs {
		if to[i] = b.placeOf(e); to[i] == nil {
			if t, ok := b.partType(e); ok && (len(s.Lhs) > 1 || len(s.Rhs) > 1 || s.Tok == token.DEFINE) {
				found, parts[i], types[i] = true, e, t
				if s.Tok == token.DEFINE {
					b.fail(e.Pos(), "E_TYPE", "expected a name: assign to storage with =")
				}
			} else if t, ok := b.insideOf(e); ok && (len(s.Lhs) > 1 || len(s.Rhs) > 1) {
				found, parts[i], types[i] = true, e, t
				if s.Tok == token.DEFINE {
					b.fail(e.Pos(), "E_TYPE", "expected a name: assign to fields and elements with =")
				}
			}
			continue
		}
		found = true
		if s.Tok == token.DEFINE {
			if !to[i].bare {
				b.fail(e.Pos(), "E_TYPE", "expected a name: assign to storage with =")
			}
			b.fail(e.Pos(), "E_NAME", "%s conflicts with another name: it is in storage, assign to it with =", to[i].d.Name)
		}
		b.usable(to[i], "variable")
	}
	if !found {
		return false
	}
	if len(s.Lhs) == 1 && len(s.Rhs) == 1 {
		b.call(to[0].call(b.setter(to[0]), s.Rhs[0]))
		return true
	}
	changed := map[string]bool{}
	b.apart(s.Lhs)
	for i, e := range s.Lhs {
		if to[i] != nil || parts[i] != nil {
			continue
		}
		id, ok := e.(*ast.Ident)
		if !ok {
			b.copied(e)
			b.fail(e.Pos(), "E_TYPE", "expected a name, a field, an element or a value in storage")
		}
		if id.Name != "_" && changed[id.Name] {
			b.fail(id.Pos(), "E_NAME", "%s is assigned twice", id.Name)
		}
		changed[id.Name] = true
	}
	b.push()
	defer b.pop()
	calls := slices.ContainsFunc(slices.Concat(s.Lhs, s.Rhs), b.changes)
	for i, p := range to {
		if p != nil {
			b.once(p, changed, calls)
			types[i] = p.d.Type
		} else if parts[i] != nil {
			parts[i] = b.partOnce(parts[i], b.keeps(changed, calls))
		} else if v, known := b.find(s.Lhs[i].(*ast.Ident).Name); known && v.local != nil {
			types[i] = v.local.Type
		}
	}
	vs := b.results(len(to), s.Rhs, types)
	if len(vs) != len(to) {
		b.fail(s.Pos(), "E_TYPE", "%d names for %d values%s", len(to), len(vs), surplus(len(to), len(vs), s.Rhs))
	}
	values := make([]*held, len(to))
	for i, v := range vs {
		if id, ok := s.Lhs[i].(*ast.Ident); ok && id.Name == "_" {
			continue
		}
		values[i] = &held{Expr: s.Rhs[min(i, len(s.Rhs)-1)], local: b.hidden(v.Type)}
	}
	for i := len(values) - 1; i >= 0; i-- { // stack order
		if values[i] != nil {
			b.set(values[i].local, vs[i])
		}
	}
	for i, p := range to {
		switch {
		case p != nil:
			b.call(p.call(b.setter(p), values[i]))
		case parts[i] != nil:
			b.update(parts[i], values[i])
		case values[i] != nil:
			b.assign(&ast.AssignStmt{Lhs: s.Lhs[i : i+1], TokPos: s.TokPos, Tok: s.Tok, Rhs: []ast.Expr{values[i]}})
		}
	}
	return true
}

// remove lowers delete(m, k) to the Delete of an entry.
func (b *body) remove(e *ast.CallExpr) {
	if len(e.Args) == 1 { // a single value, or an entry as Go reads it
		if p := b.placeOf(e.Args[0]); p != nil {
			form := "delete(" + p.d.Name + ", k)"
			switch {
			case p.d.Scope == "local" && p.d.KeyType == "":
				form = "delete(" + p.d.Name + ", who)"
			case p.d.Scope == "local":
				form = "delete(" + p.d.Name + "[who], k)"
			case p.d.KeyType == "":
				form = p.d.Name + ".Delete()"
			}
			b.fail(e.Args[0].Pos(), "E_TYPE", "delete takes a map and a key: write %s", form)
		}
	}
	b.arity(e, "delete", 2)
	m := e.Args[0]
	p := b.placeOf(&ast.IndexExpr{X: m, Lbrack: m.End(), Index: e.Args[1], Rbrack: e.Args[1].End() - 1})
	if p == nil {
		if p = b.placeOf(m); p != nil && !p.part {
			b.fail(m.Pos(), "E_TYPE", "%s is one value and no map, write %s.Delete()", p.form(), p.d.Name)
		}
		b.fail(m.Pos(), "E_TYPE", "delete takes a map in storage and the key of an entry")
	}
	if p.part {
		b.fail(m.Pos(), "E_TYPE", "%s has an account and a key, write delete(%s[who], k)", p.d.Name, p.d.Name)
	}
	b.call(p.call("Delete"))
}
