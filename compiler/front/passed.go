package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file lets a private function take a transaction of the group. What it
// gets is the place in the group, as with an index. Its type says what is known
// of the transaction: pay, axfer and so on that the program has checked the type
// of it, txn nothing. So each of them fits txn, as the transaction itself and
// Group(i) do, and nothing else fits another.

// transactionNamed returns pay, axfer and so on if e names such a type, or "".
// The source cannot declare these names.
func transactionNamed(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok && abiTransactions[id.Name] {
		return id.Name
	}
	return ""
}

// kindOfGroup is the type of a transaction that a name or Group(i) stands for.
func (b *body) kindOfGroup(e ast.Expr) string {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok {
		if v, _ := b.find(id.Name); b.kinds[v.local] != "" {
			return b.kinds[v.local]
		}
	}
	return "txn"
}

// passes evaluates an argument for a parameter.
func (b *body) passes(e ast.Expr, p *ir.Local) *ir.Value {
	if p.Type != ir.Group {
		return b.want(e, p.Type)
	}
	return b.transaction(e, b.kinds[p])
}

// transaction evaluates an argument for a parameter of the type kind.
func (b *body) transaction(e ast.Expr, kind string) *ir.Value {
	h, kept := e.(*held)
	kept = kept && h.local.Type == ir.Group
	if !kept && !b.isHandle(e) {
		got := b.expr(e).Type
		b.fail(e.Pos(), "E_TYPE", "want a transaction of the group, got %s: %s", got, b.memberFor(e, got, kind))
	}
	if got := b.kindOfGroup(e); kind != "txn" && got != kind {
		repair := "only a parameter of type " + kind + " has been checked to be one"
		if got == "txn" {
			repair += ", or take a parameter of type txn there and check TypeEnum"
		}
		b.fail(e.Pos(), "E_TYPE", "want a transaction of type %s, got one of type %s: %s", kind, got, repair)
	}
	done := b.here(e)
	defer done()
	switch {
	case kept:
		return b.held(h)
	case b.isOwn(e):
		return b.op("txn", []ir.Type{ir.Group}, []string{"GroupIndex"})[0]
	}
	return b.handle(e)
}

// memberFor says what to pass in place of something else. An index of the group
// was the usual argument before a function could take a transaction.
func (b *body) memberFor(e ast.Expr, got ir.Type, kind string) string {
	if x, ok := ast.Unparen(e).(*ast.SelectorExpr); ok && x.Sel.Name == "GroupIndex" && b.isHandle(x.X) && (kind == "txn" || b.kindOfGroup(x.X) == kind) {
		return "pass " + b.quote(x.X) + " itself"
	}
	switch {
	case kind != "txn":
		return "pass a parameter of type " + kind
	case got == ir.Uint:
		return "pass Group(" + b.quote(e) + "), or a parameter that is a transaction"
	}
	return "pass a parameter that is a transaction, txn or Group(i)"
}

// keptMember evaluates a transaction into a local, as kept does with a value.
func (b *body) keptMember(e ast.Expr, p *ir.Local) ast.Expr {
	if _, named := ast.Unparen(e).(*ast.Ident); named {
		return e // it never changes
	}
	if call, ok := ast.Unparen(e).(*ast.CallExpr); ok && len(call.Args) == 1 { // Group(i), where i goes to the local
		b.straight(call.Args[0])
	}
	v, l := b.passes(e, p), b.hidden(ir.Group)
	b.set(l, v)
	return &held{Expr: e, local: l}
}
