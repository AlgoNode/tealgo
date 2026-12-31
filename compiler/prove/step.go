package prove

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Kinds of events that need no operation name.
const (
	learn  = "kind"   // the value must have a kind
	pass   = "assert" // the value must not be zero; a constant zero is fail
	branch = "branch" // way 1 is taken for a nonzero value
	choose = "choose" // way i is taken for the i-th of the constants, the last for others
	fail   = "err"
	finish = "return"
	back   = "retsub"
	call   = "callsub "
	other  = "op "
	// Both sides have run for longer than any group allows, so the path fails.
	endless = "endless"
)

// reach is the budget of 16 pooled signatures, the largest of all.
const reach = 16 * 20_000

// step runs both sides to their next event. It reports the end of a path.
func (p *prover) step() (bool, error) {
	eb, machine, err := p.machine()
	if err != nil {
		return false, err
	}
	ea, tgir, err := p.tgir(eb)
	if err != nil {
		return false, err
	}
	if !ea.same(eb) {
		if split, ok := p.lookup(ea, eb, machine); ok {
			return split, nil
		}
		return false, fmt.Errorf("source needs %s, code does %s", p.show(ea), p.show(eb))
	}
	both := func(way int, results []term) {
		tgir(way, results)
		machine(way, results)
	}
	what := ea.what
	switch {
	case strings.HasPrefix(what, learn):
		p.kinds[ea.args[0]] = avm.Kind(what[len(what)-1])
	case what == pass:
		p.true[ea.args[0]] = true
		both(0, nil)
	case what == branch || what == choose:
		place, state := p.place, p.state
		for way := range max(2, len(ea.args)) {
			p.place, p.state = place, state.clone()
			p.frames = slices.Clone(place.frames)
			both(way, nil)
			p.work = append(p.work, work{p.place, p.state})
		}
		return true, nil
	case what == fail || what == finish || what == back || what == endless:
		return true, nil
	default:
		if name, ok := strings.CutPrefix(what, call); ok && !p.proved[p.names[name]] {
			p.proved[p.names[name]] = true
			p.todo = append(p.todo, p.names[name])
		}
		var results []term
		for i, v := range ea.res {
			results = append(results, p.unknown(p.id, fmt.Sprintf("%d.%d", p.fresh, i), v.Type.Kind(), v.Type == ir.Bool))
		}
		p.fresh++
		both(0, results)
	}
	return false, nil
}

func (p *prover) show(e event) string {
	text := e.what
	for _, a := range e.args {
		text += " " + p.text(a, 4)
	}
	return strings.TrimSpace(fmt.Sprintf("%.300s @%d:%d %s %s", text, e.span.Start, e.span.End, e.note, e.log))
}

func (p *prover) text(t term, depth int) string {
	n := p.list[t]
	if len(n.args) == 0 {
		return n.op
	}
	var args []string
	for _, a := range n.args {
		if depth == 0 {
			return n.op + "(..)"
		}
		args = append(args, p.text(a, depth-1))
	}
	return n.op + "(" + strings.Join(args, " ") + ")"
}

// known reports whether a value is nonzero on this path.
func (p *prover) known(t term) bool {
	w := p.list[t].word
	return w != nil && *w != 0 || p.true[t]
}

// never reports whether a fact cannot hold on this path.
func (p *prover) never(t term) bool { return p.is(t, 0) || p.known(p.fact(t, false)) }

// about returns what a condition asks to be zero or not.
func (p *prover) about(t term) term {
	base, _ := p.truth(t)
	return base
}

// fact returns a term that is nonzero exactly when a condition holds.
func (p *prover) fact(t term, want bool) term {
	base, same := p.truth(t)
	if same == want {
		return base
	}
	return p.not(base)
}

