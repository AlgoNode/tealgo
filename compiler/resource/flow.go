package resource

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// Call is what the analysis may assume about the transaction. The zero value
// stands for any call.
type Call struct {
	Routed   bool   // the first argument is Selector, or there is none if it is empty
	Selector string // four bytes
	Phased   bool   // Create and Action hold
	Create   bool
	Action   uint64
}

// read narrows a field of the transaction and remembers which one it was.
func (c Call) read(op string, imm []string, at, v value) value {
	if op == "txna" {
		n, _ := strconv.ParseUint(imm[1], 0, 64)
		at = number(n)
	}
	if op == "txnas" {
		op = "txna"
	}
	from := op + " " + imm[0]
	switch {
	case c.Routed && from == "txn NumAppArgs" && c.Selector == "":
		v = number(0)
	case c.Routed && from == "txn NumAppArgs":
		v = word(1, math.MaxUint64)
	case c.Routed && from == "txna ApplicationArgs" && at.fixed() && at.lo == 0 && c.Selector != "":
		v = text(c.Selector)
	case c.Phased && from == "txn OnCompletion":
		v = number(c.Action)
	case c.Phased && from == "txn ApplicationID" && c.Create:
		v = number(0)
	case c.Phased && from == "txn ApplicationID":
		v = word(1, math.MaxUint64)
	}
	v.from = from
	return v
}

// Unknown says why something has no bound, and where in the source.
type Unknown struct {
	Reason string
	At     avm.Span
}

// Everything that adds up along a path.
const (
	units      = iota // opcode cost
	early             // opcode cost until an inner application call has added budget
	logs              // log instructions
	logged            // bytes in them
	inner             // inner transactions
	boxNames          // box instructions whose name is not a constant
	boxWrites         // bytes of the boxes they leave behind
	otherNames        // the same two for boxes of other applications
	otherWrites
	totals
)

// total is the most of one quantity inside a piece of code, and the most when
// it is left at its end, which is negative if it never is.
type total struct {
	peak, out int64
	why       *Unknown
}

// endless is far above anything that a node can run and still exact in JSON.
const endless = 1 << 53

func sum(a, b int64) int64 { return min(a+b, endless) }

func product(a uint64, b int64) int64 { return int64(min(times(a, uint64(b)), endless)) }

func (t *total) add(more total) {
	if t.why == nil {
		t.why = more.why
	}
	if t.out < 0 {
		return
	}
	t.peak = max(t.peak, sum(t.out, more.peak))
	if more.out < 0 {
		t.out = -1
	} else {
		t.out = sum(t.out, more.out)
	}
}

// use is one box name or reference to something outside the application.
type use struct {
	kind   byte // b, a, s, p for box, account, asset, application, see references
	name   string
	number uint64
	whole  bool // the name is complete, not just a prefix
	at     avm.Span
}

// usage is what a piece of code takes, including the subroutines it calls.
type usage struct {
	sums  [totals]total
	stack int
	slots map[string]bool
	uses  map[use]bool
	calls bool // may submit application calls
}

func (u *usage) include(more *usage) {
	u.stack, u.calls = max(u.stack, more.stack), u.calls || more.calls
	for s := range more.slots {
		u.slots[s] = true
	}
	for s := range more.uses {
		u.uses[s] = true
	}
}

type state struct {
	stack, slots []value
	calls        bool // a finished member of the open inner group certainly is an application call
	opens        bool // so is the last one, unless its type is set again

	// Only for Oversized, see limits.go.
	cells []cell
	owed  []debt
}

func (s *state) clone() *state {
	return &state{slices.Clone(s.stack), slices.Clone(s.slots), s.calls, s.opens, slices.Clone(s.cells), slices.Clone(s.owed)}
}

func (s *state) key() string {
	var out strings.Builder
	for _, v := range s.stack {
		v.key(&out)
	}
	out.WriteString(strconv.FormatBool(s.calls) + strconv.FormatBool(s.opens))
	for _, v := range s.slots {
		v.key(&out)
	}
	for _, c := range s.cells {
		fmt.Fprintf(&out, "%q", c.key)
		c.value.key(&out)
	}
	if len(s.owed) > 0 {
		fmt.Fprint(&out, s.owed)
	}
	return out.String()
}

// each visits every entry that can hold a copy of a value.
func (s *state) each(do func(v *value)) {
	for i := range s.stack {
		do(&s.stack[i])
	}
	for i := range s.slots {
		do(&s.slots[i])
	}
	for i := range s.cells {
		do(&s.cells[i].value)
	}
}

