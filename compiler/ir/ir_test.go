package ir

import "testing"

// Functions that call each other share a number, and all others have none.
func TestCycles(t *testing.T) {
	calls := map[string]string{"main": "abd", "a": "b", "b": "ce", "c": "a", "d": "d", "e": "", "f": "a"}
	all := map[string]*Func{}
	for name := range calls {
		all[name] = &Func{Name: name, Blocks: []*Block{{}}}
	}
	for name, to := range calls {
		for _, r := range to {
			b := all[name].Blocks[0]
			b.Code = append(b.Code, &Instr{Op: OpCall, Callee: all[string(r)]})
		}
	}
	got := Cycles(all["main"])
	a, d := got[all["a"]], got[all["d"]]
	if a == 0 || d == 0 || a == d || got[all["b"]] != a || got[all["c"]] != a {
		t.Errorf("a %d, b %d, c %d, d %d", a, got[all["b"]], got[all["c"]], d)
	}
	if len(got) != 4 {
		t.Errorf("%d functions in cycles, want 4", len(got))
	}
}
