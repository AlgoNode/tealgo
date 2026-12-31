// Package backend schedules verified TGIR on the AVM stack.
//
// Values of one block stay on the stack. Those that other blocks need live in
// scratch, like every local. Each function owns a fixed scratch range that no
// active caller shares. Functions that call each other in a circle share one,
// and keep what they still need on the stack during such a call.
package backend

import (
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

const scratchSlots = 256

// ErrScratch reports a program whose live variables exceed scratch space.
var ErrScratch = errors.New("more than 256 scratch slots")

type home byte

const (
	onStack home = iota
	remake       // made again at each use
	inSlot
)

// move is one store or load of a value that lives in scratch.
type move struct {
	slot string
	v    *ir.Value
	load bool
}

type routine struct {
	fn     *ir.Func
	small  bool // use forms that the plain translation avoids
	def    map[*ir.Value]*ir.Instr
	home   map[*ir.Value]home
	uses   map[*ir.Value]int
	early  map[*ir.Block][]*ir.Value // remade values that may instead be made where the source has them
	shared map[*ir.Value]int         // slots of values that cross blocks
	busy   map[*ir.Block][]*ir.Value // by slot, see share
	moves  map[*ir.Block][]move
	spills int
	base   int
	cycle  int                        // of cycles
	cycles map[*ir.Func]int           // see ir.Cycles
	live   map[*ir.Block]map[int]bool // of a function in a cycle, see ir.Func.Live
	free   []string                   // scratch slots that the source does not name
	named  map[string]bool            // the others
	code   []avm.Ins
	span   avm.Span
	note   string
	origin any // *ir.Instr, or *ir.Block for its exit
}

// Program lowers an entry function and every private function it reaches.
func Program(entry *ir.Func) ([]avm.Ins, error) { return program(entry, entry, false, false) }

// Small also pools constants and removes jumps from the finished code. It keeps
// out of the scratch slots that source names, the entry before its rewrite. A
// slot stays one of the program even if nothing is left that uses it. The split
// form is another one for logged errors, see tails.
func Small(entry, source *ir.Func, split bool) ([]avm.Ins, error) {
	return program(entry, source, true, split)
}

// functions lists what an entry reaches, callees first.
func functions(entry *ir.Func) (order []*ir.Func) {
	seen := map[*ir.Func]bool{}
	var visit func(f *ir.Func)
	visit = func(f *ir.Func) {
		if seen[f] {
			return
		}
		seen[f] = true
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op == ir.OpCall {
					visit(in.Callee)
				}
			}
		}
		order = append(order, f) // callees first
	}
	visit(entry)
	return order
}

func program(entry, source *ir.Func, small, split bool) ([]avm.Ins, error) {
	order, named := functions(entry), map[string]bool{}
	for _, slot := range source.Keep {
		named[slot] = true
	}
	for _, f := range functions(source) {
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op == "load" || in.Op == "store" {
					named[in.Imm[0]] = true
				}
			}
		}
	}
	var free []string
	for n := range scratchSlots {
		if at := strconv.Itoa(n); !named[at] {
			free = append(free, at)
		}
	}
	routines, cycles := map[*ir.Func]*routine{}, ir.Cycles(entry)
	for _, f := range order {
		if err := ir.Verify(f); err != nil {
			return nil, err
		}
		r := &routine{fn: f, small: small, free: free, named: named, cycle: cycles[f], cycles: cycles}
		if r.cycle != 0 {
			r.live = f.Live()
		}
		r.plan()
		routines[f] = r
	}
	// Callers precede callees in reverse order, so one pass settles the bases.
	// The callers from outside of a cycle come before all of its functions.
	bases := map[int]int{}
	for i := len(order) - 1; i >= 0; i-- {
		r := routines[order[i]]
		if r.cycle != 0 {
			r.base = bases[r.cycle]
		}
		top := r.base + r.fn.Slots + r.spills
		if top > len(free) {
			return nil, fmt.Errorf("%w: %s needs %d besides %d named ones", ErrScratch, r.fn.Name, top, len(named))
		}
		for _, b := range r.fn.Blocks {
			for _, in := range b.Code {
				if in.Op == ir.OpCall {
					callee := routines[in.Callee]
					if callee.cycle == 0 {
						callee.base = max(callee.base, top)
					} else if callee.cycle != r.cycle {
						bases[callee.cycle] = max(bases[callee.cycle], top)
					}
				}
			}
		}
	}
	var code []avm.Ins
	subs := map[string]avm.Signature{}
	for i := len(order) - 1; i >= 0; i-- {
		r := routines[order[i]]
		if err := r.emit(); err != nil {
			return nil, err
		}
		code = append(code, r.code...)
		if !r.fn.Entry {
			var sig avm.Signature
			for _, p := range r.fn.Params {
				sig.In = append(sig.In, p.Type.Kind())
			}
			for _, t := range r.fn.Results {
				sig.Out = append(sig.Out, t.Kind())
			}
			subs[entryLabel(r.fn)] = sig
		}
	}
	code, err := tails(code, split)
	if err != nil {
		return nil, err
	}
	subs[joiner] = avm.Signature{In: []avm.Kind{avm.Bytes}, Out: []avm.Kind{avm.Bytes}}
	code = dropUnusedLabels(code)
	if small {
		code = tidy(pool(tidy(place(tidy(code)))))
	}
	code = occupy(code)
	describe(code)
	mode := avm.AppMode
	if entry.Signs {
		mode = avm.SignatureMode
	}
	if err := avm.CheckMode(mode, code, subs); err != nil {
		return nil, err
	}
	if !entry.Staged {
		if err := avm.CheckInner(code); err != nil && !entry.Loose {
			return nil, err
		}
	}
	return code, nil
}