// decide turns a conditional jump into an event. stop returns the place of a
// failure that is all a way does. go takes a way. The result has no name when
// the outcome is known. If both ways fail, the test that the other side makes
// counts, since either one describes the jump.
func (p *prover) decide(t term, stop func(way bool) *event, move func(way bool), code event) (event, side) {
	base, same := p.truth(t)
	if w := p.list[base].word; w != nil {
		move((*w != 0) == same)
		return event{}, nil
	}
	for _, zero := range []bool{true, false} { // an earlier test on this path decides
		if p.known(p.fact(base, zero)) {
			move(zero == same)
			return event{}, nil
		}
	}
	order := []bool{true, false}
	if code.what == pass && stop(true) != nil && stop(false) != nil && code.args[0] == p.fact(base, false) {
		order = []bool{false, true}
	}
	for _, zero := range order {
		if e := stop(zero != same); e != nil {
			e.what, e.args = pass, []term{p.fact(base, zero)}
			return *e, func(int, []term) { move(zero == same) }
		}
	}
	return event{what: branch, args: []term{base}}, func(way int, _ []term) { move((way == 1) == same) }
}

// apply runs one operation on values. A pure one returns its results.
func (p *prover) apply(op string, imm []string, args []term, span avm.Span, note string, set func([]term)) (event, side, error) {
	spec := avm.Ops[op]
	if len(args) != len(spec.In) {
		return event{}, nil, fmt.Errorf("%s: %d operands", op, len(args))
	}
	open := false // the operation itself finds out whether both kinds are equal
	var next *event
	for i, k := range spec.In {
		if (op == "==" || op == "!=") && k == avm.Any {
			k = p.kind(p.state, args[1-i])
			open = k == avm.Any && i == 1
		}
		if got := p.kind(p.state, args[i]); k != avm.Any && got == avm.Any {
			// The code can have the operands in the other order.
			if next == nil || args[i] < next.args[0] {
				next = &event{what: learn + " " + string(k), args: args[i : i+1], span: span}
			}
		} else if k != avm.Any && got != k {
			return event{what: fail, span: span, note: note}, func(int, []term) {}, nil // the AVM refuses it here
		}
	}
	if next != nil {
		return *next, func(int, []term) {}, nil
	}
	if w, ok := p.fold(op, args); ok && flags[op] {
		// Rounds of a loop merge their constants and keep what held for each.
		fact := p.build(op, imm, args)[0]
		if p.is(w, 0) {
			fact = p.not(fact)
		}
		p.true[fact] = true
	}
	if _, ok := p.fold(op, args); ok || !open && avm.Pure(op, imm) {
		set(p.pure(op, imm, args))
		return event{}, nil, nil
	}
	name, imm, args, not := p.normal(op, imm, args)
	what := other + strings.Join(append([]string{name}, imm...), " ")
	return event{what: what, args: args, span: span, note: note}, func(_ int, results []term) {
		if not {
			results = []term{p.not(results[0])}
		}
		set(results)
	}, nil
}

func (p *prover) top() *frame { return &p.frames[len(p.frames)-1] }

func (p *prover) read(vs []*ir.Value) []term {
	out := make([]term, len(vs))
	for i, v := range vs {
		t, ok := p.values[p.cell(v)]
		if !ok {
			t = p.unknown(-1, "lost", avm.Any, false) // cannot equal anything in the code
		}
		out[i] = t
	}
	return out
}

func (p *prover) write(vs []*ir.Value, ts []term) {
	for i, v := range vs {
		p.values[p.cell(v)] = ts[i]
	}
}

// enter moves the TGIR side to a block and forgets values of the old one.
func (p *prover) enter(to *ir.Block, args []term) {
	old := p.top().block
	forget := func(vs []*ir.Value) {
		for _, v := range vs {
			if !p.wide[v] {
				delete(p.values, p.cell(v))
			}
		}
	}
	forget(old.Params)
	for _, in := range old.Code {
		forget(in.Res)
	}
	*p.top() = frame{to, 0}
	p.write(to.Params, args)
}

