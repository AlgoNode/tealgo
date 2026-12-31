package front

import (
	"maps"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// This file finds methods that change something and never test who calls. It is
// a hint for the manifest, since many methods are meant for everybody.
//
// What is computed from the sender of a transaction, the calling application or
// the check of a signature carries a mark, also what storage has under such a
// key. A method tests the caller if an assertion or a subtraction uses a marked
// value, or a branch whose ways differ in what they refuse or change. It does
// not matter on which path, or for which values it fails.

// localSlot is a local of a function or, below zero, one of its results.
type localSlot struct {
	fn *ir.Func
	n  int
}

// names reports whether an instruction yields who calls or signs.
func names(in *ir.Instr) bool {
	switch in.Op {
	case "txn", "gtxn", "gtxns":
		return slices.Contains(in.Imm, "Sender")
	case "global":
		return strings.HasPrefix(in.Imm[0], "CallerApplication")
	}
	return strings.HasPrefix(in.Op, "ed25519verify") || strings.HasSuffix(in.Op, "_verify")
}

// callers follows the marks through the code of one method.
type callers struct {
	owner map[*ir.Block]*ir.Func // the code of the method, with its helpers
	code  []*ir.Block
	from  map[*ir.Value]*ir.Instr
	marks map[any]bool // of *ir.Value, localSlot and the names of scratch slots
	after map[*ir.Block]map[*ir.Block]bool
}

func (c *callers) add(f *ir.Func, list []*ir.Block) {
	for _, b := range list {
		if c.owner[b] != nil {
			continue
		}
		c.owner[b] = f
		c.code = append(c.code, b)
		for _, in := range b.Code {
			for _, v := range in.Res {
				c.from[v] = in
			}
			if in.Op == ir.OpCall && !layoutCheck(in.Callee) {
				c.add(in.Callee, in.Callee.Blocks)
			}
		}
	}
}

// layoutCheck tells whether f only checks the encoding of a value, see check.
func layoutCheck(f *ir.Func) bool { return strings.HasPrefix(f.Name, ".check") }

func (c *callers) marked(vs []*ir.Value) bool {
	return slices.ContainsFunc(vs, func(v *ir.Value) bool { return c.marks[v] })
}

func (c *callers) mark(to any, on bool) {
	if on {
		c.marks[to] = true
	}
}

// step carries the marks over one block. If all is set, everything that the
// block assigns depends on the caller, because a test of the caller leads to it.
func (c *callers) step(b *ir.Block, all bool) {
	f := c.owner[b]
	for _, in := range b.Code {
		switch in.Op {
		case ir.OpGet:
			c.mark(in.Res[0], c.marks[localSlot{f, in.Local.Slot}])
		case ir.OpSet:
			c.mark(localSlot{f, in.Local.Slot}, all || c.marks[in.Args[0]])
		case "load":
			c.mark(in.Res[0], c.marks[in.Imm[0]])
		case "store":
			c.mark(in.Imm[0], all || c.marks[in.Args[0]])
		case "len": // of an encoding, which says nothing about the caller
		case ir.OpCall:
			for i, p := range in.Callee.Params {
				c.mark(localSlot{in.Callee, p.Slot}, c.marks[in.Args[i]])
			}
			for i, v := range in.Res {
				c.mark(v, c.marks[localSlot{in.Callee, -1 - i}])
			}
		default:
			for _, v := range in.Res {
				c.mark(v, names(in) || c.marked(in.Args))
			}
		}
	}
	switch b.Exit {
	case ir.Jump:
		for i, v := range b.To[0].Params {
			c.mark(v, all || c.marks[b.Args[i]])
		}
	case ir.Return:
		for i, v := range b.Args {
			c.mark(localSlot{f, -1 - i}, all || c.marks[v])
		}
	}
}

// always returns the blocks that every way from b to an end passes.
func (c *callers) always(b *ir.Block) map[*ir.Block]bool {
	if all, ok := c.after[b]; ok {
		return all
	}
	reach := reachFrom(b.To, nil)
	reach[b] = true
	order := slices.DeleteFunc(slices.Clone(c.code), func(x *ir.Block) bool { return !reach[x] })
	for _, x := range order {
		c.after[x] = maps.Clone(reach)
	}
	for changed := true; changed; {
		changed = false
		for i := len(order) - 1; i >= 0; i-- {
			x := order[i]
			now := common(x.To, c.after)
			now[x] = true
			if len(now) != len(c.after[x]) {
				c.after[x], changed = now, true
			}
		}
	}
	return c.after[b]
}

// common returns the blocks that are in the sets of all given ones.
func common(list []*ir.Block, sets map[*ir.Block]map[*ir.Block]bool) map[*ir.Block]bool {
	both := map[*ir.Block]bool{}
	if len(list) > 0 {
		for b := range sets[list[0]] {
			if !slices.ContainsFunc(list[1:], func(o *ir.Block) bool { return !sets[o][b] }) {
				both[b] = true
			}
		}
	}
	return both
}

// reachFrom returns the blocks on all ways from the given ones up to those in stop.
func reachFrom(list []*ir.Block, stop map[*ir.Block]bool) map[*ir.Block]bool {
	found, todo := map[*ir.Block]bool{}, slices.Clone(list)
	for len(todo) > 0 {
		b := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if !found[b] && !stop[b] {
			found[b] = true
			todo = append(todo, b.To...)
		}
	}
	return found
}

// decided returns the blocks that run or not by the outcome of a branch.
func (c *callers) decided(b *ir.Block) map[*ir.Block]bool {
	stop := maps.Clone(c.always(b))
	delete(stop, b) // it can lead back to itself
	return reachFrom(b.To, stop)
}

// change returns what an instruction changes for others than the caller.
func (c *callers) change(in *ir.Instr) string {
	what, key := writes.of(in), 0 // the operand that names the account or the box
	if strings.HasPrefix(in.Op, "app_box_") {
		key = 1
	}
	if what == writesState && in.Op != "app_global_put" && in.Op != "app_global_del" && c.marks[in.Args[key]] {
		return ""
	}
	return what
}

// layout tells whether a value comes from nothing but constants and lengths.
func (c *callers) layout(v *ir.Value) bool {
	in := c.from[v]
	if in == nil {
		return false
	}
	switch in.Op {
	case ir.OpConst, "len":
		return true
	case "==", "+", "*", "&&", "!":
		return !slices.ContainsFunc(in.Args, func(v *ir.Value) bool { return !c.layout(v) })
	}
	return false
}

// matters tells whether blocks refuse or change something, also in a helper.
func (c *callers) matters(blocks map[*ir.Block]bool, seen map[*ir.Func]bool) bool {
	for b := range blocks {
		switch b.Exit {
		case ir.Trap:
			return true
		case ir.Finish:
			if in := c.from[b.Args[0]]; in == nil || in.Op != ir.OpConst || in.Const.Type.Kind() != avm.Word || in.Const.Word == 0 {
				return true
			}
		}
		for _, in := range b.Code {
			if in.Op == "assert" && !c.layout(in.Args[0]) || c.change(in) != "" {
				return true
			}
			if f := in.Callee; f != nil && !layoutCheck(f) && !seen[f] {
				seen[f] = true
				all := map[*ir.Block]bool{}
				for _, b := range f.Blocks {
					all[b] = true
				}
				if c.matters(all, seen) {
					return true
				}
			}
		}
	}
	return false
}

// openly lists what the code of a method changes if no test in it depends on the
// caller. The changes that the ledger makes for an action are among them. Data
// under a key or in an account that comes from the caller are left out.
func openly(entry *ir.Func, body []*ir.Block, bindings []Binding) []string {
	if !slices.ContainsFunc(bindings, func(b Binding) bool { return !b.Create }) {
		return nil // whoever creates an application is its creator
	}
	c := &callers{owner: map[*ir.Block]*ir.Func{}, from: map[*ir.Value]*ir.Instr{}, marks: map[any]bool{}, after: map[*ir.Block]map[*ir.Block]bool{}}
	c.add(entry, body)
	tests := func(b *ir.Block) bool { return (b.Exit == ir.Branch || b.Exit == ir.Match) && c.marked(b.Args) }
	for before := -1; before != len(c.marks); {
		before = len(c.marks)
		for _, b := range c.code {
			c.step(b, false)
		}
		if before != len(c.marks) {
			continue
		}
		for _, b := range c.code {
			if tests(b) {
				for d := range c.decided(b) {
					c.step(d, true)
				}
			}
		}
	}
	found := map[string]bool{}
	for _, b := range c.code {
		if b.Exit == ir.Finish && c.marked(b.Args) || tests(b) && c.matters(c.decided(b), map[*ir.Func]bool{}) {
			return nil
		}
		for _, in := range b.Code {
			if (in.Op == "assert" || in.Op == "-" || in.Op == "b-") && c.marked(in.Args) {
				return nil
			}
			if what := c.change(in); what != "" {
				found[what] = true
			}
		}
	}
	for _, b := range bindings {
		if what := map[int]string{4: "updates the application", 5: "deletes the application"}[int(b.Action)]; what != "" && !b.Create {
			found[what] = true
		}
	}
	return slices.Sorted(maps.Keys(found))
}