func entryLabel(f *ir.Func) string { return "f_" + f.Name }

func (r *routine) label(b *ir.Block) string {
	if r.fn.Entry {
		return fmt.Sprintf("L%d", b.ID)
	}
	return fmt.Sprintf("f_%s.%d", r.fn.Name, b.ID)
}

// root skips operations that only change the static type of a value.
func (r *routine) root(v *ir.Value) *ir.Value {
	for d := r.def[v]; d != nil && (d.Op == ir.OpView || d.Op == ir.OpCheck || d.Op == ir.OpTrust); d = r.def[v] {
		v = d.Args[0]
	}
	return v
}

func (r *routine) roots(vs []*ir.Value) []*ir.Value {
	out := make([]*ir.Value, len(vs))
	for i, v := range vs {
		out[i] = r.root(v)
	}
	return out
}

// reads calls visit for each group of operands that one instruction or the
// exit of a block takes from the stack.
func (r *routine) reads(b *ir.Block, visit func([]*ir.Value)) {
	for _, in := range b.Code {
		if in.Op != ir.OpView && in.Op != ir.OpTrust {
			visit(r.roots(in.Args))
		}
	}
	visit(r.roots(b.Args))
}

// plan chooses a home for every value.
func (r *routine) plan() {
	r.def, r.home, r.uses = map[*ir.Value]*ir.Instr{}, map[*ir.Value]home{}, map[*ir.Value]int{}
	where, order := map[*ir.Value]*ir.Block{}, map[*ir.Value]int{}
	for _, b := range r.fn.Blocks {
		for _, p := range b.Params {
			where[p] = b
		}
		for i, in := range b.Code {
			for _, v := range in.Res {
				where[v], order[v], r.def[v] = b, i+1, in
				if in.Op == ir.OpConst || len(in.Args) == 0 && avm.Pure(in.Op, in.Imm) {
					r.home[v] = remake
				}
			}
		}
	}
	for _, b := range r.fn.Blocks {
		// A check that can only fail is legal. A slot hides that from avm.Check.
		for _, in := range b.Code {
			if in.Op == ir.OpCheck || in.Op == ir.OpTrust {
				v := r.root(in.Args[0])
				if d := r.def[v]; d != nil && r.home[v] == onStack && ir.Produces(d) != avm.Any && ir.Produces(d) != in.Res[0].Type.Kind() {
					r.home[v] = inSlot
				}
			}
		}
		r.reads(b, func(vs []*ir.Value) {
			for _, v := range vs {
				r.uses[v]++
				// The stack is empty between blocks except for parameters.
				if where[v] != b && r.home[v] == onStack {
					r.home[v] = inSlot
				}
			}
		})
		// Several match instructions reload their subject.
		if s := r.roots(b.Args); len(b.Cases) > avm.MaxLabels && r.home[s[0]] == onStack {
			r.home[s[0]] = inSlot
		}
	}
	// A cheap operand that is made once can go below operands computed after it.
	r.early = map[*ir.Block][]*ir.Value{}
	for _, b := range r.fn.Blocks {
		r.reads(b, func(vs []*ir.Value) {
			last := 0
			for i := len(vs) - 1; i >= 0; i-- {
				v := vs[i]
				if r.home[v] != remake && where[v] == b {
					last = max(last, order[v])
				} else if r.home[v] == remake && r.uses[v] == 1 && where[v] == b && order[v] < last {
					r.early[b] = append(r.early[b], v)
				}
			}
		})
	}
	r.share(where)
}