// tgir runs the source side to its next event. The event of the other side
// tells which of several equivalent forms to report.
func (p *prover) tgir(eb event) (event, side, error) {
	done := func(int, []term) {}
	steps := 4 * reach // some need no instruction
	if p.ahead {
		steps = 4096
	}
	for range steps {
		f := p.top()
		if f.at >= len(f.block.Code) {
			if e, s := p.exit(f.block, eb); s != nil {
				return e, s, nil
			}
			continue
		}
		in := f.block.Code[f.at]
		args := p.read(in.Args)
		next := func(results []term) {
			p.write(in.Res, results)
			p.top().at++
		}
		switch in.Op {
		case ir.OpConst:
			next([]term{p.constant(in.Const.Type.Kind(), in.Const.String())})
		case ir.OpGet:
			t, ok := p.values[p.cell(local{p.fn[f.block], in.Local.Slot})]
			if !ok {
				return event{}, nil, fmt.Errorf("local %s has no value", in.Local.Name)
			}
			next([]term{t})
		case ir.OpSet:
			p.values[p.cell(local{p.fn[f.block], in.Local.Slot})] = args[0]
			next(nil)
		case ir.OpDefaultFee:
			next(nil)
		case ir.OpView, ir.OpTrust: // whatever needs the kind asks for it
			next(args)
		case ir.OpCheck:
			if want := in.Res[0].Type.Kind(); p.kind(p.state, args[0]) != want {
				return event{what: learn + " " + string(want), args: args, span: in.Span}, func(int, []term) {}, nil
			}
			if in.Res[0].Type == ir.Address {
				size := p.pure("len", nil, args)[0]
				if wide := p.pure("==", nil, []term{size, p.number(32)})[0]; !p.known(wide) {
					return event{what: pass, args: []term{wide}, span: in.Span}, func(int, []term) { next(args) }, nil
				}
			}
			next(args)
		case ir.OpCall:
			if eb.what == call+"f_"+in.Callee.Name {
				var given []term
				for i, t := range args {
					if c, ok := p.fixed[in.Callee][i]; !ok {
						given = append(given, t)
					} else if t != p.constant(in.Callee.Params[i].Type.Kind(), c.String()) {
						return event{}, nil, fmt.Errorf("a call gives %s to parameter %d of %s, not %s", p.text(t, 4), i, in.Callee.Name, c)
					}
				}
				return event{what: eb.what, args: given, res: in.Res}, func(_ int, results []term) { next(results) }, nil
			}
			for i, v := range in.Callee.Params {
				p.values[p.cell(local{in.Callee, v.Slot})] = args[i]
			}
			p.frames = append(p.frames, frame{in.Callee.Blocks[0], 0})
		case "assert":
			if in.Log != "" && p.kind(p.state, args[0]) == avm.Any { // the code jumps, see there
				return event{what: learn + " " + string(avm.Word), args: args, span: in.Span}, func(int, []term) {}, nil
			}
			if t := p.fact(args[0], true); p.never(t) {
				return event{what: fail, span: in.Span, note: in.Message, log: in.Log}, done, nil
			} else if !p.known(t) {
				return event{what: pass, args: []term{t}, span: in.Span, note: in.Message, log: in.Log}, func(int, []term) { next(nil) }, nil
			}
			next(nil)
		default:
			e, s, err := p.apply(in.Op, in.Imm, args, in.Span, in.Message, next)
			if s != nil || err != nil {
				e.res = in.Res
				return e, s, err
			}
		}
	}
	return event{what: endless}, done, nil
}

// fails looks ahead from a block of the TGIR. It returns the failure that is all
// that happens there, or nil. Calls, copies and operations that cannot fail may
// stand in front of it, since the code leaves them out.
func (p *prover) fails(to *ir.Block) *event {
	at, now := p.place, p.state
	p.frames, p.state, p.ahead = slices.Clone(at.frames), now.clone(), true
	defer func() { p.place, p.state, p.ahead = at, now, false }()
	p.enter(to, nil)
	e, _, err := p.tgir(event{})
	if err != nil || e.what != fail {
		return nil
	}
	return &event{span: e.span, note: e.note, log: e.log}
}

