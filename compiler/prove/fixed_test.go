package prove

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

// calling returns an entry that calls f twice, with the transaction fee and
// one of the constants each.
func calling(t *testing.T, f *ir.Func, constants ...uint64) *ir.Func {
	t.Helper()
	b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
	for i, n := range constants {
		c := b.Word(ir.Uint, n)
		if i > 0 { // a constant of another type
			c = b.Op(ir.OpView, ir.Uint, b.Word(ir.Asset, n))
		}
		b.Add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: []*ir.Value{b.Imm("txn", ir.Uint, []string{"Fee"}), c}})
	}
	b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
	for _, f := range []*ir.Func{f, b.Fn} {
		if err := ir.Verify(f); err != nil {
			t.Fatal(err)
		}
	}
	return b.Fn
}

// library starts a function with the parameters n and c.
func library() (b *ir.Builder, n, c *ir.Local) {
	b = ir.NewBuilder(&ir.Func{Name: "f", Library: true})
	n, c = b.NewLocal("n", ir.Uint), b.NewLocal("c", ir.Uint)
	b.Fn.Params = []*ir.Local{n, c}
	return b, n, c
}

func show(b *ir.Builder, l *ir.Local) { b.Do("log", b.Op("itob", ir.Bytes, b.Get(l))) }

// The code can do without a parameter only if every call in the source gives
// the constant that the function has in its place.
func TestFixedParameter(t *testing.T) {
	b, n, c := library()
	show(b, n)
	show(b, c)
	b.Leave(ir.Return, nil)
	const (
		calls = "txn Fee; callsub f_f; txn Fee; callsub f_f; pushint 1; return; "
		body  = "f_f:; itob; log; pushint 5; itob; log; retsub"
	)
	five := ir.Const{Type: ir.Uint, Word: 5}
	for _, x := range []struct {
		name         string
		first, other uint64
		at           int
		fixed        ir.Const
		code, why    string
	}{
		{"the same constant", 5, 5, 1, five, calls + body, ""},
		{"another constant in the second call", 5, 6, 1, five, calls + body, "gives 6 to parameter 1 of f, not 5"},
		{"another constant in the first call", 6, 5, 1, five, calls + body, "gives 6 to parameter 1 of f, not 5"},
		{"another constant in the claim", 5, 5, 1, ir.Const{Type: ir.Uint, Word: 6}, calls + body, "gives 5 to parameter 1 of f, not 6"},
		{"another constant in the function", 5, 5, 1, five, calls + strings.Replace(body, "5", "6", 1), "code does op log"},
		{"the other parameter", 5, 5, 0, five, calls + body, "to parameter 0 of f, not 5"},
		{"no such parameter", 5, 5, 2, five, calls + body, "source needs"},
		{"the parameter is still there", 5, 5, 1, five, strings.ReplaceAll(calls, "Fee;", "Fee; pushint 5;") + body, ""},
		{"no claim", 5, 5, -1, five, calls + body, "needs 2 stack entries"},
	} {
		fixed := ir.Fixed{b.Fn: {x.at: x.fixed}}
		if x.at < 0 {
			fixed = nil
		}
		why := x.why
		if strings.HasPrefix(x.name, "the parameter is still") {
			why = "source needs"
		}
		err := Check(calling(t, b.Fn, x.first, x.other), assembled(x.code), fixed)
		if (err == nil) != (why == "") || err != nil && !strings.Contains(err.Error(), why) {
			t.Errorf("%s: got %v, want %q", x.name, err, why)
		}
	}
}

