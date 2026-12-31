package prove

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// An assert of a constant zero is the failure of an err. It has to stand at the
// same place of the source with the same text, and nothing else may come first.
func TestAssertZeroFails(t *testing.T) {
	here := avm.Span{Start: 5, End: 9}
	source := func(do func(b *ir.Builder)) *ir.Func {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		do(b)
		if err := ir.Verify(b.Fn); err != nil {
			t.Fatal(err)
		}
		return b.Fn
	}
	trap := source(func(b *ir.Builder) {
		at := b.Cur
		b.Leave(ir.Trap, nil)
		at.Span, at.Text = here, "no"
	})
	assert := func(n uint64) *ir.Func {
		return source(func(b *ir.Builder) {
			in := b.Do("assert", b.Word(ir.Bool, n))
			in.Span, in.Message = here, "no"
			b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		})
	}
	push := func(n string) avm.Ins { return avm.Ins{Op: "pushint", Imm: []string{n}} }
	fails := avm.Ins{Op: "err", Span: here, Message: "no"}
	test := avm.Ins{Op: "assert", Span: here, Message: "no"}
	leave := []avm.Ins{push("1"), {Op: "return"}}
	logs := []avm.Ins{{Op: "pushbytes", Imm: []string{"0x00"}}, {Op: "log"}}
	moved, renamed := test, test
	moved.Span.End++
	renamed.Message = "yes"
	with := func(parts ...[]avm.Ins) (code []avm.Ins) {
		for _, p := range parts {
			code = append(code, p...)
		}
		return code
	}
	zero := []avm.Ins{push("0"), test}
	for _, c := range []struct {
		name string
		fn   *ir.Func
		code []avm.Ins
		why  string // the program is refused with this
	}{
		{"trap as err", trap, []avm.Ins{fails}, ""},
		{"trap as assert of zero", trap, with(zero, leave), ""},
		{"assert of zero as itself", assert(0), with(zero, leave), ""},
		{"assert of zero as err", assert(0), []avm.Ins{fails}, ""},
		{"assert of one as nothing", assert(1), leave, ""},
		{"another place", trap, with([]avm.Ins{push("0"), moved}, leave), "code does err @5:10 no"},
		{"another text", trap, with([]avm.Ins{push("0"), renamed}, leave), "code does err @5:9 yes"},
		{"assert of one for a trap", trap, with([]avm.Ins{push("1"), test}, leave), "source needs err @5:9 no, code does return"},
		{"assert of a value for a trap", trap, with([]avm.Ins{{Op: "txn", Imm: []string{"NumAppArgs"}}, test}, leave), "source needs err @5:9 no, code does assert"},
		{"a trap for a value", source(func(b *ir.Builder) {
			in := b.Do("assert", b.Imm("txn", ir.Uint, []string{"NumAppArgs"}))
			in.Span, in.Message = here, "no"
			b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		}), with(zero, leave), "source needs assert"},
		{"nothing for assert of zero", assert(0), leave, "source needs err @5:9 no, code does return"},
		{"nothing for a trap", trap, leave, "source needs err @5:9 no, code does return"},
		{"a failure for assert of one", assert(1), with(zero, leave), "source needs return"},
		{"a log before", trap, with(logs, zero, leave), "code does op log"},
	} {
		if err := Check(c.fn, c.code, nil); (err == nil) != (c.why == "") || err != nil && !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.why)
		}
	}
}
