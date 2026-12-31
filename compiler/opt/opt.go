// Package opt makes programs smaller without changing what they do. Its passes
// rewrite TGIR in place, one function at a time, and never move, merge or drop
// an operation that can fail or that touches state. Package prove compares the
// result with the original TGIR in every build.
package opt

import (
	"errors"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/backend"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// tiny is the most instructions of a function that is worth copying into
// several callers.
const tiny = 12

// Program returns the smallest of several translations of entry. The direct
// one comes first and alone decides whether the program is accepted. The TGIR
// of the result is entry or a form of it with shared route checks. It never
// shows a cheaper lookup, which only package prove can recognize in the code,
// nor the parameters that the code does without, which follow it.
func Program(entry *ir.Func, l Lookup) ([]avm.Ins, *ir.Func, ir.Fixed, error) {
	best, err := backend.Program(entry)
	if err != nil {
		return nil, nil, nil, err
	}
	size, err := length(best)
	if err != nil {
		return nil, nil, nil, err
	}
	of, most, split := entry, size, false
	inline, chain, wide, chosen := map[*ir.Func]bool{}, map[*ir.Block]bool{}, false, false
	attempt := func() (bool, error) {
		code, err := translate(entry, inline, chain, wide, split, nil, nil)
		n, ok, err := fits(code, err, most)
		if ok {
			best, size, most, of, chosen = code, n, n, entry, wide
		}
		return ok, err
	}
	// Functions with one caller nearly always shrink when they move into it.
	var several []*ir.Func
	calls, cycles := callers(entry), ir.Cycles(entry)
	for _, f := range calls.order {
		if cycles[f] != 0 {
			continue // its body would never end
		}
		if calls.count[f] == 1 {
			inline[f] = true
		} else if instructions(f) <= tiny || calls.fixed(f) {
			several = append(several, f)
		}
	}
	if _, err := attempt(); err != nil {
		return nil, nil, nil, err
	}
	if shared := share(entry); shared != nil {
		plain := entry
		entry = shared
		if ok, err := attempt(); err != nil {
			return nil, nil, nil, err
		} else if !ok {
			entry = plain
		}
	}
	for _, f := range several {
		inline[f] = true
		ok, err := attempt()
		if err != nil {
			return nil, nil, nil, err
		}
		if !ok {
			delete(inline, f)
		}
	}
	wide = true
	if _, err := attempt(); err != nil {
		return nil, nil, nil, err
	}
	// Several values of one case can take fewer bytes as comparisons.
	wide = chosen
	for _, f := range append(calls.order, entry) {
		for _, b := range f.Blocks {
			if !b.Several {
				continue
			}
			chain[b], most = true, size-1
			ok, err := attempt()
			if err != nil {
				return nil, nil, nil, err
			}
			if !ok {
				delete(chain, b)
			}
		}
	}
	// So can logged errors with a common prefix.
	if slices.ContainsFunc(best, func(in avm.Ins) bool { return in.Fail != nil }) {
		split, most = true, size-1
		if ok, err := attempt(); err != nil {
			return nil, nil, nil, err
		} else if !ok {
			split = false
		}
	}
	// The dearer plans come first. A smaller one can still fit the pages.
	var quick func(*ir.Func) bool
	for price := l.price(); price > 0 && l.Label > 0; price /= 2 {
		saved := 0.0
		cheaper := func(f *ir.Func) bool {
			saved = lookup(f, l, price)
			return saved > 0
		}
		code, err := translate(of, inline, chain, chosen, split, nil, cheaper)
		if errors.Is(err, backend.ErrScratch) || errors.Is(err, avm.ErrStack) || saved == 0 {
			break
		}
		if err != nil {
			return nil, nil, nil, err
		}
		n, err := length(code)
		if err == nil && (l.Force || float64(n-size) <= float64(price)*saved && l.pages(n) <= l.pages(size)) {
			best, size, quick = code, n, cheaper
			break
		}
		if err != nil && !errors.Is(err, avm.ErrFar) {
			return nil, nil, nil, err
		}
	}
	// All other choices are made. If fewer bytes changed them, a method could
	// get dearer.
	fixed := ir.Fixed{}
	for _, f := range slices.Backward(calls.order) {
		if !f.Library || inline[f] {
			continue
		}
		for i := range f.Params {
			c, ok := calls.constant(f, i, inline, fixed)
			if !ok {
				continue
			}
			if fixed[f] == nil {
				fixed[f] = map[int]ir.Const{}
			}
			fixed[f][i] = c
			code, err := translate(of, inline, chain, chosen, split, fixed, quick)
			n, ok, err := fits(code, err, size)
			if err != nil {
				return nil, nil, nil, err
			}
			if ok && !dearer(code, best, "f_"+f.Name) {
				best, size = code, n
			} else {
				delete(fixed[f], i)
			}
		}
	}
	return best, of, fixed, nil
}

// fits measures the code of a variant and refuses one of more than most bytes
// or without a place for its values.
func fits(code []avm.Ins, err error, most int) (int, bool, error) {
	if errors.Is(err, backend.ErrScratch) || errors.Is(err, avm.ErrStack) {
		return 0, false, nil // values that wait on the stack can need more room
	}
	if err != nil {
		return 0, false, err
	}
	n, err := length(code)
	if errors.Is(err, avm.ErrFar) {
		return 0, false, nil
	}
	return n, err == nil && n <= most, err
}

func length(code []avm.Ins) (int, error) {
	program, _, err := avm.V14.Encode(code) // as long as for any other target
	return len(program), err
}

// translate makes the code of entry. The last pass, if there is one, gets the
// finished entry and reports whether it changed something.
func translate(entry *ir.Func, inline map[*ir.Func]bool, chain map[*ir.Block]bool, wide, split bool, fixed ir.Fixed, last func(*ir.Func) bool) ([]avm.Ins, error) {
	c := copier{inline: inline, chain: chain, fixed: fixed, done: map[*ir.Func]*ir.Func{}}
	source := entry
	entry = c.function(entry)
	for f, copied := range c.done {
		if !inline[f] {
			if copied != entry {
				simplify(copied, wide, nil)
			} else {
				simplify(copied, wide, last)
			}
		}
	}
	return backend.Small(entry, source, split)
}

type graph struct {
	order []*ir.Func // callees first
	count map[*ir.Func]int
	loose map[*ir.Func]map[int]bool // parameters that some call gives no constant
	sites map[*ir.Func][]site
	def   map[*ir.Func]map[*ir.Value]*ir.Instr
}

// site is one call.
type site struct {
	from *ir.Func
	args []*ir.Value
}

// fixed reports a function that first selects a case by a parameter which is
// a constant in every call. A copy of it keeps only one case.
func (g graph) fixed(f *ir.Func) bool {
	i := selector(f)
	return i >= 0 && !g.loose[f][i]
}

// selector finds the parameter by which f selects a case before it branches
// for another reason, itself or in a function that it calls, or returns -1.
func selector(f *ir.Func) int {
	b := f.Blocks[0]
	param := map[*ir.Value]int{}
	for _, in := range b.Code {
		if in.Op == ir.OpGet {
			for i, p := range f.Params {
				if p.Slot == in.Local.Slot {
					param[in.Res[0]] = i
				}
			}
		}
		if in.Op == ir.OpCall && in.Callee != f {
			if i := selector(in.Callee); i >= 0 {
				if own, ok := param[in.Args[i]]; ok {
					return own
				}
			}
		}
	}
	if b.Exit == ir.Match {
		if own, ok := param[b.Args[0]]; ok {
			return own
		}
	}
	return -1
}

// callers counts the calls of every private function that entry reaches.
func callers(entry *ir.Func) graph {
	g := graph{count: map[*ir.Func]int{}, loose: map[*ir.Func]map[int]bool{}, sites: map[*ir.Func][]site{}, def: map[*ir.Func]map[*ir.Value]*ir.Instr{}}
	seen := map[*ir.Func]bool{}
	var visit func(*ir.Func)
	visit = func(f *ir.Func) {
		seen[f] = true
		def := definitions(f)
		g.def[f] = def
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op != ir.OpCall {
					continue
				}
				g.count[in.Callee]++
				g.sites[in.Callee] = append(g.sites[in.Callee], site{f, in.Args})
				for i, v := range in.Args {
					if d := def[v]; d == nil || d.Op != ir.OpConst {
						if g.loose[in.Callee] == nil {
							g.loose[in.Callee] = map[int]bool{}
						}
						g.loose[in.Callee][i] = true
					}
				}
				if !seen[in.Callee] {
					visit(in.Callee)
					g.order = append(g.order, in.Callee)
				}
			}
		}
	}
	visit(entry)
	return g
}

func instructions(f *ir.Func) int {
	n := 0
	for _, b := range f.Blocks {
		n += len(b.Code)
	}
	return n
}
