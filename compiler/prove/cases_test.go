package prove

import (
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// The cases of a match can be tested one after another. Every value of the
// source has to go where the source sends it.
func TestComparedCases(t *testing.T) {
	b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
	first, second, rest := &ir.Block{}, &ir.Block{}, &ir.Block{}
	b.Leave(ir.Match, []*ir.Value{b.Imm("txn", ir.Uint, []string{"Fee"})}, first, first, second, rest)
	b.Fn.Blocks[0].Several = true
	for _, n := range []uint64{5, 0, 9} {
		b.Fn.Blocks[0].Cases = append(b.Fn.Blocks[0].Cases, ir.Const{Type: ir.Uint, Word: n})
	}
	for _, x := range []struct {
		block *ir.Block
		text  string
	}{{first, "a"}, {second, "b"}, {rest, "c"}} {
		b.Start(x.block)
		b.Do("log", b.Text(ir.Bytes, x.text))
		b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
	}
	if err := ir.Verify(b.Fn); err != nil {
		t.Fatal(err)
	}
	const (
		one   = "txn Fee; pushint 5; ==; bnz A; "
		two   = "txn Fee; bz A; " // a comparison with 0
		three = "txn Fee; pushint 9; ==; bnz B; "
		arms  = "pushbytes 0x63; log; pushint 1; return; A:; pushbytes 0x61; log; pushint 1; return; B:; pushbytes 0x62; log; pushint 1; return"
	)
	for _, c := range []struct{ name, code, why string }{
		{"all cases in order", one + two + three + arms, ""},
		{"another order", two + one + three + arms, "code does branch"},
		{"one, then a match", one + "pushints 0 9; txn Fee; match A B; " + arms, ""},
		{"a match, then one", "pushints 5 0; txn Fee; match A A; " + three + arms, ""},
		{"the other way round", "txn Fee; pushint 5; !=; bz A; " + two + three + arms, ""},
		{"a case is missing", one + three + arms, "code does branch"},
		{"the last case is missing", one + two + arms, "code does op log"},
		{"another target", one + two + strings.Replace(three, "B", "A", 1) + arms, "code does op log 0x61"},
		{"another target for 0", one + strings.Replace(two, "A", "B", 1) + three + arms, "code does op log 0x62"},
		{"another value", strings.Replace(one, "5", "6", 1) + two + three + arms, "code does branch"},
		{"one more value", "txn Fee; pushint 6; ==; bnz A; " + one + two + three + arms, "code does branch"},
		{"another value at the end", one + two + strings.Replace(three, "9", "8", 1) + arms, "code does branch"},
		{"another subject", strings.Replace(one, "Fee", "FirstValid", 1) + two + three + arms, "code does branch"},
		{"less than", strings.Replace(one, "==", "<", 1) + two + three + arms, "code does branch"},
		{"the opposite", strings.Replace(one, "bnz", "bz", 1) + two + three + arms, "code does"},
		{"wrong value in the match behind", one + "pushints 0 8; txn Fee; match A B; " + arms, "code does"},
		{"a failure for a case", one + "txn Fee; assert; " + three + arms, "code does assert"},
	} {
		if err := Check(b.Fn, assembled(c.code), nil); (err == nil) != (c.why == "") || err != nil && !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.why)
		}
	}
}

// A select has a kind if both of its values have it. If one can have any kind,
// the check of the result has to stay in the program.
func TestSelectedKind(t *testing.T) {
	const load = "pushint 7; pushbytes 0x6b; app_global_get; txn Fee; select; "
	for _, first := range []bool{true, false} {
		b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
		seven := b.Word(ir.Uint, 7)
		vs := []*ir.Value{seven, b.Op("app_global_get", ir.Cell, b.Text(ir.Bytes, "k"))}
		load := load
		if !first {
			vs[0], vs[1] = vs[1], vs[0]
			load = strings.Replace(load, "txn Fee", "swap; txn Fee", 1)
		}
		chosen := b.Op("select", ir.Cell, append(vs, b.Imm("txn", ir.Uint, []string{"Fee"}))...)
		b.Op(ir.OpCheck, ir.Uint, chosen)
		b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
		for _, c := range []struct {
			code string
			ok   bool
		}{{load + "itob; pop; pushint 1; return", true}, {load + "pop; pushint 1; return", false}, {load + "len; pop; pushint 1; return", false}} {
			if err := Check(b.Fn, assembled(c.code), nil); (err == nil) != c.ok {
				t.Errorf("%s: %v", c.code, err)
			}
		}
	}
}
