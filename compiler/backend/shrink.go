package backend

import (
	"cmp"
	"encoding/binary"
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// tidy repeats local rewrites until nothing changes.
func tidy(code []avm.Ins) []avm.Ins {
	changed := true
	for round := 0; changed && round < 100; round++ {
		n := len(code)
		code, changed = jumps(code)
		code = dropUnusedLabels(code)
		changed = changed || len(code) != n
	}
	return code
}

// jumps makes one pass over the code.
func jumps(code []avm.Ins) ([]avm.Ins, bool) {
	at := map[string]int{}
	for i, in := range code {
		if in.Label != "" {
			at[in.Label] = i
		}
	}
	// land finds the first instruction that runs at i.
	land := func(i int) int {
		for i < len(code) && code[i].Label != "" {
			i++
		}
		return i
	}
	is := func(i int, op string) bool { return i < len(code) && code[i].Op == op }
	falls := func(i int, label string) bool { // control reaches the label without a jump
		for i++; i < len(code) && code[i].Label != ""; i++ {
			if code[i].Label == label {
				return true
			}
		}
		return false
	}
	var out []avm.Ins
	mixed := map[string]avm.Span{} // labels where more than one loop may start now, and one of them
	changed, dead := false, false
	for i := 0; i < len(code); i++ {
		in := code[i]
		if in.Label != "" {
			dead = false
			out = append(out, in)
			continue
		}
		if dead {
			changed = true
			continue
		}
		switch in.Op {
		case "b", "bz", "bnz", "match", "switch":
			imm := slices.Clone(in.Imm)
			for k, label := range imm {
				if to := land(at[label]); is(to, "b") && code[to].Imm[0] != label {
					if code[to].Fail != nil {
						if in.Op == "match" || in.Op == "switch" {
							continue // it has no room for the place in the source
						}
						in.Fail = code[to].Fail
					}
					for i := at[label]; code[i].Label != ""; i++ {
						if code[i].Turns > 0 {
							if next := code[to].Imm[0]; mixed[next] == (avm.Span{}) {
								mixed[next] = code[i].Span
							}
						}
					}
					imm[k], changed = code[to].Imm[0], true
				}
			}
			in.Imm = imm
		}
		switch {
		case in.Fail != nil && in.Op == "b":
			// place finds a better one for the block.
		case (in.Op == "bz" || in.Op == "bnz") && in.Fail == nil && is(i+1, "b") && code[i+1].Fail != nil && falls(i+1, in.Imm[0]):
			// The jump over a logged failure goes there instead. If it leaves for
			// another failure itself, both stay: that one comes first in the source.
			in.Op, in.Imm, in.Fail = map[string]string{"bz": "bnz", "bnz": "bz"}[in.Op], code[i+1].Imm, code[i+1].Fail
			i, changed = i+1, true
		case in.Op == "b" && falls(i, in.Imm[0]):
			changed = true
			continue
		case in.Op == "b":
			if end := ending(code[land(at[in.Imm[0]]):]); len(end) > 0 {
				out, changed, dead = append(out, end...), true, true
				continue
			}
		case in.Op == "bz" && is(land(at[in.Imm[0]]), "err"):
			// The failure keeps the source position of the err instruction.
			in = code[land(at[in.Imm[0]])]
			in.Op, changed = "assert", true
		case (in.Op == "bz" || in.Op == "bnz") && len(out) > 0 && out[len(out)-1].Op == "!":
			// The jump takes over the position of a kind check in the negation.
			in.Op, in.Span = map[string]string{"bz": "bnz", "bnz": "bz"}[in.Op], out[len(out)-1].Span
			out, changed = out[:len(out)-1], true
		}
		out = append(out, in)
		dead = in.Op == "b" || in.Op == "return" || in.Op == "err" || in.Op == "retsub"
	}
	for i := range out {
		if loop, ok := mixed[out[i].Label]; ok && out[i].Label != "" {
			out[i].Turns, out[i].Counts, out[i].Falls = avm.Unbounded, 0, false
			if out[i].Span == (avm.Span{}) {
				out[i].Span = loop
			}
		}
	}
	return out, changed
}

// ending returns the final instructions of a path when they need no more
// bytes than a jump to them.
func ending(code []avm.Ins) []avm.Ins {
	const jump = 2 // the shortest branch
	size := 0
	for i, in := range code {
		if in.Label != "" {
			continue
		}
		n, err := in.Size()
		if size += n; err != nil || size > jump {
			return nil
		}
		switch in.Op {
		case "return", "err", "retsub":
			return slices.DeleteFunc(slices.Clone(code[:i+1]), func(in avm.Ins) bool { return in.Label != "" })
		case "b", "bz", "bnz", "match", "switch", "callsub":
			return nil
		}
	}
	return nil
}

// constant counts the uses of one immediate.
type constant struct {
	imm         string
	uses, bytes int
}

// pool moves repeated constants to blocks at the start of the program.
func pool(code []avm.Ins) []avm.Ins {
	if len(code) == 0 {
		return code
	}
	first := code[0]
	for _, in := range code {
		if in.Label == "" {
			first = in
			break
		}
	}
	var blocks []avm.Ins
	short := map[string]avm.Ins{} // by the instruction that it replaces
	for _, kind := range []struct{ push, block, short string }{{"pushint", "intcblock", "intc"}, {"pushbytes", "bytecblock", "bytec"}} {
		list := choose(code, kind.push)
		if len(list) == 0 {
			continue
		}
		blocks = append(blocks, avm.Ins{Op: kind.block, Imm: list, Span: first.Span, Note: "constants", Origin: kind.block})
		for i, imm := range list {
			in := avm.Ins{Op: kind.short, Imm: []string{strconv.Itoa(i)}}
			if i < 4 {
				in = avm.Ins{Op: kind.short + "_" + strconv.Itoa(i)}
			}
			short[kind.push+imm] = in
		}
	}
	out := blocks
	for _, in := range code {
		if len(in.Imm) == 1 {
			if s, ok := short[in.Op+in.Imm[0]]; ok {
				in.Op, in.Imm = s.Op, s.Imm
			}
		}
		out = append(out, in)
	}
	return out
}

// choose lists the constants that save bytes in a block. The first four take
// one byte at each use, the others take two.
func choose(code []avm.Ins, push string) []string {
	var all []*constant
	seen := map[string]*constant{}
	for _, in := range code {
		if in.Op != push {
			continue
		}
		c := seen[in.Imm[0]]
		if c == nil {
			n, _ := in.Size()
			c = &constant{imm: in.Imm[0], bytes: n - 1}
			seen[c.imm], all = c, append(all, c)
		}
		c.uses++
	}
	// A pooled constant takes its bytes once in the block.
	far := func(c *constant) int { return c.uses*(c.bytes-1) - c.bytes }
	near := func(c *constant) int { return far(c) + c.uses }
	extra := func(c *constant) int { return near(c) - max(far(c), 0) }
	slices.SortStableFunc(all, func(a, b *constant) int { return cmp.Compare(extra(b), extra(a)) })
	var list []string
	saved := 0
	for i, c := range all {
		if gain := far(c); i >= 4 && gain > 0 && i < 256 {
			list, saved = append(list, c.imm), saved+gain
		} else if gain := near(c); i < 4 && gain > 0 {
			list, saved = append(list, c.imm), saved+gain
		}
	}
	if header := 1 + len(binary.AppendUvarint(nil, uint64(len(list)))); saved <= header {
		return nil
	}
	return list
}
