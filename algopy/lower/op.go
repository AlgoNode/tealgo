package lower

import (
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/algopy/check"
	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/tamnd/gopapy/parser"
)

// operation runs one of the AVM that the source names, in the order of
// its operands.
func (b *body) operation(f *check.Func, args []parser.Expr) value {
	op := *f
	var in []*ir.Value
	for i, x := range args {
		switch t := f.Params[i].Type; {
		case t.Choice():
			a, ok := x.(*parser.Attribute)
			if !ok {
				b.Fail(x, "E_TYPE", "name a value of %s here", t)
			}
			op.Code = strings.Replace(op.Code, "$", a.Attr, 1)
		case t.Is("builtins.int"):
			k, ok := b.Consts[x]
			if !ok || !k.Known() || k.Int.Sign() < 0 || k.Int.BitLen() > 8 {
				b.Fail(x, "E_TYPE", "this must be a constant from 0 to 255")
			}
			op.Code = strings.Replace(op.Code, "$", k.Int.String(), 1)
		default:
			in = append(in, b.operand(x, t))
		}
	}
	switch op.Code {
	case "loads", "stores":
		return b.scratch(&op, args[0], in)
	case "extract3":
		// With two numbers in the source PuyaPy takes the other instruction, for
		// which the length 0 means everything up to the end.
		from, size := b.Consts[args[1]], b.Consts[args[2]]
		if from.Type.Is("builtins.int") && size.Type.Is("builtins.int") && from.Known() && from.Int.BitLen() <= 8 && size.Known() && size.Int.Sign() == 0 {
			op.Code, in = "extract "+from.Int.String()+" 0", in[:1]
		}
	}
	return b.run(&op, in)
}

// operand evaluates an expression for a parameter that can take numbers and
// bytes, such as an account.
func (b *body) operand(e parser.Expr, t check.Type) *ir.Value {
	if words, bytes := b.sides(t); !words || !bytes {
		return b.word(e, t)
	}
	if k, constant := b.Consts[e]; constant {
		if k.Type.Is("builtins.int") || k.Type.Is("builtins.bool") {
			return b.word(e, b.Word64)
		}
		return b.word(e, b.Bytes)
	}
	v := b.value(e)
	if v.v.Type.Kind() == avm.Word {
		return v.v
	}
	return b.as(v, b.Bytes).v
}

// sides reports whether a type takes values that the AVM keeps as numbers, and
// others that it keeps as bytes.
func (b *body) sides(t check.Type) (words, bytes bool) {
	if t.Class == nil {
		for _, a := range t.Args {
			w, s := b.sides(a)
			words, bytes = words || w, bytes || s
		}
		return
	}
	bytes = t.Is("algopy.Account") || t.Is("algopy.BytesBacked") || t.Is("algopy.Bytes") || t.Is("algopy.BigUInt") || t.Is("builtins.bytes")
	return !bytes && !t.Is("builtins.int"), bytes // a constant takes the side of the others
}

// slots is the size of the scratch space.
const slots = 256

// scratch reads or writes a slot. A constant is part of the instruction, and
// the variables of the program keep away from its slot. Any other place must be
// one that the contract declares, because only those are certainly free.
func (b *body) scratch(f *check.Func, place parser.Expr, in []*ir.Value) value {
	name := strings.TrimSuffix(f.Code, "s")
	if k, constant := b.Consts[place]; constant && k.Known() {
		if k.Int.Cmp(big.NewInt(slots)) >= 0 { // the AVM refuses it
			return b.run(f, in)
		}
		f.Code = name + " " + k.Int.String()
		return b.run(f, in[1:])
	}
	b.tie(func() *ir.Value {
		mask := make([]byte, 32)
		for _, slot := range b.reserved {
			n, _ := strconv.Atoi(slot)
			mask[n/8] |= 0x80 >> (n % 8)
		}
		if len(b.reserved) == 0 {
			b.Fail(place, "E_TYPE", "a slot that is no constant needs scratch_slots in the options of the program")
		}
		free := b.Op("getbit", ir.Uint, b.Text(ir.Bytes, strings.TrimRight(string(mask), "\x00")), in[0])
		b.Do("assert", free).Message = "the slot is one of scratch_slots"
		return free
	})
	return b.run(f, in)
}

// reached checks that the target has the operations of a program and that the
// node runs them for its kind. Functions that the program does not reach can
// have others. It returns the templates of the program by name.
func (u *unit) reached(mode avm.Mode, entries []*ir.Func) []front.Template {
	seen, used := map[*ir.Func]bool{}, map[string]front.Template{}
	var visit func(f *ir.Func)
	visit = func(f *ir.Func) {
		if seen[f] {
			return
		}
		seen[f] = true
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				op, name := avm.Ops[in.Op], strings.Join(append([]string{in.Op}, in.Imm...), " ")
				if t := u.templates[in]; t != nil {
					used[t.Name] = u.given(t, in.Const)
				}
				switch {
				case in.Op == ir.OpCall:
					visit(in.Callee)
				case op == nil:
				case !u.target.Has(in.Op, in.Imm):
					u.Report(in.Span, "E_TARGET", "%s is not in AVM %d", name, u.target.Version)
				case op.Allows(mode, in.Imm):
				case mode == avm.SignatureMode:
					u.Report(in.Span, "E_TARGET", "%s cannot run in a signature program", name)
				default:
					u.Report(in.Span, "E_TARGET", "%s can only run in a signature program", name)
				}
			}
		}
	}
	for _, f := range entries {
		visit(f)
	}
	var list []front.Template
	for _, name := range slices.Sorted(maps.Keys(used)) {
		list = append(list, used[name])
	}
	return list
}

// existing reads a field of an account, an asset or an application, which must
// exist.
func (b *body) existing(f *check.Func, in []*ir.Value) value {
	op, imm := words(strings.TrimPrefix(f.Code, "assert "))
	kind := b.kind(f.Result, b.At)
	r := b.Add(&ir.Instr{Op: op, Imm: imm, Args: in}, kind, ir.Bool)
	b.Do("assert", r[1]).Message = map[string]string{"acct_params_get": "the account has funds", "asset_holding_get": "the account holds the asset",
		"asset_params_get": "the asset exists", "app_params_get": "the application exists"}[op]
	return value{t: f.Result, v: r[0]}
}

// untyped lists results whose kind the AVM does not know. PuyaPy does not
// check it, and neither do we.
func (b *body) untyped(in *ir.Instr, kinds []ir.Type) []*ir.Value {
	if len(kinds) == 0 || ir.Produces(in) != avm.Any {
		return b.Add(in, kinds...)
	}
	out := slices.Clone(b.Add(in, append([]ir.Type{ir.Cell}, kinds[1:]...)...))
	out[0] = b.Op(ir.OpTrust, kinds[0], out[0])
	return out
}

// holder reports whether an account holds an asset or has opted into an
// application.
func (b *body) holder(account *ir.Value, in value) *ir.Value {
	if in.t.Is("algopy.Application") {
		return b.Op("app_opted_in", ir.Bool, account, in.v)
	}
	return b.Add(&ir.Instr{Op: "asset_holding_get", Imm: []string{"AssetBalance"}, Args: []*ir.Value{account, in.v}}, ir.Uint, ir.Bool)[1]
}
