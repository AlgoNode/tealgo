package resource

import (
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// body is what a subroutine and those below it consist of.
type body struct {
	code  map[int]bool // instructions
	slots map[int]bool // dense numbers of the scratch slots that they name
	takes int          // stack entries that it can reach
	grows int          // how many more there are when it returns
	back  bool         // it can return
	open  bool         // not complete yet
	why   *Unknown     // it closes a circle of calls, so the rest may be too small
}

// hidden is the kind of a value that a subroutine should not need. Using one
// shows that its body was measured wrong, see step.
const hidden avm.Kind = '-'

func (f *flow) body(start int) *body {
	if b := f.bodies[start]; b != nil {
		return b
	}
	b := &body{code: map[int]bool{}, slots: map[int]bool{}, open: true}
	f.bodies[start] = b
	type place struct{ pc, height int }
	for todo := []place{{start, 0}}; len(todo) > 0; {
		at := todo[len(todo)-1]
		if todo = todo[:len(todo)-1]; b.code[at.pc] || at.pc == len(f.code) {
			continue
		}
		b.code[at.pc] = true
		in, height := f.code[at.pc], at.height
		// needs counts the entries that an instruction reaches, leaves what is
		// there instead of them.
		needs, leaves, n, ends := 0, 0, 0, false
		if len(in.Imm) == 1 {
			n, _ = strconv.Atoi(in.Imm[0])
		}
		if op := f.target.Ops[in.Op]; op != nil {
			needs, leaves = len(op.In), len(op.Out)
		}
		switch in.Op {
		case "dup":
			needs, leaves = 1, 2
		case "swap":
			needs, leaves = 2, 2
		case "dig":
			needs, leaves = n+1, n+2
		case "uncover":
			needs, leaves = n+1, n+1
		case "bury":
			needs, leaves = n+1, n
		case "pushints", "pushbytess":
			needs, leaves = 0, len(in.Imm)
		case "match":
			needs, leaves = len(in.Imm)+1, 0
		case "load", "store":
			b.slots[f.slots[in.Imm[0]]] = true
		case "callsub":
			to := f.labels[in.Imm[0]]
			inner := f.body(to)
			if inner.open {
				b.why = &Unknown{Reason: "a subroutine calls itself", At: f.code[to].Span}
			}
			needs, leaves, ends = inner.takes, inner.takes+inner.grows, !inner.back
			for pc := range inner.code {
				b.code[pc] = true
			}
			for i := range inner.slots {
				b.slots[i] = true
			}
		case "retsub":
			b.grows, b.back = height, true
		}
		b.takes = max(b.takes, needs-height)
		height += leaves - needs
		if slices.Contains([]string{"b", "bz", "bnz", "match", "switch"}, in.Op) {
			for _, name := range in.Imm {
				todo = append(todo, place{f.labels[name], height})
			}
		}
		if !ends && !slices.Contains([]string{"b", "retsub", "return", "err"}, in.Op) {
			todo = append(todo, place{at.pc + 1, height})
		}
	}
	b.open = false
	return b
}

// any reports whether some identity in a value or its test passes.
func (v value) any(pass func(id int) bool) bool {
	return v.id != 0 && pass(v.id) || v.test != nil && (v.test.a.any(pass) || v.test.b.any(pass))
}

// through follows a subroutine without the entries of its caller that it can
// neither use nor learn about. Callers that differ only there would count as
// different states, which are mixed if they are too many. The entries come back
// afterwards.
func (r *routine) through(start int, s *state) (*passed, *state, *Unknown) {
	b := r.body(start)
	if b.why != nil {
		return nil, nil, b.why
	}
	below := max(len(s.stack)-b.takes, 0) // instructions that are not analyzed can seem to reach further
	// What the subroutine learns about a value also holds for its copies.
	shared := map[int]bool{}
	note := func(id int) bool { shared[id] = true; return false }
	for _, v := range s.stack[below:] {
		v.any(note)
	}
	for i := range b.slots {
		s.slots[i].any(note)
	}
	for _, c := range s.cells {
		c.any(note)
	}
	in := s.clone()
	for i, v := range in.stack[:below] {
		if !shared[v.id] {
			in.stack[i] = value{kind: hidden}
		}
	}
	for i, v := range in.slots {
		if !b.slots[i] && !shared[v.id] {
			in.slots[i] = value{kind: hidden}
		}
	}
	p, why := r.routine(start, in)
	if why != nil || p.exit == nil {
		return p, nil, why
	}
	out := p.exit.clone()
	// An identity from an earlier call now belongs to a value of this one.
	again := func(id int) bool { return b.code[(id-1)/8] }
	back := func(v value) value {
		if v.id != 0 && again(v.id) {
			v.id = 0
		}
		if v.test != nil && (v.test.a.any(again) || v.test.b.any(again)) {
			v.test = nil
		}
		return v
	}
	for i, v := range s.stack[:below] {
		if !shared[v.id] {
			out.stack[i] = back(v)
		}
	}
	for i, v := range s.slots {
		if !b.slots[i] && !shared[v.id] {
			out.slots[i] = back(v)
		}
	}
	return p, out, nil
}
