package prove

import (
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

// Each fault that a logged failure can have, in the code of the optimizer.
func TestCatchesLogged(t *testing.T) {
	entry := approval(t, "../../compiler/prove/testdata/logged")
	code, entry, fixed, err := opt.Program(entry, opt.Lookup{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(entry, code, fixed); err != nil {
		t.Fatal(err)
	}
	text := func(s string) string { return "0x" + hex.EncodeToString([]byte(s)) }
	find := func(list []avm.Ins, op string, from int) int {
		n := slices.IndexFunc(list[from:], func(in avm.Ins) bool { return in.Op == op })
		if n < 0 {
			t.Fatal("no", op)
		}
		return from + n
	}
	label := func(list []avm.Ins, name string) int {
		return slices.IndexFunc(list, func(in avm.Ins) bool { return in.Label == name })
	}
	marks := func(list []avm.Ins, ops ...string) (out []int) {
		for i, in := range list {
			if in.Fail != nil && slices.Contains(ops, in.Op) {
				out = append(out, i)
			}
		}
		return out
	}
	split := label(code, "err_") >= 0
	if at := marks(code, "bz", "bnz"); !split || len(at) < 6 {
		t.Fatalf("shared prefix %t, %d marked jumps", split, len(at))
	}
	push := avm.Ins{Op: "pushbytes", Imm: []string{text("Zz")}}
	for _, tc := range []struct {
		name   string
		change func(list []avm.Ins) []avm.Ins
	}{
		{"nothing", func(l []avm.Ins) []avm.Ins { return l }},
		{"a wrong code", func(l []avm.Ins) []avm.Ins { l[label(l, "err_Aa")+1].Imm = []string{text("Ab")}; return l }},
		{"a wrong prefix", func(l []avm.Ins) []avm.Ins { l[label(l, "err_")+1].Imm = []string{text("ERR")}; return l }},
		{"no prefix", func(l []avm.Ins) []avm.Ins {
			i := find(l, "callsub", label(l, "err_Aa"))
			return slices.Delete(l, i, i+1)
		}},
		{"the code in front of the prefix", func(l []avm.Ins) []avm.Ins {
			i := find(l, "swap", label(l, "err_"))
			return slices.Delete(l, i, i+1)
		}},
		{"no log", func(l []avm.Ins) []avm.Ins { l[find(l, "log", label(l, "err_Aa"))].Op = "pop"; return l }},
		{"no log and no code", func(l []avm.Ins) []avm.Ins {
			i := label(l, "err_Aa")
			return slices.Delete(l, i+1, find(l, "err", i))
		}},
		{"no failure", func(l []avm.Ins) []avm.Ins {
			i := find(l, "err", label(l, "err_Aa"))
			return slices.Replace(l, i, i+1, avm.Ins{Op: "intc_1"}, avm.Ins{Op: "return"})
		}},
		{"the log of another block", func(l []avm.Ins) []avm.Ins {
			i := find(l, "err", label(l, "err_Aa"))
			return slices.Delete(l, i, i+1)
		}},
		{"two logs", func(l []avm.Ins) []avm.Ins {
			return slices.Insert(l, label(l, "err_Aa")+1, push, avm.Ins{Op: "log"})
		}},
		{"a value under the code", func(l []avm.Ins) []avm.Ins { return slices.Insert(l, label(l, "err_Aa")+1, push) }},
		{"a store in front of the log", func(l []avm.Ins) []avm.Ins {
			return slices.Insert(l, label(l, "err_Aa")+1, push, avm.Ins{Op: "store", Imm: []string{"0"}})
		}},
		{"the jump leads to the other error", func(l []avm.Ins) []avm.Ins {
			i := marks(l, "bz", "bnz")[0]
			l[i].Imm = []string{map[bool]string{true: "err_Bb", false: "err_Aa"}[l[i].Imm[0] == "err_Aa"]}
			return l
		}},
		{"a swapped condition", func(l []avm.Ins) []avm.Ins {
			i := marks(l, "bz", "bnz")[0]
			l[i].Op = map[string]string{"bz": "bnz", "bnz": "bz"}[l[i].Op]
			return l
		}},
		{"the log on the wrong way", func(l []avm.Ins) []avm.Ins {
			i := marks(l, "bz")[0]
			to := l[i]
			l[i] = avm.Ins{Op: "bz", Imm: []string{"on"}}
			to.Op = "b"
			return slices.Insert(l, i+1, to, avm.Ins{Label: "on"})
		}},
		{"no jump", func(l []avm.Ins) []avm.Ins {
			i := marks(l, "bz", "bnz")[0]
			l[i] = avm.Ins{Op: "pop"}
			return l
		}},
		{"always the jump", func(l []avm.Ins) []avm.Ins {
			i := marks(l, "bz", "bnz")[0]
			l[i].Op = "b"
			return l
		}},
		{"another place", func(l []avm.Ins) []avm.Ins {
			f := &l[marks(l, "bz", "bnz")[0]].Fail
			c := **f
			c.Span.Start++
			*f = &c
			return l
		}},
		{"another text", func(l []avm.Ins) []avm.Ins {
			f := &l[marks(l, "bz", "bnz")[0]].Fail
			c := **f
			c.Message += "?"
			*f = &c
			return l
		}},
		{"no mark", func(l []avm.Ins) []avm.Ins { l[marks(l, "bz", "bnz")[0]].Fail = nil; return l }},
		{"a mark at a block without a failure", func(l []avm.Ins) []avm.Ins {
			i := slices.IndexFunc(l, func(in avm.Ins) bool { return in.Op == "bz" && in.Fail == nil })
			l[i].Fail = &avm.Fail{Message: "text a"}
			return l
		}},
		{"a mark at a log of the source", func(l []avm.Ins) []avm.Ins {
			i := slices.IndexFunc(l, func(in avm.Ins) bool { return in.Op == "pushbytes" && in.Imm[0] == text("plain") })
			f := &avm.Fail{Span: l[i].Span, Log: "plain"}
			l[i].Fail, l[i+1].Span, l[i+2].Span = f, f.Span, f.Span
			return l
		}},
		{"another text at the err", func(l []avm.Ins) []avm.Ins { l[find(l, "err", label(l, "err_Aa"))].Message = "text b"; return l }},
		{"no text at the log", func(l []avm.Ins) []avm.Ins { l[find(l, "log", label(l, "err_Aa"))].Message = ""; return l }},
		{"a place too few", func(l []avm.Ins) []avm.Ins {
			in := &l[find(l, "err", label(l, "err_Aa"))]
			in.Places = in.Places[:1]
			return l
		}},
	} {
		list := slices.Clone(code)
		for i := range list {
			list[i].Imm = slices.Clone(list[i].Imm)
		}
		if err := Check(entry, tc.change(list), fixed); (err == nil) != (tc.name == "nothing") {
			t.Errorf("%s: %v", tc.name, err)
		} else if err != nil && strings.Contains(err.Error(), "unknown") {
			t.Errorf("%s fails for another reason: %v", tc.name, err)
		} else {
			t.Logf("%s: %v", tc.name, err)
		}
	}
	// The log of the block is not what a client looks for, but where it comes
	// from is. A jump that swaps its mark with another one is noticed as well.
	jumps := marks(code, "b", "bz", "bnz")
	total := 0
	for i, a := range jumps {
		for _, b := range jumps[i+1:] {
			list := slices.Clone(code)
			if *list[a].Fail == *list[b].Fail {
				continue
			}
			list[a].Fail, list[b].Fail = list[b].Fail, list[a].Fail
			if total++; Check(entry, list, fixed) == nil {
				t.Errorf("the marks of %d and %d can be swapped", a, b)
			}
		}
	}
	if total < 15 {
		t.Error("only", total, "pairs")
	}
}