// share gives each value that crosses blocks a slot. Two of them use the same
// slot only when no block needs both, from definition to last use.
func (r *routine) share(where map[*ir.Value]*ir.Block) {
	before := map[*ir.Block][]*ir.Block{}
	for _, b := range r.fn.Blocks {
		for _, to := range b.To {
			before[to] = append(before[to], b)
		}
	}
	live := map[*ir.Value]map[*ir.Block]bool{}
	var order []*ir.Value
	reach := func(b *ir.Block, vs []*ir.Value) {
		for _, v := range vs {
			if where[v] == b || r.home[v] != inSlot {
				continue
			}
			if live[v] == nil {
				live[v] = map[*ir.Block]bool{where[v]: true}
				order = append(order, v)
			}
			todo := []*ir.Block{b}
			for len(todo) > 0 {
				at := todo[len(todo)-1]
				todo = todo[:len(todo)-1]
				if !live[v][at] {
					live[v][at] = true
					todo = append(todo, before[at]...)
				}
			}
		}
	}
	for _, b := range r.fn.Blocks {
		r.reads(b, func(vs []*ir.Value) { reach(b, vs) })
		// A subject of several matches keeps its slot inside its own block.
		if v := r.roots(b.Args); len(b.Cases) > avm.MaxLabels && r.home[v[0]] == inSlot && live[v[0]] == nil {
			live[v[0]] = map[*ir.Block]bool{b: true}
			order = append(order, v[0])
		}
	}
	// A value of a wrong kind has a slot even if only its own block needs it,
	// see plan.
	for _, b := range r.fn.Blocks {
		for _, in := range b.Code {
			for _, v := range in.Res {
				if r.home[v] == inSlot && live[v] == nil && r.uses[v] > 0 {
					live[v] = map[*ir.Block]bool{b: true}
					order = append(order, v)
				}
			}
		}
	}
	r.shared, r.busy, r.moves = map[*ir.Value]int{}, map[*ir.Block][]*ir.Value{}, map[*ir.Block][]move{}
	for _, v := range order {
		n := 0
		for free := false; !free; {
			free = true
			for b := range live[v] {
				if n < len(r.busy[b]) && r.busy[b][n] != nil {
					n, free = n+1, false
					break
				}
			}
		}
		r.shared[v] = n
		r.spills = max(r.spills, n+1)
		for b := range live[v] {
			for len(r.busy[b]) <= n {
				r.busy[b] = append(r.busy[b], nil)
			}
			r.busy[b][n] = v
		}
	}
}

func (r *routine) emit() error {
	if err := r.schedule(); err != nil {
		return err
	}
	if err := r.checkMoves(); err != nil {
		return err
	}
	return r.checkNamed()
}

// checkNamed counts the uses of every slot that the source names. Any use
// beyond those in the IR would be a compiler value in an exported slot.
func (r *routine) checkNamed() error {
	left := map[[2]string]int{}
	for _, b := range r.fn.Blocks {
		for _, in := range b.Code {
			if in.Op == "load" || in.Op == "store" {
				left[[2]string{in.Op, in.Imm[0]}]++
			}
		}
	}
	for _, in := range r.code {
		if (in.Op == "load" || in.Op == "store") && r.named[in.Imm[0]] {
			left[[2]string{in.Op, in.Imm[0]}]--
		}
	}
	for use, n := range left {
		if n != 0 {
			return fmt.Errorf("%s: %s of exported slot %s is off by %d", r.fn.Name, use[0], use[1], -n)
		}
	}
	return nil
}

