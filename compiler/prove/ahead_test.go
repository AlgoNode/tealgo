package prove

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// The code can test a condition with one assert if a way of the source does
// nothing but fail. Calls and values that nobody uses can stand in front of the
// failure. Whatever else happens there has to stay in the code.
func TestLooksAhead(t *testing.T) {
	here := avm.Span{Start: 5, End: 9}
	fn := func(name string, do func(b *ir.Builder)) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: name})
		do(b)
		return b.Fn
	}
	trap := func(b *ir.Builder) {
		at := b.Cur
		b.Leave(ir.Trap, nil)
		at.Span, at.Text = here, "no"
	}
	fail := fn("fail", trap)
	fee := func(b *ir.Builder) *ir.Value { return b.Imm("txn", ir.Uint, []string{"Fee"}) }
	// If the fee is not zero, bad runs and nothing follows. Else a log does.
	source := func(bad func(b *ir.Builder)) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		yes, no := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{fee(b)}, yes, no)
		b.Start(yes)
		bad(b)
		b.Start(no)
		b.Do("log", b.Text(ir.Bytes, "c"))
		b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		if err := ir.Verify(b.Fn); err != nil {
			t.Fatal(err)
		}
		return b.Fn
	}
	calls := func(f *ir.Func) *ir.Func {
		return source(func(b *ir.Builder) {
			b.Do(ir.OpCall).Callee = f
			b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		})
	}
	// Two tests with a call that fails, and a log between them.
	twice := func(second func(b *ir.Builder) *ir.Value, log string) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		for i, value := range []func(b *ir.Builder) *ir.Value{fee, second} {
			if i == 1 && log != "" {
				b.Do("log", b.Text(ir.Bytes, log))
			}
			yes, no := &ir.Block{}, &ir.Block{}
			b.Leave(ir.Branch, []*ir.Value{value(b)}, yes, no)
			b.Start(yes)
			b.Do(ir.OpCall).Callee = fail
			b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
			b.Start(no)
		}
		b.Do("log", b.Text(ir.Bytes, "c"))
		b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		if err := ir.Verify(b.Fn); err != nil {
			t.Fatal(err)
		}
		return b.Fn
	}
	push := func(n string) avm.Ins { return avm.Ins{Op: "pushint", Imm: []string{n}} }
	load := avm.Ins{Op: "txn", Imm: []string{"Fee"}}
	test := avm.Ins{Op: "assert", Span: here, Message: "no"}
	moved, renamed := test, test
	moved.Span.End++
	renamed.Message = "yes"
	rest := []avm.Ins{{Op: "pushbytes", Imm: []string{"0x63"}}, {Op: "log"}, push("1"), {Op: "return"}}
	code := func(parts ...avm.Ins) []avm.Ins { return append(parts, rest...) }
	good := code(load, avm.Ins{Op: "!"}, test)
	dead := func(do func(b *ir.Builder)) *ir.Func {
		return source(func(b *ir.Builder) { do(b); trap(b) })
	}
	branched := func(b *ir.Builder, on *ir.Value) { // fails for a value that is not zero, else returns
		yes, no := &ir.Block{}, &ir.Block{}
		b.Leave(ir.Branch, []*ir.Value{on}, yes, no)
		b.Start(yes)
		trap(b)
		b.Start(no)
		b.Leave(ir.Return, nil)
	}
	for _, c := range []struct {
		name string
		fn   *ir.Func
		code []avm.Ins
		why  string // the program is refused with this
	}{
		{"a call that fails", calls(fail), good, ""},
		{"a call of a call", calls(fn("outer", func(b *ir.Builder) {
			b.Do(ir.OpCall).Callee = fail
			b.Leave(ir.Return, nil)
		})), good, ""},
		{"a pure operation", dead(func(b *ir.Builder) { b.Op("!", ir.Bool, fee(b)) }), good, ""},
		{"a test with one answer", calls(fn("sure", func(b *ir.Builder) { branched(b, b.Word(ir.Bool, 1)) })), good, ""},
		{"a match with one answer", calls(fn("sure", func(b *ir.Builder) {
			yes, no := &ir.Block{}, &ir.Block{}
			b.Cur.Cases = []ir.Const{{Type: ir.Bytes, Data: "a"}}
			b.Leave(ir.Match, []*ir.Value{b.Text(ir.Bytes, "a")}, yes, no)
			b.Start(yes)
			trap(b)
			b.Start(no)
			b.Leave(ir.Return, nil)
		})), good, ""},

		{"a test that an earlier one decides", twice(fee, ""), good, ""},

		{"a second test of another value", twice(func(b *ir.Builder) *ir.Value { return b.Imm("txn", ir.Uint, []string{"FirstValid"}) }, ""), good, "source needs branch"},
		{"a second test of the opposite", twice(func(b *ir.Builder) *ir.Value { return b.Op("!", ir.Bool, fee(b)) }, ""), good, "source needs err"},
		{"an assertion that an earlier one refutes", twice(func(b *ir.Builder) *ir.Value { return b.Op("!", ir.Bool, fee(b)) }, ""), code(load, avm.Ins{Op: "!"}, test, load, test), ""},
		{"the first assertion again for one that is refuted", twice(func(b *ir.Builder) *ir.Value { return b.Op("!", ir.Bool, fee(b)) }, ""), code(load, avm.Ins{Op: "!"}, test, load, avm.Ins{Op: "!"}, test), "source needs err"},
		{"an assertion that fails without a reason", twice(fee, ""), code(load, avm.Ins{Op: "!"}, test, load, test), "source needs op log"},
		{"the second test instead of the first", twice(fee, "x"), code(avm.Ins{Op: "pushbytes", Imm: []string{"0x78"}}, avm.Ins{Op: "log"}, load, avm.Ins{Op: "!"}, test), "source needs"},
		{"the first test without the log behind it", twice(fee, "x"), good, "source needs op log"},
		{"the opposite test", calls(fail), code(load, test), "source needs"},
		{"another test", calls(fail), code(avm.Ins{Op: "txn", Imm: []string{"FirstValid"}}, avm.Ins{Op: "!"}, test), "source needs"},
		{"no test", calls(fail), code(), "source needs branch"},
		{"another place", calls(fail), code(load, avm.Ins{Op: "!"}, moved), "source needs"},
		{"another text", calls(fail), code(load, avm.Ins{Op: "!"}, renamed), "source needs"},
		{"a call that returns", calls(fn("fine", func(b *ir.Builder) { b.Leave(ir.Return, nil) })), good, "source needs branch"},
		{"a call that rejects", calls(fn("reject", func(b *ir.Builder) { b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 0)}) })), good, "source needs branch"},
		{"a log before the failure", dead(func(b *ir.Builder) { b.Do("log", b.Text(ir.Bytes, "x")) }), good, "source needs branch"},
		{"a log in the call", calls(fn("logs", func(b *ir.Builder) { b.Do("log", b.Text(ir.Bytes, "x")); trap(b) })), good, "source needs branch"},
		{"a write before the failure", dead(func(b *ir.Builder) { b.Do("app_global_put", b.Text(ir.Bytes, "x"), b.Word(ir.Uint, 1)) }), good, "source needs branch"},
		{"another failure first", dead(func(b *ir.Builder) { b.Op("/", ir.Uint, b.Word(ir.Uint, 1), fee(b)) }), good, "source needs branch"},
		{"a test that can go both ways", calls(fn("maybe", func(b *ir.Builder) { branched(b, b.Imm("txn", ir.Uint, []string{"FirstValid"})) })), good, "source needs branch"},
		{"a test with the other answer", calls(fn("never", func(b *ir.Builder) { branched(b, b.Word(ir.Bool, 0)) })), good, "source needs branch"},
		{"a match with the other answer", calls(fn("never", func(b *ir.Builder) {
			yes, no := &ir.Block{}, &ir.Block{}
			b.Cur.Cases = []ir.Const{{Type: ir.Bytes, Data: "a"}}
			b.Leave(ir.Match, []*ir.Value{b.Text(ir.Bytes, "b")}, yes, no)
			b.Start(yes)
			trap(b)
			b.Start(no)
			b.Leave(ir.Return, nil)
		})), good, "source needs branch"},
		{"a loop without an end", source(func(b *ir.Builder) {
			loop := &ir.Block{}
			b.Leave(ir.Jump, nil, loop)
			b.Start(loop)
			b.Leave(ir.Jump, nil, loop)
		}), good, "source needs branch"},
	} {
		if err := Check(c.fn, c.code, nil); (err == nil) != (c.why == "") || err != nil && !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.why)
		}
	}
}

