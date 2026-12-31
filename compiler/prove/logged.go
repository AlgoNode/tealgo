package prove

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// A logged failure is one event: the program logs a text and fails. The code
// marks it, at a jump that goes to one or at the first instruction of one that
// no jump leads to. The mark names a place in the source. It is a claim and no
// evidence, so this is what makes it true:
//
//   - From there on the code pushes constants, joins them with concat, logs the
//     one that is left and runs err. It can swap the last two, and a subroutine
//     can do all but the log and the err. Nothing else may stand in between: no
//     jump, no other log and no use of what was on the stack or in a slot.
//   - The event has the text that these instructions log and the place of the
//     mark. The TGIR has to fail there with the same text, see event.same.
//   - The log and the err are where the program can stop. They name the text of
//     the mark, and its place among theirs, because several marks share a block.
//   - A marked bz fails for zero and a marked bnz for any other word, so each is
//     an assertion of the opposite. The other way goes on behind it.
//
// Without a mark the same instructions are an ordinary log and an ordinary
// failure, as for Log and Trap in the source.

// logged returns what the code at a place logs before it fails, and reports
// false if it does anything else or describes another failure than f.
func (p *prover) logged(at int, f *avm.Fail) (string, bool) {
	var stack []string
	text, back := "", -1 // where a subroutine returns to
	for ; at < len(p.code); at++ {
		in := p.code[at]
		if in.Label != "" {
			continue
		}
		push := func(imm string) bool {
			b, err := hex.DecodeString(strings.TrimPrefix(imm, "0x"))
			stack = append(stack, string(b))
			return err == nil && text == ""
		}
		names := func() bool {
			all := in.Places
			if all == nil {
				all = []avm.Span{in.Span}
			}
			return in.Message == f.Message && all[0] == in.Span && slices.Contains(all, f.Span)
		}
		name, index, short := strings.Cut(in.Op, "_")
		n := len(stack)
		switch {
		case in.Op == "pushbytes" && push(in.Imm[0]):
		case name == "bytec":
			if !short {
				index = in.Imm[0]
			}
			list := p.pools["bytecblock"]
			if i, err := strconv.Atoi(index); err != nil || i >= len(list) || !push(list[i]) {
				return "", false
			}
		case in.Op == "concat" && n > 1:
			stack = append(stack[:n-2], stack[n-2]+stack[n-1])
		case in.Op == "swap" && n > 1:
			stack[n-2], stack[n-1] = stack[n-1], stack[n-2]
		case in.Op == "callsub" && back < 0:
			at, back = p.labels[in.Imm[0]], at
		case in.Op == "retsub" && back >= 0:
			at, back = back, -1
		case in.Op == "log" && n == 1 && text == "" && back < 0 && names():
			stack, text = nil, stack[0]
		case in.Op == "err":
			return text, text != "" && n == 0 && names()
		default:
			return "", false
		}
	}
	return "", false
}

// marked returns the logged failure that the instruction at a place claims, or
// nil without a mark.
func (p *prover) marked(at int) (*event, error) {
	in := p.code[at]
	if in.Fail == nil {
		return nil, nil
	}
	if in.Fails() {
		at = p.labels[in.Imm[0]]
	}
	text, ok := p.logged(at, in.Fail)
	if !ok {
		return nil, fmt.Errorf("%s does not lead to its log and failure", in.Op)
	}
	return &event{what: fail, span: in.Fail.Span, note: in.Fail.Message, log: text}, nil
}

// checks turns a marked conditional jump into the event of an assertion.
func (p *prover) checks(in avm.Ins, value term, next func()) (event, side, error) {
	e, err := p.marked(p.pc)
	if err != nil {
		return event{}, nil, err
	}
	t := p.fact(value, in.Op == "bz")
	switch {
	case p.never(t):
		return *e, func(int, []term) {}, nil
	case p.known(t):
		next()
		return event{}, nil, nil
	}
	e.what, e.args = pass, []term{t}
	return *e, func(int, []term) { next() }, nil
}
