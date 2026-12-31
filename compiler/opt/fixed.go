package opt

import (
	"math"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// constant finds the one constant that every call gives to parameter i of f. A
// call can also pass a parameter of its own function on, if the function is
// copied into its callers or does without that parameter itself.
func (g graph) constant(f *ir.Func, i int, inline map[*ir.Func]bool, fixed ir.Fixed) (ir.Const, bool) {
	var all []ir.Const
	for _, s := range g.sites[f] {
		d := g.def[s.from][s.args[i]]
		for d != nil && d.Op == ir.OpView {
			d = g.def[s.from][d.Args[0]]
		}
		if d == nil {
			return ir.Const{}, false
		}
		c := d.Const
		if d.Op != ir.OpConst {
			own := slices.IndexFunc(s.from.Params, func(p *ir.Local) bool { return d.Op == ir.OpGet && p.Slot == d.Local.Slot })
			if own < 0 || assigned(s.from, s.from.Params[own]) {
				return ir.Const{}, false
			}
			if s.from == f && own == i {
				continue // a recursive call gives what it got
			}
			var ok bool
			if c, ok = fixed[s.from][own]; !ok && inline[s.from] {
				c, ok = g.constant(s.from, own, inline, fixed)
			}
			if !ok {
				return ir.Const{}, false
			}
		}
		c.Type = f.Params[i].Type
		if all = append(all, c); c != all[0] {
			return ir.Const{}, false
		}
	}
	return append(all, ir.Const{})[0], len(all) > 0
}

func assigned(f *ir.Func, p *ir.Local) bool {
	return slices.ContainsFunc(f.Blocks, func(b *ir.Block) bool {
		return slices.ContainsFunc(b.Code, func(in *ir.Instr) bool { return in.Op == ir.OpSet && in.Local.Slot == p.Slot })
	})
}

// leave puts the constants of fixed parameters in the place of their reads. One
// that the function assigns starts with its constant instead. No loop starts in
// the first block.
func leave(f *ir.Func, fixed map[int]ir.Const) {
	const note = "parameters"
	var start []*ir.Instr
	for i, p := range f.Params {
		c, ok := fixed[i]
		if !ok {
			continue
		}
		if assigned(f, p) {
			v := &ir.Value{Type: p.Type}
			start = append(start, &ir.Instr{Op: ir.OpConst, Const: c, Res: []*ir.Value{v}, Note: note},
				&ir.Instr{Op: ir.OpSet, Local: p, Args: []*ir.Value{v}, Note: note})
			continue
		}
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op == ir.OpGet && in.Local.Slot == p.Slot {
					in.Op, in.Const, in.Local = ir.OpConst, c, nil
				}
			}
		}
	}
	f.Blocks[0].Code = append(start, f.Blocks[0].Code...)
	f.Params = others(f.Params, fixed)
}

// others returns a list without the entries of fixed parameters.
func others[T any](list []T, fixed map[int]ir.Const) []T {
	var out []T
	for i, x := range list {
		if _, ok := fixed[i]; !ok {
			out = append(out, x)
		}
	}
	return out
}

// dearer reports whether a run of code can cost more than one of old, which
// passes one more parameter to the function at label. The two differ only in
// instructions of one unit, so it counts them in each part without a branch, up
// to its end and to each assertion. The start of the function can have as many
// more as every call has less.
func dearer(code, old []avm.Ins, label string) bool {
	a, b := parts(code), parts(old)
	if len(a) != len(b) {
		return true
	}
	more, less := 0, math.MaxInt
	for i, x := range a {
		y := b[i]
		if x.end != y.end || (x.label == label) != (y.label == label) || len(x.counts) != len(y.counts) {
			return true
		}
		most, last := 0, 0
		for k, n := range x.counts {
			last = n - y.counts[k]
			most = max(most, last)
		}
		if x.end == "callsub" && x.to == label {
			less = min(less, -last)
		}
		if x.label == label {
			more = most
		} else if most > 0 {
			return true
		}
	}
	return more > max(less, 0)
}

// part is code that a label or a branch ends.
type part struct {
	label   string // at its start
	end, to string // the branch and its first target
	counts  []int  // of instructions up to each assertion and to the end
}

func parts(code []avm.Ins) []part {
	all, n := []part{{}}, 0
	next := func(label string) {
		all[len(all)-1].counts = append(all[len(all)-1].counts, n)
		all, n = append(all, part{label: label}), 0
	}
	for _, in := range code {
		if in.Label != "" {
			next(in.Label)
			continue
		}
		n++
		last := &all[len(all)-1]
		switch in.Op {
		case "assert":
			last.counts = append(last.counts, n)
		case "b", "bz", "bnz", "match", "switch", "callsub":
			last.end, last.to = in.Op, in.Imm[0]
			next("")
		case "return", "err", "retsub":
			last.end = in.Op
			next("")
		}
	}
	return all
}