func (t *test) mentions(id int) bool {
	return t != nil && (t.a.id == id || t.b.id == id || t.a.test.mentions(id) || t.b.test.mentions(id))
}

// forget frees an identity for a new value. Whatever still has it comes from
// an earlier turn of a loop or an earlier call.
func (s *state) forget(id int) {
	s.each(func(old *value) {
		if old.id == id {
			old.id = 0
		}
		if old.test.mentions(id) {
			old.test = nil
		}
	})
	s.lose(id)
}

// narrow applies a fact to all copies of v and reports whether it can hold.
func (s *state) narrow(v value, do func(v *value)) bool {
	possible := func(v *value) bool {
		words, texts := v.lo <= v.hi, v.min <= v.max && len(v.data) <= v.max
		return v.kind == avm.Word && words || v.kind == avm.Bytes && texts || v.kind == avm.Any && (words || texts)
	}
	if do(&v); !possible(&v) {
		return false
	}
	if v.id != 0 {
		s.each(func(old *value) {
			if old.id == v.id {
				do(old)
			}
		})
	}
	s.settle(v)
	return true
}

func (s *state) within(v value, lo, hi uint64) bool {
	if v.test != nil && v.test.op == "len" && !s.sized(v.test.a, lo, hi) {
		return false
	}
	if v.test != nil && v.test.op == "bitlen" && hi < 8*avm.MaxValue {
		s.narrow(v.test.a, func(v *value) {
			if v.bits == 0 || v.bits > int(hi)+1 {
				v.bits = int(hi) + 1
			}
			if v.lean {
				v.max = min(v.max, (v.bits+6)/8)
			}
		})
	}
	if v.test != nil && v.test.op == "extract_uint16" && hi < math.MaxUint16 {
		s.narrow(v.test.a, func(v *value) {
			if v.count == 0 || v.count > int(hi)+1 {
				v.count = int(hi) + 1
			}
		})
	}
	return s.narrow(v, func(v *value) { v.lo, v.hi = max(v.lo, lo), min(v.hi, hi) })
}

func (s *state) sized(v value, low, high uint64) bool {
	if v.test != nil && v.test.op == "b+" && high < avm.MaxValue { // no part is longer than the sum
		for _, part := range []value{v.test.a, v.test.b} {
			if part.lean && !s.sized(part, 0, high) {
				return false
			}
		}
	}
	return s.narrow(v, func(v *value) {
		v.min, v.max = max(v.min, int(min(low, avm.MaxValue+1))), int(min(uint64(v.max), high))
	})
}

// assume learns from a word being nonzero, or zero. It reports false if that
// cannot happen.
func (s *state) assume(v value, on bool) bool {
	if on && v.hi == 0 || !on && v.lo > 0 {
		return false
	}
	if on && !s.within(v, 1, math.MaxUint64) || !on && !s.within(v, 0, 0) {
		return false
	}
	t := v.test
	if t == nil {
		return true
	}
	op, a, b := t.op, t.a, t.b
	switch {
	case op == "!":
		return s.assume(a, !on)
	case op == "&&" && on, op == "||" && !on:
		return s.assume(a, on) && s.assume(b, on)
	}
	if !on {
		op = map[string]string{"<": ">=", ">=": "<", ">": "<=", "<=": ">", "==": "!=", "!=": "=="}[op]
	}
	if op == ">" || op == ">=" {
		op, a, b = map[string]string{">": "<", ">=": "<="}[op], b, a
	}
	switch op {
	case "<":
		return b.hi > 0 && a.lo < math.MaxUint64 && s.within(a, 0, b.hi-1) && s.within(b, a.lo+1, math.MaxUint64)
	case "<=":
		return s.within(a, 0, b.hi) && s.within(b, a.lo, math.MaxUint64)
	case "==":
		switch {
		case a.kind == avm.Word && b.kind == avm.Word:
			return s.within(a, b.lo, b.hi) && s.within(b, a.lo, a.hi)
		case a.kind == avm.Bytes && b.kind == avm.Bytes:
			return s.sized(a, uint64(b.min), uint64(b.max)) && s.sized(b, uint64(a.min), uint64(a.max))
		}
	case "!=":
		if a.kind == avm.Word && b.kind == avm.Word {
			return (!b.fixed() || b.lo > 0 || s.within(a, 1, math.MaxUint64)) && (!a.fixed() || a.lo > 0 || s.within(b, 1, math.MaxUint64))
		}
	}
	return true
}

