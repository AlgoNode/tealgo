package compiler

import (
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Byte math by what it reads. A number is the same with zeros in front, and
// the results have none.
var (
	sums     = []string{"b+", "b-", "b*", "b/", "b%", "bsqrt"}
	compares = []string{"b==", "b!=", "b<", "b<=", "b>", "b>="}
)

// native fits all programs of a contract to a target whose byte math has a limit and a high
// fixed price. It drops the checks of legacyuint operands, which the operation
// behind them does itself, and additions of nothing that only remove zeros
// which are not there or which nobody sees. Such an addition is a view then.
// The programs can share functions, so what one of them sees counts for all.
// Another build can read the same functions, for the same target or another
// one. So the caller calls undo when its programs are done.
func native(entries ...*ir.Func) (undo func()) {
	var all []*ir.Func
	seen := map[*ir.Func]bool{}
	code := map[*ir.Block][]*ir.Instr{}
	var visit func(f *ir.Func)
	visit = func(f *ir.Func) {
		seen[f] = true
		all = append(all, f)
		for _, b := range f.Blocks {
			code[b] = b.Code
			b.Code = slices.DeleteFunc(slices.Clone(b.Code), func(in *ir.Instr) bool { return in.Limit })
			for _, in := range b.Code {
				if in.Callee != nil && !seen[in.Callee] {
					visit(in.Callee)
				}
			}
		}
	}
	for _, entry := range entries {
		if !seen[entry] {
			visit(entry)
		}
	}

	// A place is a value, a local slot or a result of a function. Places that
	// can pass a value on are linked.
	type place struct {
		v    *ir.Value
		f    *ir.Func
		slot int // or ^i for the result i
	}
	next, before := map[place][]place{}, map[place][]place{}
	link := func(from, to place) {
		next[from], before[to] = append(next[from], to), append(before[to], from)
	}
	value := func(v *ir.Value) place { return place{v: v} }
	def := map[*ir.Value]*ir.Instr{}
	var shown, padded []place // where zeros in front show, and where they can come from
	for _, f := range all {
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				for _, v := range in.Res {
					def[v] = in
				}
				switch {
				case in.Op == ir.OpView:
					link(value(in.Args[0]), value(in.Res[0]))
				case in.Op == ir.OpSet:
					link(value(in.Args[0]), place{f: f, slot: in.Local.Slot})
				case in.Op == ir.OpGet:
					link(place{f: f, slot: in.Local.Slot}, value(in.Res[0]))
				case in.Op == ir.OpCall:
					for i, v := range in.Args {
						link(value(v), place{f: in.Callee, slot: in.Callee.Params[i].Slot})
					}
					for i, v := range in.Res {
						link(place{f: in.Callee, slot: ^i}, value(v))
					}
				case slices.Contains(sums, in.Op), slices.Contains(compares, in.Op):
				default:
					for _, v := range in.Args {
						shown = append(shown, value(v))
					}
					if in.Op == ir.OpConst && !strings.HasPrefix(in.Const.Data, "\x00") {
						break
					}
					for _, v := range in.Res {
						padded = append(padded, value(v))
					}
				}
			}
			for i, v := range b.Args {
				switch b.Exit {
				case ir.Jump:
					link(value(v), value(b.To[0].Params[i]))
				case ir.Return:
					link(value(v), place{f: f, slot: ^i})
				default:
					shown = append(shown, value(v))
				}
			}
		}
	}
	// reach marks everything that the links lead to.
	reach := func(from []place, links map[place][]place) map[place]bool {
		out := map[place]bool{}
		for len(from) > 0 {
			at := from[len(from)-1]
			if from = from[:len(from)-1]; !out[at] {
				out[at] = true
				from = append(from, links[at]...)
			}
		}
		return out
	}
	show, pad := reach(shown, before), reach(padded, next)
	for _, f := range all {
		for _, b := range f.Blocks {
			for i, in := range b.Code {
				if in.Op != "b+" {
					continue
				}
				x, zero := in.Args[0], def[in.Args[1]]
				if zero == nil || zero.Op != ir.OpConst || zero.Const.Data != "" {
					continue
				}
				// An addition in legacyuint still traps for a long operand, as
				// nothing else checks it now.
				bits, _ := x.Type.Number()
				short := bits > 0 || def[x] != nil && def[x].Op == "itob"
				res := in.Res[0]
				if !pad[value(x)] && (short || res.Type != ir.Legacy) || short && !show[value(res)] {
					view := *in
					view.Op, view.Args = ir.OpView, in.Args[:1]
					b.Code[i] = &view
				}
			}
		}
	}
	return func() {
		for b, was := range code {
			b.Code = was
		}
	}
}