// checkMoves follows every path and requires each load to find the value that
// the scheduler meant. It knows nothing about how slots were chosen.
func (r *routine) checkMoves() error {
	held := map[*ir.Block]map[string]*ir.Value{r.fn.Blocks[0]: {}}
	todo := []*ir.Block{r.fn.Blocks[0]}
	for len(todo) > 0 {
		b := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		now := maps.Clone(held[b])
		for _, m := range r.moves[b] {
			if !m.load {
				now[m.slot] = m.v
			} else if now[m.slot] != m.v {
				return fmt.Errorf("%s: b%d loads slot %s after it was reused", r.fn.Name, b.ID, m.slot)
			}
		}
		for _, to := range b.To {
			old, seen := held[to]
			if !seen {
				held[to] = maps.Clone(now)
				todo = append(todo, to)
				continue
			}
			// Keep only what all paths agree on.
			size := len(old)
			maps.DeleteFunc(old, func(slot string, v *ir.Value) bool { return now[slot] != v })
			if len(old) != size {
				todo = append(todo, to)
			}
		}
	}
	return nil
}

func (r *routine) op(name string, imm ...string) {
	if name == avm.Hole {
		name = "pushbytes"
	}
	r.code = append(r.code, avm.Ins{Op: name, Imm: imm, Span: r.span, Note: r.note, Origin: r.origin})
}

func (r *routine) push(c ir.Const) {
	if c.Type.Kind() == avm.Word {
		r.op("pushint", c.String())
	} else {
		r.op("pushbytes", c.String())
	}
}

// remake emits a constant or an operand that can be read at any time.
func (r *routine) remake(v *ir.Value) {
	if d := r.def[v]; d.Op == ir.OpConst {
		r.push(d.Const)
	} else {
		r.op(d.Op, d.Imm...)
	}
}

// at names the nth slot of this routine. Program rejects a count beyond the
// free ones, so planning may exceed it.
func (r *routine) at(n int) string {
	if n += r.base; n < len(r.free) {
		return r.free[n]
	}
	return strconv.Itoa(scratchSlots + n)
}

func (r *routine) local(l *ir.Local) string { return r.at(l.Slot) }

func (r *routine) slot(v *ir.Value) string {
	return r.at(r.fn.Slots + r.shared[v])
}

func (r *routine) schedule() error {
	r.code = nil
	if !r.fn.Entry {
		r.code = append(r.code, avm.Ins{Label: entryLabel(r.fn)})
	}
	for i, b := range r.fn.Blocks {
		var next *ir.Block
		if i+1 < len(r.fn.Blocks) {
			next = r.fn.Blocks[i+1]
		}
		// Keep the shorter of two orders for the cheap operands.
		done, size := r.code, math.MaxInt
		var best []avm.Ins
		var moves []move
		for _, h := range []home{onStack, remake} {
			for _, v := range r.early[b] {
				r.home[v] = h
			}
			r.code = nil
			if err := r.block(b, next); err != nil {
				return err
			}
			n := 0
			for _, in := range r.code {
				bytes, _ := in.Size()
				n += bytes
			}
			if n < size {
				size, best, moves = n, r.code, r.moves[b]
			}
			if len(r.early[b]) == 0 {
				break
			}
		}
		r.code, r.moves[b] = append(done, best...), moves
	}
	return nil
}

