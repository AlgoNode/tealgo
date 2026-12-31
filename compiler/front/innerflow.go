package front

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// region is one source loop. Its body lies between the two blocks.
type region struct {
	head, end *ir.Block
	at        avm.Span
	turns     uint64 // if sure, the turns that the code does not show
	sure      bool
}

// group is what is known on every path about the inner group under
// construction and about the results of the last submitted one.
type group struct {
	open   bool
	sealed bool // the current member is complete and can no longer change
	fee    bool
	kind   uint64
	set    [256]bool // scalar fields of the current member by number
	member any       // the instruction that began it, or the block where several met
	from   int       // source offset where the group began
	count  int       // members on every path
	view   int       // members of the last submission that can be read
	lost   bool      // an error was reported, so stay quiet until the next group
}

type innerFlow struct {
	*unit
	touches func(*ir.Func) string // finds builder steps behind a call
	before  map[*ir.Block][]*ir.Block
	index   map[*ir.Block]int
	heads   map[*ir.Block]region
	ends    map[*ir.Block]bool
	in, out map[*ir.Block]group
	faults  map[int]string // of the steps in this pass, by source offset
	clashes map[*ir.Block]bool
}

// builders follows the inner builder through every function.
func (u *unit) builders(app *App) {
	broken := func(d Diagnostic) bool { return d.ID != "E_READONLY" && d.ID != "E_CLEAR" }
	if slices.ContainsFunc(u.errs, broken) {
		return // the code of a failed statement is incomplete
	}
	steps := effects{"itxn_begin": buildsInner, "itxn_next": buildsInner, "itxn_field": buildsInner,
		ir.OpDefaultFee: buildsInner, "itxn_submit": buildsInner}
	c := &innerFlow{unit: u, touches: steps.reach(), heads: map[*ir.Block]region{}, ends: map[*ir.Block]bool{}, clashes: map[*ir.Block]bool{}}
	for _, r := range u.regions {
		c.heads[r.head], c.ends[r.end] = r, true
	}
	c.function(app.Approval)
	if app.Clear != nil {
		c.function(app.Clear)
	}
	for _, f := range u.funcs {
		if len(u.marks[f.decl]) == 0 {
			c.function(f.fn)
		}
	}
}

func (c *innerFlow) function(f *ir.Func) {
	c.before, c.index = map[*ir.Block][]*ir.Block{}, map[*ir.Block]int{}
	c.in, c.out = map[*ir.Block]group{}, map[*ir.Block]group{}
	for i, b := range f.Blocks {
		c.index[b] = i
		for _, to := range b.To {
			if !slices.Contains(c.before[to], b) {
				c.before[to] = append(c.before[to], b)
			}
		}
	}
	// Facts only weaken from pass to pass, so the passes settle.
	for changed := true; changed; {
		c.faults, changed = map[int]string{}, false
		for _, b := range f.Blocks {
			g := c.enter(b)
			for i := range b.Code {
				c.step(&g, b.Code, i)
			}
			if done := b.Exit == ir.Return || b.Exit == ir.Finish && !c.rejects[b]; done && g.open {
				c.fault(&g, b.Span.Start, "the inner group is not submitted")
			}
			if old, seen := c.out[b]; !seen || old != g {
				c.out[b], changed = g, true
			}
		}
	}
	for at, reason := range c.faults {
		c.report(c.pos(at), "E_INNER", "%s", reason)
	}
}

// fault notes one error. The group is ignored from there on.
func (c *innerFlow) fault(g *group, at int, format string, args ...any) {
	c.faults[at] = fmt.Sprintf(format, args...)
	*g = lost
}

var lost = group{lost: true, view: maxGroup}

// enter joins the paths that lead to b.
func (c *innerFlow) enter(b *ir.Block) (g group) {
	if c.clashes[b] {
		return lost
	}
	_, head := c.heads[b]
	first := true
	if old, seen := c.in[b]; seen && head {
		g, first = old, false // what a turn has shown stays known
	}
	for _, p := range c.before[b] {
		if _, seen := c.out[p]; !seen {
			continue
		}
		next := c.leave(p, b)
		switch {
		case first:
			g, first = next, false
		case head && next.lost: // a turn failed, which says nothing about the first
		default:
			var clash string
			if g, clash = join(g, next, b, head || c.ends[b]); clash != "" {
				c.clashes[b] = true
				c.report(c.pos(p.Span.Start), "E_INNER", "%s", clash)
				return lost
			}
		}
	}
	c.in[b] = g
	return g
}

