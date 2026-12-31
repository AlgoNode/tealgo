package prove

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// lookup accepts code that finds the case of a match on byte strings by a
// number made from the subject. It takes nothing from the pass that chose the
// number: value computes it from the code for every case. Each way of the code
// then keeps the cases that go there. All other values must still miss behind
// every way, because the smaller match has the same last target. Making the
// number may only fail where a miss does the same.
//
// The first result tells whether the path splits.
func (p *prover) lookup(source, code event, machine side) (split, ok bool) {
	if source.what != choose || len(code.args) == 0 {
		return false, false
	}
	b := p.top().block
	subject, miss := source.args[0], b.To[len(b.Cases)]
	made := code.args[0]
	if code.what == pass {
		// A test that fails like the miss: of the length, before a byte is read.
		// It must hold for every case. All else would miss in the source too.
		if len(miss.Code) > 0 || miss.Exit != ir.Trap || miss.Span != code.span || miss.Text != code.note || miss.Log != code.log {
			return false, false
		}
		for _, c := range b.Cases {
			if v, ok := p.value(made, subject, c.Data); !ok || v == 0 {
				return false, false
			}
		}
		p.true[made] = true
		machine(0, nil)
		return false, true
	}
	name, operation := strings.CutPrefix(code.what, other)
	if operation {
		if !slices.Contains([]string{"getbit", "getbyte", "%"}, name) {
			return false, false
		}
		made = p.build(name, nil, code.args)[0]
	} else if code.what != choose && code.what != branch {
		return false, false
	}
	var found []uint64
	for _, c := range b.Cases {
		v, ok := p.value(made, subject, c.Data)
		if !ok {
			return false, false
		}
		found = append(found, v)
	}
	if operation {
		fails := len(miss.Code) == 0 && miss.Exit == ir.Trap && miss.Log == "" && miss.Span == code.span && code.note == miss.Text
		if !fails && !p.long(subject, len(b.Cases[0].Data)) {
			return false, false
		}
		machine(0, []term{made})
		return false, true
	}
	last := 1 // the way of all other numbers
	if code.what == choose {
		last = len(code.args) - 1
		for i, t := range code.args[1:] {
			if !p.is(t, uint64(i)) {
				return false, false // not a switch
			}
		}
	}
	place, state := p.place, p.state
	for way := range last + 1 {
		p.place, p.state = place, state.clone()
		p.frames = slices.Clone(place.frames)
		if left := p.keep(b, func(i int) bool { return min(found[i], uint64(last)) == uint64(way) }); left != nil {
			*p.top() = frame{left, 0}
		} else {
			p.enter(miss, nil)
		}
		if way == 1 {
			p.true[made] = true // one, or not zero if this is the last way
		}
		machine(way, nil)
		p.work = append(p.work, work{p.place, p.state})
	}
	return true, true
}

// part names a match with some of its cases.
type part struct {
	of    *ir.Block
	cases string
}

// keep returns the match at the end of b with some of its cases, or nil without
// any.
func (p *prover) keep(b *ir.Block, on func(int) bool) *ir.Block {
	out := &ir.Block{ID: b.ID, Exit: ir.Match, Args: b.Args, Span: b.Span}
	for i, c := range b.Cases {
		if on(i) {
			out.Cases, out.To = append(out.Cases, c), append(out.To, b.To[i])
		}
	}
	if len(out.Cases) == 0 {
		return nil
	}
	out.To = append(out.To, b.To[len(b.Cases)])
	key := part{b, fmt.Sprint(out.Cases)}
	if p.parts[key] == nil {
		p.parts[key] = out
	}
	return p.parts[key]
}

// long reports whether the path has compared the length of the subject with
// size. Then no operation can fail that value computes for a case of that size.
func (p *prover) long(subject term, size int) bool {
	n := p.pure("len", nil, []term{subject})[0]
	return p.true[p.pure("==", nil, []term{n, p.number(uint64(size))})[0]]
}

// value computes a word for one value of the subject. It reports false where
// the AVM would trap and for everything that it does not know. Positions and
// divisors must be constants, so that they fit every value or none of a length.
func (p *prover) value(t, subject term, is string) (uint64, bool) {
	n := p.list[t]
	if n.word != nil {
		return *n.word, true
	}
	if n.op == "len.0" && n.args[0] == subject {
		return uint64(len(is)), true
	}
	if len(n.args) != 2 {
		return 0, false
	}
	x, y := n.args[0], n.args[1]
	if n.op == "==.0" {
		a, ok := p.value(x, subject, is)
		b, also := p.value(y, subject, is)
		w, _ := ir.Fold("==", []uint64{a, b})
		return w, ok && also
	}
	if p.list[y].word == nil {
		return 0, false
	}
	switch at := *p.list[y].word; n.op {
	case "getbyte.0":
		if x == subject && at < uint64(len(is)) {
			return uint64(is[at]), true
		}
	case "getbit.0":
		if x == subject && at/8 < uint64(len(is)) {
			return uint64(is[at/8]>>(7-at%8)) & 1, true
		}
	case "%.0":
		if v, ok := p.value(x, subject, is); ok {
			return ir.Fold("%", []uint64{v, at})
		}
	}
	return 0, false
}
