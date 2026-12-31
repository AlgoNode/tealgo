package avm

import (
	"fmt"
	"slices"
	"strings"
)

// CheckInner follows every path of the finished code once more and requires
// that inner groups open, change and close in turn. Paths that meet agree on
// whether a group is open, no subroutine receives or returns an open one, and
// results are read only where a submission can have come before. It does not
// know the source rules, such as how often a loop runs at least.
func CheckInner(code []Ins) error {
	labels, uses := map[string]int{}, map[string]bool{}
	zero := []string{"pushint 0"} // the ways to push it, one of them from the constant block
	for i, in := range code {
		if at := slices.Index(in.Imm, "0"); in.Op == "intcblock" && at >= 0 {
			zero = append(zero, fmt.Sprintf("intc_%d", at), fmt.Sprintf("intc %d", at))
		}
		if in.Label != "" {
			labels[in.Label] = i
		}
	}
	type state struct{ open, sent bool }
	var walk func(start int, name string) error
	walk = func(start int, name string) error {
		type step struct {
			at int
			state
		}
		uses[name] = false
		seen, todo := map[int]state{}, []step{{at: start}}
		for len(todo) > 0 {
			at, s := todo[len(todo)-1].at, todo[len(todo)-1].state
			todo = todo[:len(todo)-1]
			for ; ; at++ {
				in := code[at]
				if old, ok := seen[at]; ok {
					if old.open != s.open {
						return fmt.Errorf("instruction %d: an inner group is open on some paths only", at)
					}
					if s.sent = s.sent || old.sent; s == old {
						break
					}
				}
				seen[at] = s
				fits := true
				switch in.Op {
				case "itxn_begin":
					fits, s = !s.open, state{open: true}
				case "itxn_next", "itxn_field":
					fits = s.open
				case "itxn_submit":
					fits, s = s.open, state{sent: true}
				case "callsub":
					sub := in.Imm[0]
					if _, done := uses[sub]; !done {
						if err := walk(labels[sub], sub); err != nil {
							return err
						}
					}
					if uses[sub] {
						fits, s, uses[name] = !s.open, state{}, true
					}
				case "retsub":
					fits = !s.open
				case "return": // only a rejection may drop an open group
					fits = !s.open || at > 0 && slices.Contains(zero, strings.Join(append([]string{code[at-1].Op}, code[at-1].Imm...), " "))
				default:
					if strings.HasPrefix(in.Op, "gitxn") {
						fits = s.sent && !s.open
					}
				}
				if !fits {
					return fmt.Errorf("instruction %d: misplaced %s", at, in.Op)
				}
				if strings.HasPrefix(in.Op, "itxn_") {
					uses[name] = true
				}
				// A logged failure has no inner transactions and drops an open group.
				if !in.Fails() && (in.Op == "b" || in.Op == "bz" || in.Op == "bnz" || in.Op == "match" || in.Op == "switch") {
					for _, to := range in.Imm {
						todo = append(todo, step{labels[to], s})
					}
				}
				if in.Op == "b" || in.Op == "retsub" || in.Op == "return" || in.Op == "err" {
					break
				}
			}
		}
		return nil
	}
	if len(code) == 0 {
		return nil
	}
	return walk(0, "")
}