// params takes the arguments of a private function from the stack. One that is
// read once in the first block, and never again, stays there. The result maps
// the reads that need no code.
func (r *routine) params(s *stack) map[*ir.Instr]bool {
	r.span, r.note, r.origin = avm.Span{}, "parameters", r.fn
	first, live := r.fn.Blocks[0], r.fn.Live()
	given := map[*ir.Instr]bool{}
	for _, p := range r.fn.Params {
		v := &ir.Value{Type: p.Type}
		r.home[v] = inSlot
		s.vs = append(s.vs, v)
	}
	for i := len(r.fn.Params) - 1; i >= 0; i-- {
		p := r.fn.Params[i]
		var get *ir.Instr
		keep := live[first][p.Slot]
		for j := len(first.Code) - 1; j >= 0; j-- {
			in := first.Code[j]
			if in.Local == nil || in.Local.Slot != p.Slot {
				continue
			}
			if in.Op == ir.OpSet {
				get, keep = nil, false
			} else {
				keep = keep || get != nil
				get = in
			}
		}
		switch {
		case keep:
			s.raise(len(s.vs) - 1 - i)
			s.drop()
			r.op("store", r.local(p))
		case get != nil && r.home[get.Res[0]] == onStack && r.uses[get.Res[0]] > 0:
			s.vs[i], given[get] = get.Res[0], true
		case get != nil && r.uses[get.Res[0]] > 0:
			s.raise(len(s.vs) - 1 - i)
			s.drop()
			s.store(get.Res[0])
			given[get] = true
		default:
			s.discard(len(s.vs) - 1 - i)
			if get != nil {
				given[get] = true
			}
		}
	}
	return given
}

// chain finds the instruction from which on a block only makes the subject of
// its match on the stack. The result is negative if there is none.
func (r *routine) chain(b *ir.Block, given map[*ir.Instr]bool) int {
	need := map[*ir.Value]bool{}
	want := func(vs []*ir.Value) {
		for _, v := range r.roots(vs) {
			if r.home[v] == onStack {
				need[v] = true
			}
		}
	}
	want(b.Args)
	for i := len(b.Code) - 1; i >= 0 && len(need) > 0; i-- {
		in := b.Code[i]
		if len(in.Res) != 1 || given[in] {
			return -1
		}
		if r.home[in.Res[0]] == remake || r.root(in.Res[0]) != in.Res[0] {
			continue
		}
		if !need[in.Res[0]] || r.uses[in.Res[0]] != 1 {
			return -1
		}
		delete(need, in.Res[0])
		if want(in.Args); len(need) == 0 {
			return i
		}
	}
	return -1
}

// twice recognizes min and max: a comparison and behind it a select between the
// same two values. One copy of both serves the two. The result is the
// comparison for the order in which select takes them, or empty.
func (r *routine) twice(code []*ir.Instr) string {
	if len(code) < 2 || code[1].Op != "select" || mirrored[code[0].Op] == "" || len(code[0].Res) != 1 {
		return ""
	}
	test, pick := code[0], r.roots(code[1].Args)
	if pick[2] != test.Res[0] || r.uses[pick[2]] != 1 {
		return ""
	}
	switch args := r.roots(test.Args); {
	case args[0] == pick[0] && args[1] == pick[1]:
		return test.Op
	case args[0] == pick[1] && args[1] == pick[0]:
		return mirrored[test.Op]
	}
	return ""
}

