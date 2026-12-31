package backend

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// Places that log the same error and fail share one block of instructions. In
// front of it the stack does not matter, so an assertion can jump there from
// the middle of an expression and costs as much as one without a log.

// prefix is what every logged error starts with, see ARC-65.
const prefix = "ERR:"

// tail names the block of an error.
func tail(f *avm.Fail) string {
	code, _, _ := strings.Cut(strings.TrimPrefix(f.Log, prefix), ":")
	return "err_" + code
}

// joiner is the subroutine that puts the prefix in front of a code.
const joiner = "err_"

// tails adds the block of each error that the code jumps to, in the order of
// first use. In the split form they share the prefix. Each keeps its own log
// and err, because these are where the program can stop: a client that only
// knows the program counter still finds the right text. The subroutine is in
// the middle, where short calls reach it from most blocks.
func tails(code []avm.Ins, split bool) ([]avm.Ins, error) {
	made := map[string]avm.Fail{}
	var blocks [][]avm.Ins
	for _, in := range code {
		if !in.Fails() {
			continue
		}
		label, f := in.Imm[0], *in.Fail
		if f.Span = (avm.Span{}); made[label] == f {
			continue
		} else if made[label] != (avm.Fail{}) {
			return nil, fmt.Errorf("two errors with the code of %q", f.Log)
		}
		made[label] = f
		block := func(ops ...avm.Ins) []avm.Ins {
			for i := range ops {
				ops[i].Note, ops[i].Origin = "logged error", f
			}
			return append([]avm.Ins{{Label: label}}, ops...)
		}
		push := func(s string) avm.Ins { return avm.Ins{Op: "pushbytes", Imm: []string{fmt.Sprintf("0x%x", s)}} }
		// The log fails itself behind 32 others, or beyond 1,024 bytes.
		log, fail := avm.Ins{Op: "log", Message: f.Message}, avm.Ins{Op: "err", Message: f.Message}
		if rest, ok := strings.CutPrefix(f.Log, prefix); ok && split {
			blocks = append(blocks, block(push(rest), avm.Ins{Op: "callsub", Imm: []string{joiner}}, log, fail))
		} else {
			blocks = append(blocks, block(push(f.Log), log, fail))
		}
	}
	if split && len(blocks) > 0 {
		sub := []avm.Ins{{Label: joiner}, {Op: "pushbytes", Imm: []string{fmt.Sprintf("0x%x", prefix)}}, {Op: "swap"}, {Op: "concat"}, {Op: "retsub"}}
		for i := range sub[1:] {
			sub[1+i].Note, sub[1+i].Origin = "logged error", joiner
		}
		blocks = slices.Insert(blocks, (len(blocks)+1)/2, sub)
	}
	return append(code, slices.Concat(blocks...)...), nil
}

// place moves the block of an error to the first jump that is there only to
// reach it, and saves that jump.
func place(code []avm.Ins) []avm.Ins {
	for at := 0; at < len(code); at++ {
		in := code[at]
		if in.Op != "b" || in.Fail == nil {
			continue
		}
		from := slices.IndexFunc(code, func(x avm.Ins) bool { return x.Label == in.Imm[0] })
		to := from
		for code[to].Op != "err" {
			to++
		}
		if from < at {
			continue // it has its place
		}
		block := slices.Clone(code[from : to+1])
		block[1].Fail = in.Fail
		code = slices.Concat(code[:at], block, code[at+1:from], code[to+1:])
	}
	return code
}

// describe gives the instructions of the blocks the places in the source that
// lead there.
func describe(code []avm.Ins) {
	places := map[string][]avm.Span{}
	for _, in := range code {
		if in.Fails() {
			places[in.Imm[0]] = append(places[in.Imm[0]], in.Fail.Span)
		}
		if in.Fail != nil {
			places[joiner] = append(places[joiner], in.Fail.Span)
		}
	}
	var spans []avm.Span
	for i := range code {
		in := &code[i]
		if in.Label != "" {
			spans = append(spans, places[in.Label]...)
			continue
		}
		if in.Fail != nil && !in.Fails() {
			spans = append(spans, in.Fail.Span)
		}
		if len(spans) == 0 {
			continue
		}
		slices.SortFunc(spans, func(a, b avm.Span) int { return slices.Compare([]int{a.Start, a.End}, []int{b.Start, b.End}) })
		spans = slices.Compact(spans)
		if in.Span = spans[0]; len(spans) > 1 {
			in.Places = spans
		}
		if in.Op == "err" || in.Op == "retsub" {
			spans = nil
		}
	}
}