// exit leaves a block of the TGIR.
func (p *prover) exit(b *ir.Block, eb event) (event, side) {
	args := p.read(b.Args)
	done := func(int, []term) {}
	ways := func(yes, no *ir.Block) (func(bool) *event, func(bool)) {
		pick := func(way bool) *ir.Block {
			if way {
				return yes
			}
			return no
		}
		return func(way bool) *event {
			to := pick(way)
			for range p.fn {
				if len(to.Code) > 0 || to.Exit != ir.Jump || len(to.Args) > 0 {
					break
				}
				to = to.To[0]
			}
			if len(to.Code) > 0 || to.Exit != ir.Trap {
				if eb.what == pass {
					return p.fails(to)
				}
				return nil
			}
			return &event{span: to.Span, note: to.Text, log: to.Log}
		}, func(way bool) { p.enter(pick(way), nil) }
	}
	switch b.Exit {
	case ir.Jump:
		p.enter(b.To[0], args)
	case ir.Branch:
		if p.ahead && p.list[args[0]].word == nil {
			return event{what: branch}, done
		}
		if p.kind(p.state, args[0]) == avm.Any { // of a trusted value, see the code side
			return event{what: learn + " " + string(avm.Word), args: args, span: b.Span}, func(int, []term) {}
		}
		stop, move := ways(b.To[0], b.To[1])
		return p.decide(args[0], stop, move, eb)
	case ir.Match:
		cases, rest := b.Cases[p.top().at-len(b.Code):], b.To[len(b.Cases)]
		target := map[term]*ir.Block{}
		same := true               // the code tests the cases in source order
		if p.list[args[0]].fixed { // both sides know the way
			for i, c := range cases {
				if args[0] == p.constant(c.Type.Kind(), c.String()) {
					rest = b.To[i]
				}
			}
			p.enter(rest, nil)
			return event{}, nil
		}
		if p.ahead {
			return event{what: choose}, done
		}
		for i, c := range cases {
			t := p.constant(c.Type.Kind(), c.String())
			target[t] = b.To[len(b.Cases)-len(cases)+i]
			same = same && (i+1 >= len(eb.args) || eb.args[i+1] == t)
		}
		if kind := learn + " " + string(cases[0].Type.Kind()); eb.what == kind && p.kind(p.state, args[0]) == avm.Any {
			return event{what: kind, args: args, span: b.Span}, func(int, []term) {} // a trusted value, see Branch
		}
		if eb.what != choose {
			c := p.constant(cases[0].Type.Kind(), cases[0].String())
			test := p.pure("==", nil, []term{c, args[0]})[0]
			stop, move := ways(target[c], rest)
			if len(cases) == 1 {
				return p.decide(test, stop, move, eb)
			}
			// The code can compare with one case after another as well.
			if (eb.what == branch || eb.what == pass) && p.about(eb.args[0]) == p.about(test) {
				return p.decide(test, func(way bool) *event {
					if way {
						return stop(way)
					}
					return nil // other cases follow
				}, func(way bool) {
					if way {
						move(way)
					} else {
						p.top().at++
					}
				}, eb)
			}
		}
		if eb.what != choose {
			return event{what: choose, args: args}, done
		}
		return event{what: choose, args: append(args, eb.args[1:]...)}, func(way int, _ []term) {
			if way < len(eb.args)-1 {
				to := target[eb.args[1+way]]
				if to == nil {
					to = rest
				}
				p.enter(to, nil)
				return
			}
			for _, t := range eb.args[1:] {
				delete(target, t)
			}
			if len(target) > 0 && same {
				p.top().at += len(eb.args) - 1 // another match follows
			} else if len(target) > 0 {
				p.enter(&ir.Block{Exit: ir.Trap, Span: avm.Span{Start: -1}}, nil) // cases are missing
			} else {
				p.enter(rest, nil)
			}
		}
	case ir.Return:
		if len(p.frames) == 1 {
			return event{what: back, args: args}, done
		}
		p.frames = p.frames[:len(p.frames)-1]
		p.write(p.top().block.Code[p.top().at].Res, args)
		p.top().at++
	case ir.Finish:
		return event{what: finish, args: args}, done
	case ir.Trap:
		return event{what: fail, span: b.Span, note: b.Text, log: b.Log}, done
	}
	return event{}, nil
}