// The front ends make no recursive library function. The passes are right for one
// all the same.
func TestDropsParameter(t *testing.T) {
	repeats := func(pass func(b *ir.Builder, n, c *ir.Local) []*ir.Value) *ir.Func {
		b, n, c := library()
		more, end := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{b.Get(n)}, more, end)
		b.Start(more)
		show(b, c)
		b.Add(&ir.Instr{Op: ir.OpCall, Callee: b.Fn, Args: pass(b, n, c)})
		b.Leave(ir.Jump, nil, end)
		b.Start(end)
		b.Leave(ir.Return, nil)
		return b.Fn
	}
	less := func(b *ir.Builder, n *ir.Local) *ir.Value { return b.Op("-", ir.Uint, b.Get(n), b.Word(ir.Uint, 1)) }
	loop := func() *ir.Func {
		b, n, c := library()
		end, head := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Jump, nil, head)
		b.Start(head)
		show(b, c)
		b.Set(c, b.Op("+", ir.Uint, b.Get(c), b.Word(ir.Uint, 1)))
		b.Set(n, less(b, n))
		b.Leave(ir.Branch, []*ir.Value{b.Get(n)}, head, end)
		b.Start(end)
		b.Leave(ir.Return, nil)
		return b.Fn
	}
	own := repeats(func(b *ir.Builder, n, c *ir.Local) []*ir.Value { return []*ir.Value{less(b, n), b.Get(c)} })
	own.Library = false
	for _, x := range []struct {
		name          string
		f             *ir.Func
		first, second uint64
		drops         bool
	}{
		{"a recursive call passes it on", repeats(func(b *ir.Builder, n, c *ir.Local) []*ir.Value { return []*ir.Value{less(b, n), b.Get(c)} }), 5, 5, true},
		{"a recursive call gives the constant", repeats(func(b *ir.Builder, n, c *ir.Local) []*ir.Value { return []*ir.Value{less(b, n), b.Word(ir.Uint, 5)} }), 5, 5, true},
		{"two constants", repeats(func(b *ir.Builder, n, c *ir.Local) []*ir.Value { return []*ir.Value{less(b, n), b.Get(c)} }), 5, 6, false},
		{"a recursive call gives another constant", repeats(func(b *ir.Builder, n, c *ir.Local) []*ir.Value { return []*ir.Value{less(b, n), b.Word(ir.Uint, 6)} }), 5, 5, false},
		{"a recursive call gives another parameter", repeats(func(b *ir.Builder, n, c *ir.Local) []*ir.Value { return []*ir.Value{less(b, n), b.Get(n)} }), 5, 5, false},
		{"a recursive call passes it on after a change", repeats(func(b *ir.Builder, n, c *ir.Local) []*ir.Value {
			b.Set(c, less(b, c))
			return []*ir.Value{less(b, n), b.Get(c)}
		}), 5, 5, false},
		{"no library function", own, 5, 5, false},
		{"assigned in a loop", loop(), 5, 5, true},
	} {
		entry := calling(t, x.f, x.first, x.second)
		code, of, fixed, err := opt.Program(entry, opt.Lookup{})
		if err == nil {
			err = Check(of, code, fixed)
		}
		if err != nil {
			t.Errorf("%s: %v", x.name, err)
			continue
		}
		if c, ok := fixed[x.f][1]; ok != x.drops || ok && c.Word != 5 || len(fixed[x.f]) > 1 {
			t.Errorf("%s: %v\n%s", x.name, fixed, avm.V14.Text(code))
		}
	}
}

// A block of constants costs every method a unit, also one that does not call the
// function. The parameter stays if the program has a block only without it. It
// also stays if the function gets dearer by more than each call gets cheaper,
// even though the program has fewer bytes.
func TestKeepsParameter(t *testing.T) {
	for _, x := range []struct {
		name  string
		uses  int  // of the parameter
		block bool // the program has constants that pay for a block
		first bool // the constant is the first operand, which needs an exchange
		drops bool
	}{
		{"one use", 1, false, false, true},
		{"two uses, still without a block", 2, false, false, true},
		{"three uses would pay for a block", 3, false, false, false},
		{"three uses and a block", 3, true, false, true},
		{"three uses, a block and an exchange", 3, true, true, false},
	} {
		b := ir.NewBuilder(&ir.Func{Name: "f", Library: true})
		c := b.NewLocal("c", ir.Bytes)
		b.Fn.Params = []*ir.Local{c}
		b.Do("log", b.Imm("txn", ir.Bytes, []string{"Note"}))
		for _, field := range []string{"Sender", "Receiver", "Lease", "TxID", "RekeyTo", "CloseRemainderTo"} { // too long to copy
			b.Do("log", b.Imm("txn", ir.Bytes, []string{field}))
		}
		v := b.Get(c)
		all := v
		for range x.uses - 1 {
			if x.first {
				all = b.Op("concat", ir.Bytes, v, all)
			} else {
				all = b.Op("concat", ir.Bytes, all, v)
			}
		}
		b.Do("log", all)
		b.Leave(ir.Return, nil)
		f := b.Fn
		b = ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		if x.block {
			for i := range 40 {
				b.Do("log", b.Text(ir.Bytes, string(rune('p'+i%4))+"-long"))
			}
		}
		calls, end := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{b.Imm("txn", ir.Uint, []string{"Fee"})}, calls, end)
		b.Start(calls)
		for range 2 {
			b.Add(&ir.Instr{Op: ir.OpCall, Callee: f, Args: []*ir.Value{b.Text(ir.Bytes, "a")}})
		}
		b.Leave(ir.Jump, nil, end)
		b.Start(end)
		b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		code, of, fixed, err := opt.Program(b.Fn, opt.Lookup{})
		if err == nil {
			err = Check(of, code, fixed)
		}
		if err != nil || len(fixed[f]) > 0 != x.drops {
			t.Errorf("%s: %v %v\n%s", x.name, err, fixed[f], avm.V14.Text(code))
		}
	}
}
