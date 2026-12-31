package front

import (
	"slices"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// effects names what an operation does where some code may not do it.
type effects map[string]string

const (
	buildsInner = "builds an inner transaction"
	writesState = "writes state"
	usesBox     = "uses a box"
	setsAccess  = "changes who can use the boxes"
	logsError   = "fails with a logged error, and the log of a failed clear program is lost"
)

// Box operations by effect, for the boxes of this and of other applications.
var (
	BoxWrites = []string{"box_create", "box_del", "box_put", "box_replace", "box_resize", "box_splice",
		"app_box_create", "app_box_del", "app_box_put", "app_box_replace", "app_box_resize", "app_box_splice"}
	BoxReads = []string{"box_get", "box_len", "box_extract", "app_box_get", "app_box_len", "app_box_extract"}
)

// writes is forbidden to readonly methods.
var writes = effects{"itxn_begin": buildsInner}.with(writesState, BoxWrites...).with(setsAccess, "app_params_set").
	with(writesState, "app_global_put", "app_global_del", "app_local_put", "app_local_del")

// clearless is forbidden to clear programs.
var clearless = effects{"itxn_begin": buildsInner}.with(usesBox, BoxWrites...).with(usesBox, BoxReads...).with(logsError, logging)

// logging stands for a failure with a log, which is no operation of its own.
const logging = "errors.Logged"

// of returns the effect of one instruction, or nothing.
func (bad effects) of(in *ir.Instr) string {
	if in.Log != "" {
		return bad[logging]
	}
	return bad[in.Op]
}

func (bad effects) with(does string, ops ...string) effects {
	for _, op := range ops {
		bad[op] = does
	}
	return bad
}

// instructions lists the code of blocks, with a panic that logs as one more.
func instructions(blocks []*ir.Block) (code []*ir.Instr) {
	for _, b := range blocks {
		code = append(code, b.Code...)
		if b.Log != "" {
			code = append(code, &ir.Instr{Op: "err", Log: b.Log, Span: b.Span})
		}
	}
	return code
}

// reachable adds the code of all functions that code calls, once each.
func reachable(code []*ir.Instr) []*ir.Instr {
	code, seen := slices.Clone(code), map[*ir.Func]bool{}
	for i := 0; i < len(code); i++ {
		if f := code[i].Callee; f != nil && !seen[f] {
			seen[f] = true
			code = append(code, instructions(f.Blocks)...)
		}
	}
	return code
}

// reach returns a function that finds one such effect behind a call, if any.
func (bad effects) reach() func(f *ir.Func) string {
	memo := map[*ir.Func]string{}
	var find func(f *ir.Func) string
	find = func(f *ir.Func) string {
		if what, ok := memo[f]; ok {
			return what
		}
		memo[f] = ""
		for _, in := range instructions(f.Blocks) {
			what := bad.of(in)
			if in.Op == ir.OpCall {
				what = find(in.Callee)
			}
			if what != "" {
				memo[f] = what
				break
			}
		}
		return memo[f]
	}
	return find
}

// forbid reports each operation and each call in code that has a bad effect.
func (u *unit) forbid(code []*ir.Instr, bad effects, id, who string) {
	find := bad.reach()
	for _, in := range code {
		if what := bad.of(in); what != "" {
			u.report(u.pos(in.Span.Start), id, "%s %s", who, what)
		} else if in.Op == ir.OpCall && find(in.Callee) != "" {
			u.report(u.pos(in.Span.Start), id, "%s calls %s, which %s", who, in.Callee.Name, find(in.Callee))
		}
	}
}