// flow analyzes one program for one kind of call.
type flow struct {
	target *avm.Target
	code   []avm.Ins
	call   Call
	labels map[string]int
	slots  map[string]int    // dense numbers of the scratch slots in use
	pools  map[string]string // constants by pool instruction
	done   map[string]*passed
	long   map[avm.Span]string // operands above the limit of the target
	counts map[int]int         // different states that entered a routine
	bodies map[int]*body       // by start of a routine
	steps  int
	strict bool // follow global state and debts, see limits.go
	inputs int  // states of one routine before they are mixed
}

// passed is the effect of one routine on one state.
type passed struct {
	usage
	exit *state // nil if it never returns
}

// node is a run of instructions with one entry. It ends at a label, after a
// branch or where the path ends.
type node struct {
	usage
	in     *state
	joins  int
	turns  uint64
	starts map[int]uint64 // by origin, the most of a word that falls with each turn
	counts uint64         // what the index of a loop rises by
	falls  bool
	to     []int
	leaves *state // at retsub
}

type routine struct {
	*flow
	nodes   map[int]*node
	todo    []int
	current int
	blind   bool // it used a hidden value
}

const (
	maxInputs = 64      // states of one routine before they are mixed
	maxSteps  = 5 << 20 // instructions before the analysis gives up
	settle    = 3       // joins at a loop before its ranges widen
)

func (f *flow) routine(start int, in *state) (*passed, *Unknown) {
	key := strconv.Itoa(start) + in.key()
	if p := f.done[key]; p != nil {
		return p, nil
	}
	if f.counts[start]++; f.counts[start] > f.inputs {
		// Forget all details. Few such states exist, so this ends soon.
		in = in.clone()
		in.calls, in.opens, in.cells = false, false, nil
		in.loseAll()
		in.each(func(v *value) {
			if v.kind != hidden {
				*v = anything(avm.MaxValue)
			}
		})
		key = strconv.Itoa(start) + in.key()
		if p := f.done[key]; p != nil {
			return p, nil
		}
	}
	r := &routine{flow: f, nodes: map[int]*node{}}
	r.enter(-1, start, in)
	for len(r.todo) > 0 {
		at := slices.Min(r.todo) // mostly before what follows it
		r.todo = slices.DeleteFunc(r.todo, func(x int) bool { return x == at })
		if why := r.follow(at); why != nil {
			return nil, why
		}
	}
	p := r.finish(start)
	f.done[key] = p
	return p, nil
}

// enter brings a state to the start of a node.
func (r *routine) enter(from, at int, s *state) {
	if from >= 0 {
		r.nodes[from].to = append(r.nodes[from].to, at)
	}
	n := r.nodes[at]
	fresh := n == nil
	if fresh {
		n = &node{in: s, counts: r.code[at].Counts, falls: r.code[at].Falls, starts: map[int]uint64{}}
		r.nodes[at], r.todo = n, append(r.todo, at)
	}
	if n.falls && r.code[at+1].Op == "load" && r.code[at+2].Fail == nil && (r.code[at+2].Op == "bz" || r.code[at+2].Op == "bnz") {
		n.starts[from] = max(n.starts[from], s.slots[r.slots[r.code[at+1].Imm[0]]].hi)
	}
	if fresh {
		return
	}
	// Every loop jumps backwards somewhere.
	widen := false
	if at <= from {
		n.joins++
		widen = n.joins > settle
	}
	next := s.clone()
	next.calls, next.opens = n.in.calls && s.calls, n.in.opens && s.opens
	changed := next.calls != n.in.calls || next.opens != n.in.opens
	merge := func(old, now []value) {
		for i := range now {
			now[i] = join(old[i], now[i], widen)
			changed = changed || !same(old[i], now[i])
		}
	}
	if len(n.in.stack) != len(s.stack) {
		panic("resource: stack heights differ after avm.Check")
	}
	merge(n.in.stack, next.stack)
	merge(n.in.slots, next.slots)
	changed = next.meet(n.in, widen) || changed
	if changed {
		n.in = next
		if !slices.Contains(r.todo, at) {
			r.todo = append(r.todo, at)
		}
	}
}

