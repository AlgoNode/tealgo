package front

import (
	"go/ast"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// sealed types are immutable. Only their own built-ins and selectors read them.
var sealed = map[ir.Type]bool{ir.Group: true, ir.Account: true, ir.Application: true, ir.Asset: true}

// references maps each reference input to the transaction array it indexes.
var references = map[ir.Type]string{ir.Account: "Accounts", ir.Application: "Applications", ir.Asset: "Assets"}

// transactions counts the inputs that arrive as group members.
func (f *function) transactions() int {
	n := 0
	for _, p := range f.fn.Params {
		if p.Type == ir.Group {
			n++
		}
	}
	return n
}

// preceding binds the member that many places before this call. Subtraction
// traps if there is none.
func (b *body) preceding(kind string, places int) *ir.Value {
	at := b.op("txn", []ir.Type{ir.Uint}, []string{"GroupIndex"})[0]
	h := b.one("-", ir.Group, at, b.num(uint64(places)))
	if kind != "txn" {
		got := b.op("gtxns", []ir.Type{ir.Uint}, []string{"TypeEnum"}, h)[0]
		b.assert(b.one("==", ir.Bool, got, b.num(kinds[kind])), "")
	}
	return h
}

// resolve turns the position in a reference array into what it names.
func (b *body) resolve(t ir.Type, at *ir.Value) *ir.Value {
	return b.op("txnas", []ir.Type{t}, []string{references[t]}, b.one(ir.OpView, ir.Uint, at))[0]
}

// writable rejects a target that belongs to a sealed binding.
func (b *body) writable(e ast.Expr) {
	for root := ast.Unparen(e); ; root = ast.Unparen(root) {
		switch x := root.(type) {
		case *ast.SelectorExpr:
			root = x.X
			continue
		case *ast.IndexExpr:
			root = x.X
			continue
		case *ast.Ident:
			if v, ok := b.find(x.Name); ok && v.local != nil && sealed[v.local.Type] {
				b.fail(e.Pos(), "E_TYPE", "%s cannot be changed", x.Name)
			}
		}
		return
	}
}

// isOwn recognizes the transaction that runs the program, or is signed by it. Its
// name is no value, so it takes no parentheses, as global and app.
func (b *body) isOwn(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == "txn"
}

// isHandle recognizes the signed transaction, a transaction input, a name bound
// to Group or a call of it.
func (b *body) isHandle(e ast.Expr) bool {
	if b.isOwn(e) {
		return true
	}
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		v, ok := b.find(e.Name)
		return ok && v.local != nil && v.local.Type == ir.Group
	case *ast.CallExpr:
		name, qualified, _ := builtinName(e.Fun)
		return name == "Group" && (qualified || b.owned(e.Fun) == "")
	}
	return false
}

func (b *body) handle(e ast.Expr) *ir.Value {
	if id, ok := ast.Unparen(e).(*ast.Ident); ok && b.isHandle(e) {
		v, _ := b.find(id.Name)
		return b.get(v.local)
	}
	return b.want(e, ir.Group)
}

// fieldOf reads a contextual field token of op, which is never a variable.
func (b *body) fieldOf(e ast.Expr, op string) (string, ir.Type) {
	id, ok := e.(*ast.Ident)
	if !ok {
		b.fail(e.Pos(), "E_TYPE", "expected a field name without quotes, as in InnerField(0, Fee)")
	}
	kind, ok := avm.Ops[op].Types[id.Name]
	if !ok {
		b.fail(e.Pos(), "E_TYPE", "%s is not a field of this operation%s", id.Name, hint(spelled(id.Name, avm.Ops[op].Types)))
	}
	return id.Name, fieldType(kind)
}

func fieldType(kind string) ir.Type {
	switch kind {
	case "uint64", "bool", "address":
		return ir.Type(kind)
	}
	return ir.Bytes
}

// shaped is fieldOf with a hint for a field that belongs to the other shape.
func (b *body) shaped(name ast.Expr, op, other, hint string) (string, ir.Type) {
	if id, ok := name.(*ast.Ident); ok && avm.Ops[other].Types[id.Name] != "" {
		b.fail(name.Pos(), "E_TYPE", "%s %s", id.Name, hint)
	}
	return b.fieldOf(name, op)
}

// field reads a group member. The bounds check follows both operands.
func (b *body) field(h, name, index ast.Expr) *ir.Value {
	op, other, hint := "gtxns", "gtxnsas", "needs an index"
	if b.isOwn(h) {
		if id, ok := name.(*ast.Ident); ok {
			b.own(id)
		}
		op, other = "txn", "txnas"
	}
	if index != nil {
		op, other, hint = other, op, "takes no index"
	}
	field, t := b.shaped(name, op, other, hint)
	if index != nil && b.isOwn(h) {
		if c, ok := b.constantOf(index); ok && c.Type == ir.Uint && c.Word < 256 {
			return b.op("txna", []ir.Type{t}, []string{field, itoa(int(c.Word))})[0]
		}
	}
	var args []*ir.Value
	if !b.isOwn(h) {
		args = append(args, b.handle(h))
	}
	if index != nil {
		args = append(args, b.want(index, ir.Uint))
	}
	return b.op(op, []ir.Type{t}, []string{field}, args...)[0]
}