// leave is the state of p on its way to a successor. The path out of a loop
// has taken as many turns as the bound says, unless a turn never completes.
func (c *innerFlow) leave(p, to *ir.Block) group {
	g := c.out[p]
	r, head := c.heads[p]
	turns, known := bound(p)
	if r.sure {
		turns, known = r.turns, true
	}
	if !head || to != r.end || !known || g.lost {
		return g
	}
	count, view, any := maxGroup, maxGroup, false
	for _, q := range c.before[p] {
		o, seen := c.out[q]
		if back := c.index[q] > c.index[p]; !seen || back != (turns > 0) {
			continue // zero turns come from above the loop, others from its last turn
		}
		if o.lost {
			return lost
		}
		count, view, any = min(count, o.count), min(view, o.view), true
	}
	if any {
		g.view = view
		if g.open && turns > 0 {
			g.count = min(maxGroup, g.count+max(0, count-g.count)*int(min(turns, maxGroup)))
		}
	}
	return g
}

// bound reads the number of turns of a loop with constants alone.
func bound(head *ir.Block) (uint64, bool) {
	if code := head.Code; head.Turns != avm.Unbounded && len(code) == 3 && code[1].Op == ir.OpConst {
		return min(code[1].Const.Word, head.Turns), true
	}
	return 0, false
}

// join merges two paths at b. Around a loop, a member stays open to changes
// only if it is the same one, not just an equal one.
func join(x, y group, b *ir.Block, loop bool) (group, string) {
	count, view, from := min(x.count, y.count), min(x.view, y.view), min(x.from, y.from)
	switch {
	case x.lost || y.lost:
		return lost, ""
	case x.open != y.open:
		return lost, "an inner group is open on only one of the paths that meet here"
	case x.open:
		same := x
		same.member, same.count, same.view, same.from = y.member, y.count, y.view, y.from
		if same != y || loop && x.member != y.member {
			if !x.fee || !y.fee {
				return lost, "different inner transactions meet here before their fee is chosen"
			}
			x = group{open: true, sealed: true, fee: true}
		} else if x.member != y.member {
			x.member = b
		}
	}
	x.count, x.view, x.from = count, view, from
	return x, ""
}

func (c *innerFlow) step(g *group, code []*ir.Instr, i int) {
	in := code[i]
	at := in.Span.Start
	if g.lost && in.Op != "itxn_begin" {
		return
	}
	switch in.Op {
	case "itxn_begin":
		if g.open {
			c.fault(g, at, "the inner group before is not submitted")
			return
		}
		*g = group{open: true, member: in, from: at, count: 1}
	case "itxn_next", "itxn_submit":
		if !g.open {
			c.fault(g, at, "no inner group is open")
			return
		}
		if !g.fee {
			c.fault(g, at, "ambiguous fee: the inner transaction before needs InnerFee or InnerDefaultFee")
			return
		}
		if in.Op == "itxn_next" {
			*g = group{open: true, member: in, from: g.from, count: min(g.count+1, maxGroup)}
			return
		}
		for _, r := range c.regions {
			if r.at.Start <= at && at < r.at.End && g.from < r.at.Start {
				c.fault(g, at, "a loop cannot submit an inner group that was open before it")
				return
			}
		}
		*g = group{view: g.count}
	case "itxn_field", ir.OpDefaultFee:
		c.field(g, code, i)
	case "gitxn", "gitxna", "gitxnas":
		if g.view == 0 {
			c.fault(g, at, "no submitted inner group is certain here")
		} else if j, _ := strconv.Atoi(in.Imm[0]); j >= g.view {
			c.fault(g, at, "only %d inner transactions are certain here", g.view)
		}
	case ir.OpCall:
		if c.touches(in.Callee) == "" {
			return
		}
		if g.open {
			c.fault(g, at, "%s builds inner transactions while a group is open", in.Callee.Name)
			return
		}
		g.view = 0
	}
}

func (c *innerFlow) field(g *group, code []*ir.Instr, i int) {
	in := code[i]
	at := in.Span.Start
	switch {
	case !g.open:
		c.fault(g, at, "no inner group is open")
	case g.sealed:
		c.fault(g, at, "different inner transactions met before, so only InnerNext or InnerSubmit can follow")
	case in.Op == ir.OpDefaultFee || in.Imm[0] == "Fee":
		if g.fee {
			c.fault(g, at, "the fee is already chosen")
			return
		}
		g.fee = true
	case in.Imm[0] == "TypeEnum":
		g.kind = code[i-1].Const.Word // member pushes it right before
	case avm.Ops["gitxna"].Types[in.Imm[0]] != "": // arrays grow
	default:
		n := avm.Ops["itxn_field"].Codes[in.Imm[0]]
		if g.set[n] {
			c.fault(g, at, "%s is already set", in.Imm[0])
			return
		}
		g.set[n] = true
	}
}
