package front

import (
	"go/ast"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// operands names those of the instructions that fail for a wrong length.
var operands = map[string]string{
	"ed25519verify": "data signature key", "ed25519verify_bare": "data signature key", "falcon_verify": "data signature key",
	"mldsa_verify": "data signature key context", "vrf_verify": "data proof key", "ecdsa_verify": "digest r s x y",
	"ecdsa_pk_recover": "digest id r s", "ecdsa_pk_decompress": "key", "ec_add": "point point", "ec_scalar_mul": "point scalar",
	"ec_multi_scalar_mul": "points scalars", "ec_pairing_check": "points points", "ec_subgroup_check": "point", "ec_map_to": "element",
	"mimc": "data", "poseidon2": "data",
}

// measured is a value whose length VerifyRSA2048 and its like compare.
type measured struct {
	what  string
	bytes uint64
}

// lengths refuses a constant key, signature and so on of a length that the
// instruction never accepts. Every run would fail there, and the account of such
// a signature program would never pay out again.
func (u *unit) lengths(app *App) {
	var code []*ir.Instr
	seen, given := map[*ir.Func]bool{}, map[*ir.Local]bool{} // given has the parameters
	first := map[*ir.Instr]*ir.Func{}                        // those that every call of a function runs
	add := func(f *ir.Func) {
		if f != nil && !seen[f] && len(f.Blocks) > 0 {
			seen[f] = true
			code = append(code, instructions(f.Blocks)...)
			for _, p := range f.Params {
				given[p] = true
			}
			for _, in := range f.Blocks[0].Code {
				first[in] = f
			}
		}
	}
	if app != nil { // else only a package
		add(app.Approval)
		add(app.Clear)
	}
	for _, d := range u.decls {
		if f, ok := d.(*ast.FuncDecl); ok && len(u.marks[f]) == 0 && u.funcs[u.sym(f.Name)] != nil && u.funcs[u.sym(f.Name)].generic == nil {
			add(u.funcs[u.sym(f.Name)].fn)
		}
	}
	from, sets, calls := map[*ir.Value]*ir.Instr{}, map[*ir.Local][]*ir.Value{}, map[*ir.Func][]*ir.Instr{}
	for i := 0; i < len(code); i++ {
		in := code[i]
		add(in.Callee)
		for _, v := range in.Res {
			from[v] = in
		}
		switch in.Op {
		case ir.OpSet:
			sets[in.Local] = append(sets[in.Local], in.Args[0])
		case ir.OpCall:
			calls[in.Callee] = append(calls[in.Callee], in)
		}
	}
	type length struct {
		n  uint64
		ok bool
	}
	lengths := map[*ir.Value]length{}
	var sizeOf func(v *ir.Value) (n uint64, ok bool)
	// size returns the bytes of a value that is a constant or made of constants.
	size := func(v *ir.Value) (uint64, bool) {
		l, done := lengths[v]
		if !done {
			l.n, l.ok = sizeOf(v)
			lengths[v] = l
		}
		return l.n, l.ok
	}
	number := func(v *ir.Value) (uint64, bool) { // a constant or the length of one
		d := from[v]
		if d != nil && d.Op == "len" {
			return size(d.Args[0])
		}
		if d == nil || d.Op != ir.OpConst {
			return 0, false
		}
		return d.Const.Word, true
	}
	sizeOf = func(v *ir.Value) (n uint64, ok bool) {
		d := from[v]
		if d == nil {
			return 0, false
		}
		switch d.Op {
		case ir.OpConst:
			return uint64(len(d.Const.Data)), v.Type.Kind() == avm.Bytes
		case avm.Hole:
			return uint64(avm.HoleSize(d.Imm[0])), true
		case ir.OpView:
			return size(d.Args[0])
		case ir.OpGet:
			if of := sets[d.Local]; len(of) == 1 && !given[d.Local] {
				return size(of[0])
			}
		case "concat":
			x, first := size(d.Args[0])
			y, second := size(d.Args[1])
			return x + y, first && second
		case "bzero":
			return number(d.Args[0])
		case "extract3":
			_, whole := size(d.Args[0])
			n, ok := number(d.Args[2])
			return n, whole && ok
		case "substring3":
			_, whole := size(d.Args[0])
			at, first := number(d.Args[1])
			end, last := number(d.Args[2])
			return end - at, whole && first && last && end >= at
		}
		return 0, false
	}
	// check looks at one operand of in. Behind a parameter this is the one of each
	// call, if every call comes to in.
	told := map[int]bool{}
	type operand struct {
		in    *ir.Instr
		v     *ir.Value
		takes avm.Lengths
	}
	checked := map[operand]bool{}
	var check func(in *ir.Instr, v *ir.Value, what string, takes avm.Lengths)
	check = func(in *ir.Instr, v *ir.Value, what string, takes avm.Lengths) {
		if checked[operand{in, v, takes}] {
			return
		}
		checked[operand{in, v, takes}] = true
		if n, ok := size(v); ok && !takes.Has(n) && !told[from[v].Span.Start] {
			told[from[v].Span.Start] = true
			u.report(u.pos(from[v].Span.Start), "E_TYPE", "this %s has %d bytes, but the instruction needs %s, so every run would fail here", what, n, takes)
		}
		for from[v] != nil && from[v].Op == ir.OpView {
			v = from[v].Args[0]
		}
		d, f := from[v], first[in]
		if d == nil || d.Op != ir.OpGet || f == nil || len(sets[d.Local]) > 0 {
			return
		}
		if i := slices.Index(f.Params, d.Local); i >= 0 {
			for _, call := range calls[f] {
				check(call, call.Args[i], what, takes)
			}
		}
	}
	for _, in := range code {
		for i, name := range strings.Fields(operands[in.Op]) {
			if takes, ok := avm.Ops[in.Op].Lengths(in.Imm, i); ok {
				check(in, in.Args[i], name, takes)
			}
		}
		if in.Op == "len" {
			if m := u.rsa[in.Args[0]]; m.bytes > 0 {
				check(in, in.Args[0], m.what, avm.Lengths{Least: m.bytes, Most: m.bytes})
			}
		}
	}
}
