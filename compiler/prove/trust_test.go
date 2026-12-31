package prove

import (
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/backend"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// A front end can leave the kind of a stored value open. The comparison of two
// such values can then fail, so the proof has to see it on both sides.
func TestOpenKinds(t *testing.T) {
	entry := func(op, first string, drop bool) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		load := func(key string) *ir.Value {
			r := b.Add(&ir.Instr{Op: "app_global_get_ex", Args: []*ir.Value{b.Word(ir.Uint, 0), b.Text(ir.Bytes, key)}}, ir.Cell, ir.Bool)
			b.Do("assert", r[1])
			return b.Op(ir.OpTrust, ir.Bytes, r[0])
		}
		x, y := load(first), load("b")
		same := b.Word(ir.Bool, 1)
		if !drop {
			same = b.Op(op, ir.Bool, x, y)
		}
		b.Leave(ir.Finish, []*ir.Value{same})
		if err := ir.Verify(b.Fn); err != nil {
			t.Fatal(err)
		}
		return b.Fn
	}
	code := func(f *ir.Func) []avm.Ins {
		code, err := backend.Program(f)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	source := entry("==", "a", false)
	if err := Check(source, code(source), nil); err != nil {
		t.Error(err)
	}
	for name, other := range map[string]*ir.Func{
		"operator": entry("!=", "a", false), "key": entry("==", "c", false), "missing": entry("==", "a", true),
	} {
		if Check(source, code(other), nil) == nil {
			t.Error("the proof accepts another", name)
		}
		if Check(other, code(source), nil) == nil {
			t.Error("the proof accepts the source of another", name)
		}
	}
}

// A value of a kind that cannot fit fails where the program uses it. The state
// of an application has such values, and Algorand Python makes them for a part
// of a tuple that does not exist.
func TestWrongKinds(t *testing.T) {
	entry := func(use string, early bool) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		r := b.Add(&ir.Instr{Op: "app_global_get_ex", Args: []*ir.Value{b.Word(ir.Uint, 0), b.Text(ir.Bytes, "a")}}, ir.Cell, ir.Bool)
		kept := b.Op(ir.OpTrust, ir.Bytes, r[0]) // used in the next block, so it has a slot
		wrong := b.Op("select", ir.Cell, b.Word(ir.Uint, 3), b.Word(ir.Uint, 4), r[1])
		text := b.Op(ir.OpTrust, ir.Bytes, wrong)
		if early {
			b.Do("log", b.Text(ir.Bytes, "early"))
		}
		if use != "" {
			b.Do("log", b.Op(use, ir.Bytes, text, b.Text(ir.Bytes, "x")))
		}
		yes, no := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{r[1]}, yes, no)
		b.Start(yes)
		b.Do("log", b.Op("concat", ir.Bytes, kept, kept))
		b.Leave(ir.Jump, nil, no)
		b.Start(no)
		b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		if err := ir.Verify(b.Fn); err != nil {
			t.Fatal(err)
		}
		return b.Fn
	}
	code := func(f *ir.Func) []avm.Ins {
		code, err := backend.Program(f)
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	source := entry("concat", false)
	if err := Check(source, code(source), nil); err != nil {
		t.Error(err)
	}
	for name, other := range map[string]*ir.Func{"without the failure": entry("", false), "with a log before it": entry("concat", true)} {
		if Check(source, code(other), nil) == nil {
			t.Error("the proof accepts a program", name)
		}
		if Check(other, code(source), nil) == nil {
			t.Error("the proof accepts the source of a program", name)
		}
	}
}

// The code may take the operands of an operation in the other order, so both
// sides must learn their kinds in one order.
func TestOrderOfKinds(t *testing.T) {
	entry := func(turned bool) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		load := func(key string) *ir.Value {
			return b.Op(ir.OpTrust, ir.Uint, b.Add(&ir.Instr{Op: "app_global_get_ex", Args: []*ir.Value{b.Word(ir.Uint, 0), b.Text(ir.Bytes, key)}}, ir.Cell, ir.Bool)[0])
		}
		x, y := load("a"), load("b")
		if turned {
			x, y = y, x
		}
		b.Leave(ir.Finish, []*ir.Value{b.Op("==", ir.Bool, b.Op("+", ir.Uint, x, y), b.Word(ir.Uint, 5))})
		return b.Fn
	}
	for _, turned := range []bool{true, false} {
		code, err := backend.Program(entry(turned))
		if err != nil {
			t.Fatal(err)
		}
		for _, source := range []bool{true, false} {
			if err := Check(entry(source), code, nil); err != nil {
				t.Error(turned, source, err)
			}
		}
	}
}
