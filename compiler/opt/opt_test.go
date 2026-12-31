package opt

import (
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Copies keep the bound of a loop. An empty head that is skipped takes the
// bound of the block behind it away, because two loops may start there. So does
// a chain of empty heads, whatever the last one knew about its own turns.
func TestTurns(t *testing.T) {
	flag := &ir.Value{Type: ir.Bool}
	loop := avm.Span{Start: 7, End: 10}
	for heads := 1; heads <= 3; heads++ {
		inner := &ir.Block{Exit: ir.Branch, Turns: 5, Falls: true, Counts: 1, Args: []*ir.Value{flag}}
		inner.Code = []*ir.Instr{{Op: "global", Imm: []string{"Round"}, Res: []*ir.Value{flag}}}
		blocks, next := []*ir.Block{inner}, inner
		for range heads {
			next = &ir.Block{Exit: ir.Jump, To: []*ir.Block{next}, Turns: 3}
			blocks = append([]*ir.Block{next}, blocks...)
		}
		next.Loop = loop
		inner.To = []*ir.Block{inner, next}
		f := &ir.Func{Blocks: append([]*ir.Block{{Exit: ir.Jump, To: []*ir.Block{next}}}, blocks...)}
		f.Blocks = duplicate(f.Blocks, 0)
		if f.Blocks[1].Turns != 3 || f.Blocks[heads+1].Turns != 5 {
			t.Fatal("a copy lost the bound of its loop")
		}
		joinBlocks(f)
		arrange(f) // drops the skipped heads
		for _, b := range f.Blocks {
			if len(b.Code) > 0 && (b.Turns != avm.Unbounded || b.Counts != 0 || b.Falls || b.Loop != loop) {
				t.Fatalf("%d heads: a loop at %v has bound %d after a join", heads, b.Loop, b.Turns)
			}
		}
	}
}

// A test that is certain is gone, so the next one is not that of the loop.
func TestCertainTurns(t *testing.T) {
	for _, exit := range []ir.Exit{ir.Branch, ir.Match} {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		head := b.Fn.Blocks[0]
		head.Turns, head.Counts, head.Falls = avm.Unbounded, 1, true
		head.Exit, head.Args, head.To = exit, []*ir.Value{b.Word(ir.Bool, 1)}, []*ir.Block{{Exit: ir.Trap}, {Exit: ir.Trap}}
		if exit == ir.Match {
			head.Cases = []ir.Const{{Type: ir.Bool, Word: 1}}
		}
		if reduce(b.Fn, false); head.Exit != ir.Jump || head.Counts != 0 || head.Falls {
			t.Errorf("%+v", head)
		}
	}
}

// A block that moved into the one before it is gone. A later pass that still
// saw it would take its values for others with the same number.
func TestJoinBlocks(t *testing.T) {
	last := &ir.Block{Exit: ir.Trap}
	middle := &ir.Block{Exit: ir.Jump, To: []*ir.Block{last}}
	middle.Code = []*ir.Instr{{Op: "global", Imm: []string{"Round"}, Res: []*ir.Value{{Type: ir.Uint}}}}
	first := &ir.Block{Exit: ir.Jump, To: []*ir.Block{middle}}
	f := &ir.Func{Blocks: []*ir.Block{first, middle, last}}
	if !joinBlocks(f) || len(f.Blocks) != 1 || f.Blocks[0] != first || first.Exit != ir.Trap {
		t.Fatal(f)
	}
}

// A choice between two numbers whose kind is open stays. As a constant it would
// have no kind that the rest of the program expects.
func TestFoldKeepsOpenKinds(t *testing.T) {
	for _, kind := range []ir.Type{ir.Cell, ir.Uint} {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		b.Do("log", b.Text(ir.Bytes, "a"))
		in := &ir.Instr{Op: "select", Args: []*ir.Value{b.Word(ir.Uint, 3), b.Word(ir.Uint, 4), b.Word(ir.Bool, 1)}}
		v := b.Add(in, kind)[0]
		b.Do("assert", b.Op("==", ir.Bool, v, v))
		b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		reduce(b.Fn, false)
		if folded := in.Op == ir.OpConst; folded != (kind == ir.Uint) {
			t.Errorf("%s: %s", kind, in.Op)
		}
	}
}