func (r *routine) block(b, next *ir.Block) error {
	r.moves[b] = nil
	s := &stack{r: r, b: b, left: map[*ir.Value]int{}}
	r.reads(b, func(vs []*ir.Value) {
		for _, v := range vs {
			s.left[v]++
		}
	})
	var given map[*ir.Instr]bool
	if !r.fn.Entry && b == r.fn.Blocks[0] {
		given = r.params(s)
	}
	r.code = append(r.code, avm.Ins{Label: r.label(b), Turns: b.Turns, Counts: b.Counts, Falls: b.Falls, Span: b.Loop})
	r.span, r.note, r.origin = b.Span, b.Note, b
	s.land(b.Params)
	table := r.table(b)
	early := -1 // where the case constants go, if the last code only makes the subject
	if b.Exit == ir.Match && table == nil && len(b.Cases) <= avm.MaxLabels {
		early = r.chain(b, given)
	}
	cases := make([]*ir.Value, len(b.Cases))
	var pick *ir.Instr // a select that is done with its comparison
	for i, in := range b.Code {
		if i == early {
			r.span, r.note, r.origin = b.Span, b.Note, b
			r.cases(b.Cases)
			s.vs = append(s.vs, cases...)
		}
		r.span, r.note, r.origin = in.Span, in.Note, in
		switch {
		case in.Op == ir.OpView || in.Op == ir.OpTrust || in.Op == ir.OpDefaultFee || given[in] || in == pick:
			continue
		case len(in.Res) == 1 && r.home[in.Res[0]] == remake:
			continue
		case in.Op == ir.OpConst:
			r.push(in.Const)
			s.land(in.Res)
			continue
		}
		args, op := r.roots(in.Args), in.Op
		if test := r.twice(b.Code[i:]); test != "" {
			pick = b.Code[i+1]
			for _, v := range args {
				s.left[v]--
			}
			if err := s.take(r.roots(pick.Args[:2])); err != nil {
				return err
			}
			r.op("dup2")
			r.body(in, test)
			r.span, r.note, r.origin = pick.Span, pick.Note, pick
			r.body(pick, pick.Op)
			s.land(pick.Res)
			continue
		}
		if m := mirrored[op]; m != "" {
			if other := []*ir.Value{args[1], args[0]}; s.price(other) < s.price(args) {
				args, op = other, m
			}
		}
		held := r.keep(b, i)
		for _, slot := range held {
			r.op("load", slot)
			s.vs = append(s.vs, &ir.Value{})
		}
		if err := s.take(args); err != nil {
			return err
		}
		r.body(in, op)
		for _, slot := range slices.Backward(held) {
			switch n := len(in.Res); n {
			case 0:
			case 1:
				r.op("swap")
			default:
				r.op("uncover", strconv.Itoa(n))
			}
			r.op("store", slot)
			s.drop()
		}
		if in.Op != ir.OpCheck {
			s.land(in.Res)
		}
	}
	r.span, r.note, r.origin = b.Span, b.Note, b
	matched := 0
	if early >= 0 {
		if err := s.take(r.roots(b.Args)); err != nil {
			return err
		}
		s.vs = s.vs[:len(s.vs)-len(cases)]
	} else if b.Exit == ir.Match && table == nil {
		// One match holds a limited number of labels. The last one ends the block.
		subjects := r.roots(b.Args)
		for ; len(b.Cases)-matched > avm.MaxLabels; matched += avm.MaxLabels {
			r.cases(b.Cases[matched : matched+avm.MaxLabels])
			s.left[subjects[0]]++
			if err := s.take(subjects); err != nil {
				return err
			}
			r.op("match", r.labels(b.To[matched:matched+avm.MaxLabels])...)
		}
		r.cases(b.Cases[matched:])
		s.vs = append(s.vs, cases[matched:]...)
		if err := s.take(subjects); err != nil {
			return err
		}
		s.vs = s.vs[:len(s.vs)-len(cases)+matched]
	} else if err := s.take(r.roots(b.Args)); err != nil {
		return err
	}
	if len(s.vs) != 0 && !s.final() {
		return fmt.Errorf("%s: b%d leaves %d values", r.fn.Name, b.ID, len(s.vs))
	}
	jump := func(to *ir.Block) {
		if to != next {
			r.op("b", r.label(to))
		}
	}
	switch b.Exit {
	case ir.Jump:
		jump(b.To[0])
	case ir.Branch:
		if b.To[0] == next {
			r.op("bz", r.label(b.To[1]))
		} else {
			r.op("bnz", r.label(b.To[0]))
			jump(b.To[1])
		}
	case ir.Match:
		if table != nil {
			r.op("switch", r.labels(table)...)
			jump(b.To[len(b.Cases)])
			break
		}
		r.op("match", r.labels(b.To[matched:len(b.Cases)])...)
		jump(b.To[len(b.Cases)])
	case ir.Return:
		r.op("retsub")
	case ir.Finish:
		r.op("return")
	case ir.Trap:
		if b.Log != "" {
			r.fails("b", avm.Fail{Span: b.Span, Message: b.Text, Log: b.Log})
			break
		}
		r.op("err")
		r.code[len(r.code)-1].Message = b.Text
	}
	return nil
}

// table orders the targets of a match on small numbers for a switch, which
// needs no case constants. Missing numbers go to the default target. The
// result is nil when match is not larger.
func (r *routine) table(b *ir.Block) []*ir.Block {
	if !r.small || b.Exit != ir.Match || b.Cases[0].Type.Kind() != avm.Word {
		return nil
	}
	size, push := uint64(0), 2 // pushints and its count
	for _, c := range b.Cases {
		if c.Word >= avm.MaxLabels {
			return nil
		}
		size = max(size, c.Word+1)
		push += len(binary.AppendUvarint(nil, c.Word))
	}
	if n := uint64(len(b.Cases)); size < n || 2*(size-n) > uint64(push) {
		return nil
	}
	out := slices.Repeat(b.To[len(b.Cases):], int(size))
	for i, c := range b.Cases {
		out[c.Word] = b.To[i]
	}
	return out
}