// follow runs one node on its present state.
func (r *routine) follow(at int) *Unknown {
	n := r.nodes[at]
	n.to, n.leaves, n.turns = nil, nil, r.code[at].Turns
	n.usage = usage{slots: map[string]bool{}, uses: map[use]bool{}}
	r.current = at
	s := n.in.clone()
	for pc := at; ; pc++ {
		if pc >= len(r.code) {
			return &Unknown{Reason: "the code has no end"}
		}
		if pc > at && r.code[pc].Label != "" {
			r.enter(at, pc, s)
			return nil
		}
		if r.code[pc].Label != "" {
			continue
		}
		if r.steps++; r.steps > maxSteps {
			return &Unknown{Reason: "too many paths to follow", At: r.code[pc].Span}
		}
		n.stack = max(n.stack, len(s.stack))
		next, on, why := r.step(n, pc, s)
		if why != nil {
			return why
		}
		if r.blind {
			return &Unknown{Reason: "a subroutine uses more than was found", At: r.code[pc].Span}
		}
		if !on {
			return nil
		}
		s = next
		if op := r.code[pc].Op; r.code[pc].Fails() {
			continue // the way to the failure is counted here
		} else if op == "bz" || op == "bnz" || op == "match" || op == "switch" {
			r.enter(at, pc+1, s)
			return nil
		}
	}
}

// fails counts a logged failure that starts here. It only uses constants, so
// it is followed without the stack and the slots of the path, which can differ
// between the places that share it. The path itself goes on without it.
func (r *routine) fails(n *node, in avm.Ins, height int) *Unknown {
	p, why := r.routine(r.labels[in.Imm[0]], &state{})
	if why != nil {
		return why
	}
	for i, sum := range p.sums {
		n.sums[i].add(total{peak: sum.peak, why: sum.why})
	}
	n.stack = max(n.stack, height+p.stack)
	return nil
}

// limit takes the turns of a counting loop from the test at its start. The
// index is below the limit when a turn begins, so the highest value of the limit
// counts even if it changes. The lowest index at any test is not above the one
// that the loop started with. Zero stays, as another loop shares that start.
func (n *node) limit(v value) {
	t := v.test
	if n.counts == 0 || t == nil || t.op != "<" && t.op != ">" {
		return
	}
	index, limit := t.a, t.b
	if t.op == ">" {
		index, limit = t.b, t.a
	}
	if limit.hi < math.MaxUint64 { // else nothing is known
		n.turns = min(n.turns, avm.Rounds(index.lo, limit.hi, n.counts))
	}
}