// If the subject of a match is a constant of bytes, both sides know the way. The
// code has to take that of the source.
func TestKnownBytes(t *testing.T) {
	source := func(subject string) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		first, second, rest := &ir.Block{}, &ir.Block{}, &ir.Block{}
		b.Cur.Cases = []ir.Const{{Type: ir.Bytes, Data: "a"}, {Type: ir.Bytes, Data: "b"}}
		b.Leave(ir.Match, []*ir.Value{b.Text(ir.Bytes, subject)}, first, second, rest)
		for i, x := range []*ir.Block{first, second, rest} {
			b.Start(x)
			b.Do("log", b.Text(ir.Bytes, string(rune('1'+i))))
			b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		}
		if err := ir.Verify(b.Fn); err != nil {
			t.Fatal(err)
		}
		return b.Fn
	}
	const (
		one   = "pushbytes 0x31; log; pushint 1; return"
		two   = "pushbytes 0x32; log; pushint 1; return"
		three = "pushbytes 0x33; log; pushint 1; return"
		arms  = "; " + three + "; A:; " + one + "; B:; " + two
		match = "pushbytess 0x61 0x62; pushbytes 0x61; match A B" + arms
		equal = "pushbytes 0x61; pushbytes 0x61; ==; bnz A; pushbytes 0x62; pushbytes 0x61; ==; bnz B" + arms
	)
	for _, c := range []struct {
		name, subject, code string
		ok                  bool
	}{
		{"the first", "a", one, true},
		{"the first as a match", "a", match, true},
		{"the first as comparisons", "a", equal, true},
		{"the second", "b", two, true},
		{"the second as a match", "b", strings.Replace(match, "pushbytes 0x61;", "pushbytes 0x62;", 1), true},
		{"none", "c", three, true},
		{"none as a match", "c", strings.Replace(match, "pushbytes 0x61;", "pushbytes 0x63;", 1), true},
		{"none, empty", "", three, true},
		{"none, one byte more", "a\x00", three, true},
		{"the second for the first", "a", two, false},
		{"none for the first", "a", three, false},
		{"the first for the second", "b", one, false},
		{"the first for none", "c", one, false},
		{"the first for one byte more", "a\x00", one, false},
		{"the first for empty", "", one, false},
		{"a match on another subject", "b", match, false},
		{"a match with its targets turned around", "a", strings.Replace(match, "match A B", "match B A", 1), false},
		{"comparisons turned around", "a", strings.Replace(equal, "bnz A", "bz A", 1), false},
		{"comparisons with !=", "a", strings.Replace(equal, "==", "!=", 1), false},
		{"comparison with another value", "a", strings.Replace(equal, "pushbytes 0x61", "pushbytes 0x63", 1), false},
	} {
		if err := Check(source(c.subject), assembled(c.code), nil); (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}