// keep lists the slots that a function needs after a call that can come back
// to the same function. Their values wait on the stack below the arguments.
func (r *routine) keep(b *ir.Block, at int) []string {
	in := b.Code[at]
	if r.cycle == 0 || in.Op != ir.OpCall || r.cycles[in.Callee] != r.cycle {
		return nil
	}
	live := maps.Clone(r.live[b])
	for _, x := range slices.Backward(b.Code[at+1:]) {
		switch x.Op {
		case ir.OpSet:
			delete(live, x.Local.Slot)
		case ir.OpGet:
			live[x.Local.Slot] = true
		}
	}
	var held []string
	for _, slot := range slices.Sorted(maps.Keys(live)) {
		held = append(held, r.at(slot))
	}
	for n, v := range r.busy[b] {
		// The call and what comes after it in this block give v its value. At the
		// call the slot can be empty then, and a program must not read it.
		if v != nil && !(r.def[v] != nil && slices.Contains(b.Code[at:], r.def[v])) {
			held = append(held, r.at(r.fn.Slots+n))
		}
	}
	return held
}

func (r *routine) labels(to []*ir.Block) []string {
	var names []string
	for _, b := range to {
		names = append(names, r.label(b))
	}
	return names
}

func (r *routine) cases(cs []ir.Const) {
	if len(cs) == 1 {
		r.push(cs[0])
		return
	}
	var text []string
	for _, c := range cs {
		text = append(text, c.String())
	}
	if cs[0].Type.Kind() == avm.Word {
		r.op("pushints", text...)
	} else {
		r.op("pushbytess", text...)
	}
}

// body emits an instruction as op, which can be its mirrored form.
func (r *routine) body(in *ir.Instr, op string) {
	switch in.Op {
	case ir.OpGet:
		r.op("load", r.local(in.Local))
	case ir.OpSet:
		r.op("store", r.local(in.Local))
	case ir.OpCall:
		r.op("callsub", entryLabel(in.Callee))
	case ir.OpCheck:
		// The operation itself rejects the other AVM kind.
		switch in.Res[0].Type {
		case ir.Address:
			r.op("len")
			r.op("pushint", "32")
			r.op("==")
			r.op("assert")
		case ir.Uint:
			r.op("!")
			r.op("pop")
		default:
			r.op("len")
			r.op("pop")
		}
	default:
		if in.Log != "" {
			r.fails("bz", avm.Fail{Span: in.Span, Message: in.Message, Log: in.Log})
			break
		}
		r.op(op, in.Imm...)
		r.code[len(r.code)-1].Message = in.Message
	}
}

// fails jumps to a logged error.
func (r *routine) fails(op string, f avm.Fail) {
	r.op(op, tail(&f))
	r.code[len(r.code)-1].Fail = &f
}

// occupy gives work to a loop that has none, since no branch and no call can target itself.
func occupy(code []avm.Ins) []avm.Ins {
	for i := 0; i < len(code); i++ {
		start := i
		for start > 0 && code[start-1].Label != "" {
			start--
		}
		in := code[i]
		if (in.Op == "b" || in.Op == "callsub") && slices.ContainsFunc(code[start:i], func(l avm.Ins) bool { return l.Label == in.Imm[0] }) {
			push, pop := in, in
			push.Op, push.Imm, pop.Op, pop.Imm = "pushint", []string{"0"}, "pop", nil
			code = slices.Insert(code, i, push, pop)
		}
	}
	return code
}

func dropUnusedLabels(code []avm.Ins) []avm.Ins {
	used := map[string]bool{}
	for _, in := range code {
		switch in.Op {
		case "b", "bz", "bnz", "callsub", "match", "switch":
			for _, name := range in.Imm {
				used[name] = true
			}
		}
	}
	var out []avm.Ins
	for _, in := range code {
		if in.Label == "" || used[in.Label] {
			out = append(out, in)
		}
	}
	return out
}