// machine runs the code side to its next event.
func (p *prover) machine() (event, side, error) {
	done := func(int, []term) {}
	for ; ; p.ran++ {
		if p.ran > reach {
			return event{what: endless}, done, nil
		}
		if p.pc >= len(p.code) {
			return event{}, nil, fmt.Errorf("code ends")
		}
		in := p.code[p.pc]
		if in.Label != "" {
			p.pc++
			p.ran-- // costs nothing
			continue
		}
		if e, err := p.marked(p.pc); err != nil {
			return event{}, nil, err
		} else if e != nil && in.Op != "bz" && in.Op != "bnz" {
			return *e, done, nil
		}
		n := 0 // a small immediate
		if len(in.Imm) == 1 {
			n, _ = strconv.Atoi(in.Imm[0])
		}
		height := len(p.stack)
		need := map[string]int{"pop": 1, "dup": 1, "dup2": 2, "swap": 2, "dig": n + 1, "uncover": n + 1, "bury": n + 1, "store": 1,
			"assert": 1, "bz": 1, "bnz": 1, "switch": 1, "match": len(in.Imm) + 1, "return": 1}[in.Op]
		spec := avm.Ops[in.Op]
		if in.Op == "callsub" {
			f := p.names[in.Imm[0]]
			if f == nil {
				return event{}, nil, fmt.Errorf("unknown function %s", in.Imm[0])
			}
			need = len(f.Params) - len(p.fixed[f])
		} else if need == 0 {
			need = len(spec.In)
		}
		if height < need {
			return event{}, nil, fmt.Errorf("%s needs %d stack entries", in.Op, need)
		}
		args := slices.Clone(p.stack[height-need:])
		// next replaces the operands by results.
		next := func(results []term) {
			p.stack = append(p.stack[:len(p.stack)-need], results...)
			p.pc++
		}
		text, short := in.Op, false
		if len(in.Imm) == 1 && p.named[in.Imm[0]] && (text == "load" || text == "store") {
			text = "" // an event like any other operation
		}
		if kind, index, ok := strings.Cut(in.Op, "_"); ok && (kind == "intc" || kind == "bytec") {
			text = kind
			n, _ = strconv.Atoi(index)
			short = true
		}
		switch text {
		case "b":
			p.pc = p.labels[in.Imm[0]]
		case "intcblock", "bytecblock":
			next(nil)
		case "pushint", "pushints", "pushbytes", "pushbytess":
			var list []term
			for _, imm := range in.Imm {
				list = append(list, p.constant(pushes[text], imm))
			}
			next(list)
		case "intc", "bytec":
			list := p.pools[text+"block"]
			if n >= len(list) || !short && n < 4 {
				return event{}, nil, fmt.Errorf("no constant %d", n)
			}
			next([]term{p.constant(pushes[text+"block"], list[n])})
		case "pop":
			next(nil)
		case "dup":
			next([]term{args[0], args[0]})
		case "dup2":
			next([]term{args[0], args[1], args[0], args[1]})
		case "swap":
			next([]term{args[1], args[0]})
		case "dig":
			next(append(args, args[0]))
		case "uncover":
			next(append(args[1:], args[0]))
		case "bury":
			args[0] = args[n]
			next(args[:n])
		case "store":
			p.scratch[n] = args[0]
			next(nil)
		case "load":
			t, ok := p.scratch[n]
			if !ok {
				return event{}, nil, fmt.Errorf("slot %d has no value", n)
			}
			next([]term{t})
		case "assert":
			if t := p.fact(args[0], true); p.never(t) {
				return event{what: fail, span: in.Span, note: in.Message}, done, nil
			} else if !p.known(t) {
				return event{what: pass, args: []term{t}, span: in.Span, note: in.Message}, func(int, []term) { next(nil) }, nil
			}
			next(nil)
		case "bz", "bnz":
			if p.kind(p.state, args[0]) == avm.Any { // it rejects bytes itself
				return event{what: learn + " " + string(avm.Word), args: args, span: in.Span}, func(int, []term) {}, nil
			}
			if in.Fail != nil {
				if e, s, err := p.checks(in, args[0], func() { next(nil) }); s != nil || err != nil {
					return e, s, err
				}
				continue
			}
			to := func(way bool) int {
				if way == (in.Op == "bnz") {
					return p.labels[in.Imm[0]]
				}
				return p.pc + 1
			}
			e, s := p.decide(args[0], func(way bool) *event {
				at := to(way)
				for range p.code {
					if at < len(p.code) && p.code[at].Label != "" {
						at++
					} else if at < len(p.code) && p.code[at].Op == "b" && p.code[at].Fail == nil {
						at = p.labels[p.code[at].Imm[0]]
					}
				}
				if at < len(p.code) && p.code[at].Op != "bz" && p.code[at].Op != "bnz" {
					if e, err := p.marked(at); e != nil || err != nil {
						return e
					}
				}
				if at == len(p.code) || p.code[at].Op != "err" {
					return nil
				}
				return &event{span: p.code[at].Span, note: p.code[at].Message}
			}, func(way bool) {
				at := to(way)
				next(nil)
				p.pc = at
			}, event{})
			if s != nil {
				return e, s, nil
			}
		case "match", "switch":
			subject := args[len(args)-1]
			list := []term{subject}
			for i := range in.Imm {
				if text == "switch" {
					list = append(list, p.number(uint64(i)))
				} else {
					// Both sides decide a match by which terms are equal. That is
					// right only for constants, where two terms are two values: a
					// case that the source does not have then goes where the source
					// sends all other values. A value of the run could be equal to
					// the subject, or to a case behind it, and take its way.
					if !p.list[args[i]].fixed {
						return event{}, nil, fmt.Errorf("case %d of match is %s and no constant", i, p.text(args[i], 4))
					}
					list = append(list, args[i])
				}
			}
			move := func(way int, _ []term) {
				next(nil)
				if way < len(in.Imm) {
					p.pc = p.labels[in.Imm[way]]
				}
			}
			if !p.list[subject].fixed {
				return event{what: choose, args: list}, move, nil
			}
			way := slices.Index(list[1:], subject)
			if way < 0 {
				way = len(in.Imm)
			}
			move(way, nil)
		case "callsub":
			label := in.Imm[0]
			return event{what: call + label, args: args}, func(_ int, results []term) {
				for _, slot := range p.writes(label) {
					delete(p.scratch, slot)
				}
				next(results)
			}, nil
		case "retsub":
			return event{what: back, args: p.stack}, done, nil
		case "return":
			return event{what: finish, args: args}, done, nil
		case "err":
			return event{what: fail, span: in.Span, note: in.Message}, done, nil
		default:
			e, s, err := p.apply(in.Op, in.Imm, args, in.Span, in.Message, next)
			if s != nil || err != nil {
				return e, s, err
			}
		}
	}
}

// writes lists the slots that a subroutine or its callees store to.
func (p *prover) writes(label string) []int {
	var out []int
	seen := map[int]bool{}
	todo := []int{p.labels[label]}
	for len(todo) > 0 {
		at := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for ; at < len(p.code) && !seen[at]; at++ {
			seen[at] = true
			in := p.code[at]
			if in.Op == "store" {
				n, _ := strconv.Atoi(in.Imm[0])
				out = append(out, n)
			}
			for _, name := range in.Imm {
				if to, ok := p.labels[name]; ok {
					todo = append(todo, to)
				}
			}
			if in.Op == "b" || in.Op == "retsub" || in.Op == "return" || in.Op == "err" {
				break
			}
		}
	}
	return out
}