// step runs one instruction. It reports false if no path goes on behind it.
func (r *routine) step(n *node, pc int, s *state) (*state, bool, *Unknown) {
	in := r.code[pc]
	op := r.target.Ops[in.Op]
	give := func(reason string) (*state, bool, *Unknown) {
		return nil, false, &Unknown{Reason: reason, At: in.Span}
	}
	if op == nil {
		return give("unknown instruction " + in.Op)
	}
	look := func(v *value) *value {
		r.blind = r.blind || v.kind == hidden
		return v
	}
	top := func(i int) *value { return look(&s.stack[len(s.stack)-1-i]) }
	drop := func(k int) []value {
		cut := len(s.stack) - k
		out := slices.Clone(s.stack[cut:])
		for i := range out {
			look(&out[i])
		}
		s.stack = s.stack[:cut]
		return out
	}
	push := func(vs ...value) { s.stack = append(s.stack, vs...) }
	depth := func() int { k, _ := strconv.Atoi(in.Imm[0]); return k }
	count := func(which int, much int64) { n.sums[which].add(total{peak: much, out: much}) }

	// What it costs depends on the operands.
	var args []value
	if k := len(op.In); k <= len(s.stack) {
		args = s.stack[len(s.stack)-k:]
	}
	var sizes []avm.Size
	for i, v := range args {
		look(&args[i])
		sizes = append(sizes, v.size())
	}
	if op.Limit > 0 {
		for _, v := range args {
			if v.max > op.Limit {
				reason := fmt.Sprintf("an operand of %s can have %d bytes, AVM %d takes %d: assert its length before, or use another type", in.Op, v.max, r.target.Version, op.Limit)
				if r.strict && v.id != 0 {
					s.owe(debt{v.id, op.Limit, in.Span, reason})
				} else {
					r.long[in.Span] = reason
				}
			}
		}
	}
	cost, err := op.Cost(in.Imm, sizes)
	if err != nil {
		return give(err.Error())
	}
	count(units, int64(cost))
	count(early, int64(cost))
	r.record(n, in, args, s)

	// Entries that move keep their identity.
	mark := func(v *value, id int) {
		if v.id == 0 {
			s.forget(id)
			v.id = id
		}
	}
	keep := func(v *value) { mark(v, 8*pc+8) }
	switch in.Op {
	case "dup":
		keep(top(0))
		push(*top(0))
	case "dup2":
		keep(top(0))
		mark(top(1), 8*pc+7)
		push(*top(1), *top(0))
	case "swap":
		*top(0), *top(1) = *top(1), *top(0)
	case "dig":
		keep(top(depth()))
		push(*top(depth()))
	case "bury":
		v := drop(1)
		*top(depth() - 1) = v[0]
	case "uncover":
		at := len(s.stack) - 1 - depth()
		v := *look(&s.stack[at])
		s.stack = append(slices.Delete(s.stack, at, at+1), v)
	case "dupn", "popn", "cover", "proto", "frame_dig", "frame_bury", "loads", "stores":
		// The compiler emits none of these, and the table does not say what
		// they do to the stack or to scratch.
		return give(in.Op + " is not analyzed")
	case "pushint", "pushints", "pushbytes", "pushbytess":
		for _, x := range in.Imm {
			v, ok := literal(in.Op, x)
			if !ok {
				return give("unreadable constant " + x)
			}
			push(v)
		}
	case "intcblock", "bytecblock":
		if _, ok := r.pools[in.Op+strconv.Itoa(pc)]; !ok {
			return give("constants change while the program runs")
		}
	case "intc", "intc_0", "intc_1", "intc_2", "intc_3", "bytec", "bytec_0", "bytec_1", "bytec_2", "bytec_3":
		pool, at, _ := strings.Cut(in.Op, "_")
		if at == "" {
			at = in.Imm[0]
		}
		v, ok := literal(pool+"block", r.pools[pool+at])
		if !ok {
			return give("a constant is missing from its block")
		}
		push(v)
	case "load":
		n.slots[in.Imm[0]] = true
		v := look(&s.slots[r.slots[in.Imm[0]]])
		keep(v)
		push(*v)
	case "store":
		n.slots[in.Imm[0]] = true
		*look(&s.slots[r.slots[in.Imm[0]]]) = drop(1)[0]
	case "assert":
		if !s.assume(drop(1)[0], true) {
			return nil, false, nil
		}
	case "b":
		if in.Fail != nil {
			return nil, false, r.fails(n, in, len(s.stack))
		}
		r.enter(r.current, r.labels[in.Imm[0]], s)
		return nil, false, nil
	case "bz", "bnz":
		v := drop(1)[0]
		if in.Fail != nil {
			if to := s.clone(); to.assume(v, in.Op == "bnz") {
				if why := r.fails(n, in, len(s.stack)); why != nil {
					return nil, false, why
				}
			}
			return s, s.assume(v, in.Op == "bz"), nil
		}
		n.limit(v)
		if to := s.clone(); to.assume(v, in.Op == "bnz") {
			r.enter(r.current, r.labels[in.Imm[0]], to)
		}
		return s, s.assume(v, in.Op == "bz"), nil
	case "switch":
		v := drop(1)[0]
		for i, name := range in.Imm {
			if to := s.clone(); v.lo <= uint64(i) && uint64(i) <= v.hi && to.within(v, uint64(i), uint64(i)) {
				r.enter(r.current, r.labels[name], to)
			}
		}
		return s, v.hi >= uint64(len(in.Imm)) && s.within(v, uint64(len(in.Imm)), math.MaxUint64), nil
	case "match":
		v := drop(1)[0]
		for i, x := range drop(len(in.Imm)) {
			_, equal, other := decide("==", x, v)
			if equal {
				r.enter(r.current, r.labels[in.Imm[i]], s.clone())
			}
			if !other {
				return nil, false, nil
			}
		}
	case "callsub":
		p, exit, why := r.through(r.labels[in.Imm[0]], s)
		if why != nil {
			return nil, false, why
		}
		for i := range n.sums {
			n.sums[i].add(p.sums[i])
		}
		n.include(&p.usage)
		return exit, exit != nil, nil
	case "retsub":
		n.leaves = s
		return nil, false, nil
	case "return":
		if top(0).hi > 0 {
			for _, d := range s.owed {
				r.long[d.at] = d.reason
			}
		}
		return nil, false, nil
	case "err":
		return nil, false, nil
	default:
		if len(args) != len(op.In) {
			return give("operands are missing")
		}
		for i := range op.Out {
			s.forget(8*pc + i + 1)
		}
		out := r.call.compute(op, in.Imm, slices.Clone(args))
		if r.target.Limited {
			significant(op, args, out)
		}
		if in.Op == "btoi" && !s.sized(args[0], 0, 8) {
			return nil, false, nil
		}
		if r.strict {
			s.global(in.Op, args, out)
		}
		drop(len(op.In))
		for i := range out {
			if out[i].id == 0 { // select returns a copy that has one
				out[i].id = 8*pc + i + 1
			}
		}
		if r.strict {
			s.remember(in.Op, args, out)
		}
		push(out...)
	}
	return s, true, nil
}
