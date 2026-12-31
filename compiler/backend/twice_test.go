package backend

import (
	"testing"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// An operation with two results is no comparison, so its operands do not serve
// a select behind it. One with one result does.
func TestTwice(t *testing.T) {
	for op, results := range map[string][]ir.Type{"<": {ir.Bool}, "addw": {ir.Uint, ir.Uint}, "mulw": {ir.Uint, ir.Uint}} {
		f := &ir.Func{Name: "approval", Entry: true}
		b := ir.NewBuilder(f)
		x, y := b.Imm("txn", ir.Uint, []string{"Fee"}), b.Imm("txn", ir.Uint, []string{"Amount"})
		test := b.Add(&ir.Instr{Op: op, Args: []*ir.Value{x, y}}, results...)
		pick := b.Op("select", ir.Uint, x, y, test[0])
		args := []*ir.Value{pick}
		if len(test) == 2 {
			args = []*ir.Value{b.Op("+", ir.Uint, pick, test[1])}
		}
		b.Leave(ir.Finish, []*ir.Value{b.Op("==", ir.Bool, args[0], x)})
		code, err := Program(f)
		if err != nil {
			t.Fatal(op, err)
		}
		both := false
		for i, in := range code {
			both = both || in.Op == "dup2" && code[i+1].Op == op && code[i+2].Op == "select"
		}
		if both != (len(results) == 1) {
			t.Errorf("%s: operands doubled for select: %v\n%v", op, both, code)
		}
	}
}
