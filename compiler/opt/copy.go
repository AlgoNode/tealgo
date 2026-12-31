package opt

import "github.com/AlgoNode/tealgo/compiler/ir"

// copier duplicates functions, so that passes can rewrite the copy, and puts
// the chosen callees in place of their calls.
type copier struct {
	inline map[*ir.Func]bool
	chain  map[*ir.Block]bool // matches to write as comparisons
	fixed  ir.Fixed           // parameters to leave out of functions that stay
	done   map[*ir.Func]*ir.Func
}

func (c *copier) function(f *ir.Func) *ir.Func {
	if out := c.done[f]; out != nil {
		return out
	}
	out := new(ir.Func)
	*out = *f
	out.Blocks = duplicate(f.Blocks, 0)
	for i, b := range f.Blocks {
		if c.chain[b] {
			compare(out, out.Blocks[i])
		}
	}
	leave(out, c.fixed[f])
	own := out.Slots
	c.done[f] = out
	start := map[*ir.Block]*ir.Block{} // of the code that a call has cut in two
	for i := 0; i < len(out.Blocks); i++ {
		b := out.Blocks[i]
		for j, in := range b.Code {
			if in.Op != ir.OpCall {
				continue
			}
			callee := c.function(in.Callee)
			if !c.inline[in.Callee] {
				in.Args = others(in.Args, c.fixed[in.Callee])
				in.Callee = callee
				continue
			}
			// The callee gets slots above those of the caller, as in a real call.
			out.Slots = max(out.Slots, own+callee.Slots)
			rest := &ir.Block{Params: in.Res, Code: b.Code[j+1:], Exit: b.Exit, Args: b.Args, Cases: b.Cases, To: b.To, Span: b.Span, Note: b.Note, Text: b.Text, Log: b.Log}
			body := duplicate(callee.Blocks, own)
			if start[rest] = start[b]; start[rest] == nil {
				start[rest] = b
			}
			if head := start[rest]; !straight(body[0]) {
				head.Counts, head.Falls = 0, false // the test of the loop is not the next one any more
			}
			b.Code = b.Code[:j:j]
			for k, p := range callee.Params {
				b.Code = append(b.Code, &ir.Instr{Op: ir.OpSet, Local: moved(p, own), Args: in.Args[k : k+1], Span: in.Span, Note: "parameters"})
			}
			b.Exit, b.Args, b.Cases, b.To, b.Span, b.Text, b.Log = ir.Jump, nil, nil, []*ir.Block{body[0]}, in.Span, "", ""
			for _, x := range body {
				if x.Exit == ir.Return {
					x.Exit, x.To = ir.Jump, []*ir.Block{rest}
				}
			}
			out.Blocks = append(append(out.Blocks[:i+1:i+1], append(body, rest)...), out.Blocks[i+1:]...)
			i += len(body) // the rest follows as a block of its own
			break
		}
	}
	return out
}

// straight reports a function without a branch from b to its end.
func straight(b *ir.Block) bool {
	seen := map[*ir.Block]bool{}
	for ; b.Exit == ir.Jump && !seen[b]; b = b.To[0] {
		seen[b] = true
	}
	return b.Exit == ir.Return
}

// compare writes a match as a chain of comparisons in the order of its cases.
// The subject goes to a local.
func compare(f *ir.Func, b *ir.Block) {
	subject, cases, to := b.Args[0], b.Cases, b.To
	l := &ir.Local{Name: ".subject", Type: subject.Type, Slot: f.Slots}
	f.Slots++
	add := func(in ir.Instr, t ir.Type) *ir.Value {
		in.Span, in.Note, in.Res = b.Span, b.Note, []*ir.Value{{Type: t}}
		b.Code = append(b.Code, &in)
		return in.Res[0]
	}
	b.Code = append(b.Code, &ir.Instr{Op: ir.OpSet, Local: l, Args: b.Args, Span: b.Span, Note: b.Note})
	for i, c := range cases {
		x := add(ir.Instr{Op: ir.OpGet, Local: l}, l.Type)
		y := add(ir.Instr{Op: ir.OpConst, Const: c}, c.Type)
		next := to[len(cases)]
		if i+1 < len(cases) {
			next = &ir.Block{Span: b.Span, Note: b.Note}
			f.Blocks = append(f.Blocks, next)
		}
		same := add(ir.Instr{Op: "==", Args: []*ir.Value{x, y}}, ir.Bool)
		b.Exit, b.Args, b.Cases, b.To = ir.Branch, []*ir.Value{same}, nil, []*ir.Block{to[i], next}
		b = next
	}
}

func moved(l *ir.Local, by int) *ir.Local {
	return &ir.Local{Name: l.Name, Type: l.Type, Slot: l.Slot + by}
}

// duplicate copies blocks with the values they define and moves locals up.
func duplicate(blocks []*ir.Block, by int) []*ir.Block {
	values, targets := map[*ir.Value]*ir.Value{}, map[*ir.Block]*ir.Block{}
	copied := func(vs []*ir.Value) []*ir.Value {
		var out []*ir.Value
		for _, v := range vs {
			if values[v] != nil {
				v = values[v]
			}
			out = append(out, v)
		}
		return out
	}
	define := func(vs []*ir.Value) {
		for _, v := range vs {
			w := *v
			values[v] = &w
		}
	}
	var out []*ir.Block
	for _, b := range blocks {
		targets[b] = &ir.Block{}
		out = append(out, targets[b])
		define(b.Params)
		for _, in := range b.Code {
			define(in.Res)
		}
	}
	for i, b := range blocks {
		to := out[i]
		*to = ir.Block{ID: b.ID, Params: copied(b.Params), Exit: b.Exit, Args: copied(b.Args), Cases: b.Cases, Span: b.Span, Note: b.Note, Text: b.Text, Log: b.Log, Turns: b.Turns, Counts: b.Counts, Falls: b.Falls, Loop: b.Loop}
		for _, t := range b.To {
			to.To = append(to.To, targets[t])
		}
		for _, in := range b.Code {
			x := *in
			x.Args, x.Res = copied(in.Args), copied(in.Res)
			if in.Local != nil {
				x.Local = moved(in.Local, by)
			}
			to.Code = append(to.Code, &x)
		}
	}
	return out
}
