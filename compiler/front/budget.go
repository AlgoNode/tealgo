package front

import (
	"go/ast"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// ensureBudget calls a shared routine that raises the opcode budget. It is a
// call like any other, so the rules for inner transactions apply to it.
func (b *body) ensureBudget(e *ast.CallExpr) {
	const name = "EnsureBudget"
	b.arity(e, name, 2)
	want := b.want(e.Args[0], ir.Uint)
	var fee *ir.Value
	payer, qualified := bareName(e.Args[1])
	if _, local := b.find(payer); !qualified && (local || b.owned(e.Args[1]) != "") {
		payer = "" // a declaration hides the short name
	}
	switch payer {
	case "GroupCredit":
		fee = b.num(0)
	case "AppAccount":
		fee = b.op("global", []ir.Type{ir.Uint}, []string{"MinTxnFee"})[0]
	default:
		b.fail(e.Args[1].Pos(), "E_TYPE", "name who pays the inner fees: GroupCredit or AppAccount")
	}
	b.budget(want, fee, func(c *body, fee *ir.Local) { c.op("itxn_field", nil, []string{"Fee"}, c.get(fee)) })
}

// Budget raises the opcode budget to want. The payer of the inner fees is 0 for
// the credit of the group and 1 for the account of the application. With any
// other one the account pays what the credit does not cover.
func (c *Codec) Budget(to *ir.Builder, want, payer *ir.Value) {
	c.with(to, func(b *body) {
		b.budget(want, payer, func(c *body, payer *ir.Local) {
			group, other, account, done := &ir.Block{}, &ir.Block{}, &ir.Block{}, &ir.Block{}
			set := func(v *ir.Value) {
				c.op("itxn_field", nil, []string{"Fee"}, v)
				c.leave(ir.Jump, nil, done)
			}
			c.branch(c.get(payer), other, group)
			c.start(group)
			set(c.num(0))
			c.start(other)
			c.branch(c.one("==", ir.Bool, c.get(payer), c.num(1)), account, done)
			c.start(account)
			set(c.op("global", []ir.Type{ir.Uint}, []string{"MinTxnFee"})[0])
			c.start(done)
		})
	})
}

// budget calls a routine that raises the budget. The last argument sets the fee
// of one inner transaction.
func (b *body) budget(want, payer *ir.Value, fee func(*body, *ir.Local)) {
	const name = "EnsureBudget"
	f := b.checks[routine{name: name}]
	if f == nil {
		f = &ir.Func{Name: "avm." + name, Params: []*ir.Local{{Name: "want", Type: ir.Uint}, {Name: "fee", Type: ir.Uint, Slot: 1}}, Slots: 2}
		c := newBody(b.unit, f)
		c.at, c.note = b.at, "budget"
		c.raiseBudget(f.Params[0], func() { fee(c, f.Params[1]) })
		b.checks[routine{name: name}] = f
	}
	b.add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: []*ir.Value{want, payer}})
}

// raiseBudget submits calls that create and delete an application in one step.
// Each adds the budget of one call and costs a few units of it.
func (b *body) raiseBudget(want *ir.Local, fee func()) {
	const approve = "\x06\x81\x01"        // version 6: pushint 1
	b.set(want, b.add64(b.get(want), 10)) // the units between the last look and the caller's next step
	// The turn after the last possible inner transaction fails.
	head, more, done := &ir.Block{Turns: avm.MaxInners + 1}, &ir.Block{}, &ir.Block{}
	b.leave(ir.Jump, nil, head)
	b.start(head)
	b.branch(b.one("<", ir.Bool, b.op("global", []ir.Type{ir.Uint}, []string{"OpcodeBudget"})[0], b.get(want)), more, done)
	b.start(more)
	b.member(true, "appl")
	set := func(field string, v *ir.Value) { b.op("itxn_field", nil, []string{field}, v) }
	set("OnCompletion", b.num(5)) // DeleteApplication
	set("ApprovalProgram", b.raw(approve))
	set("ClearStateProgram", b.raw(approve))
	fee()
	b.op("itxn_submit", nil, nil)
	b.leave(ir.Jump, nil, head)
	b.start(done)
	b.leave(ir.Return, nil)
}