// resolved reads what a reference input was bound to.
func (b *body) resolved(e *ast.CallExpr, name string) *ir.Value {
	b.arity(e, name, 1)
	from, to := ir.Account, ir.Address
	switch name {
	case "ApplicationID":
		from, to = ir.Application, ir.Uint
	case "AssetID":
		from, to = ir.Asset, ir.Uint
	}
	if id, ok := ast.Unparen(e.Args[0]).(*ast.Ident); ok {
		if v, _ := b.find(id.Name); v.local != nil && v.local.Type == from {
			return b.one(ir.OpView, to, b.get(v.local))
		}
	}
	b.want(e.Args[0], from) // never succeeds
	return nil
}

// ledgerReads maps built-ins to an operation whose field token follows the inputs.
var ledgerReads = map[string]struct{ in, op string }{
	"Block":        {"U", "block"},
	"Holding":      {"AU", "asset_holding_get"},
	"AssetParam":   {"U", "asset_params_get"},
	"AppParam":     {"U", "app_params_get"},
	"AccountParam": {"A", "acct_params_get"},
	"VoterParam":   {"A", "voter_params_get"},
}

func (b *body) ledger(e *ast.CallExpr, name string) []*ir.Value {
	base, raw := strings.CutSuffix(name, "Raw")
	r := ledgerReads[base]
	n := len(r.in)
	b.arity(e, name, n+1)
	field, t := b.fieldOf(e.Args[n], r.op)
	res := []ir.Type{t}
	if len(avm.Ops[r.op].Out) == 2 {
		res = append(res, ir.Bool)
	}
	if raw {
		res[0] = ir.Cell
	}
	// The AVM answers a missing asset, application or holding with integer
	// zero. That is no value of a byte field, so select replaces it. Account
	// fields always have their own type.
	replace := res[0].Kind() == avm.Bytes && len(res) == 2 && base != "AccountParam"
	var zero *ir.Value
	if replace {
		zero = b.zero(t)
	}
	var args []*ir.Value
	for i := range n {
		args = append(args, b.want(e.Args[i], letters[r.in[i]]))
	}
	vs := b.op(r.op, res, []string{field}, args...)
	if replace {
		return []*ir.Value{b.one("select", t, zero, vs[0], vs[1]), vs[1]}
	}
	return vs
}

// other reads the state of any available application.
func (b *body) other(e *ast.CallExpr, name string, param ast.Expr) []*ir.Value {
	base, raw := strings.CutSuffix(name, "Raw")
	t := ir.Cell
	if raw {
		b.plain(name, param)
	} else {
		if param == nil {
			b.fail(e.Fun.Pos(), "E_TYPE", "%s needs a type argument", name)
		}
		t = b.typeOf(param)
		b.storable(param, t)
	}
	in := []ir.Type{ir.Uint, ir.Bytes}
	local := base == "OtherLocal"
	if local {
		in = []ir.Type{ir.Uint, ir.Address, ir.Bytes}
	}
	b.arity(e, name, len(in))
	// The source names the application first, the operation the account.
	var args []func() *ir.Value
	for i, t := range in {
		v := b.want(e.Args[i], t)
		args = append(args, func() *ir.Value { return v })
	}
	cell, found := b.lookup(local, args[0], args[1], args[len(args)-1])
	if raw {
		return []*ir.Value{cell, found}
	}
	return b.present("Lookup", t, cell, found, nil)
}

// scratch lowers the exported slots. The backend keeps every slot that a load
// or store in the IR names away from its own values.
func (b *body) scratch(e *ast.CallExpr, name string, param ast.Expr) []*ir.Value {
	typed := name == "ScratchGet" || name == "GroupScratch"
	t := ir.Cell
	if typed {
		if param == nil {
			b.fail(e.Fun.Pos(), "E_TYPE", "%s needs a type argument", name)
		}
		if t = b.typeOf(param); b.behind(t) != ir.Uint && b.behind(t) != ir.Bytes {
			b.fail(param.Pos(), "E_TYPE", "a scratch slot holds uint64 or bytes, not %s", t)
		}
	} else {
		b.plain(name, param)
	}
	at, n := 0, 1 // place of the slot and number of arguments
	foreign := strings.HasPrefix(name, "Group")
	if foreign {
		at, n = 1, 2
	} else if name == "ScratchPut" {
		n = 2
	}
	b.arity(e, name, n)
	slot, ok := b.constantOf(e.Args[at])
	b.unfilled(e.Args[at])
	if !ok || slot.Type != ir.Uint || slot.Word >= 256 {
		b.fail(e.Args[at].Pos(), "E_TYPE", "a scratch slot is a constant from 0 to 255")
	}
	imm := []string{slot.String()}
	if name == "ScratchPut" {
		v := b.expr(e.Args[1])
		if t := b.behind(v.Type); t != ir.Uint && t != ir.Bytes {
			b.fail(e.Args[1].Pos(), "E_TYPE", "a scratch slot holds uint64 or bytes, not %s", v.Type)
		}
		return b.op("store", nil, imm, v)
	}
	var cell *ir.Value
	if foreign {
		cell = b.op("gloads", []ir.Type{ir.Cell}, imm, b.want(e.Args[0], ir.Uint))[0]
	} else {
		cell = b.op("load", []ir.Type{ir.Cell}, imm)[0]
	}
	if typed {
		cell = b.checked(cell, t)
	}
	return []*ir.Value{cell}
}
