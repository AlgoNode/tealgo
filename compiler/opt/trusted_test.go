package opt

import (
	"testing"

	"github.com/AlgoNode/tealgo/compiler/ir"
)

// An operation that takes a value whose kind nobody checked can fail, so it
// stays without a use, also if the value went through other operations, a
// variable or the parameter of a block.
func TestTrustedStays(t *testing.T) {
	for name, way := range map[string]func(b *ir.Builder, v *ir.Value) *ir.Value{
		"direct": func(b *ir.Builder, v *ir.Value) *ir.Value { return v },
		"view":   func(b *ir.Builder, v *ir.Value) *ir.Value { return b.Op(ir.OpView, ir.Bytes, v) },
		"select": func(b *ir.Builder, v *ir.Value) *ir.Value {
			return b.Op("select", ir.Bytes, b.Text(ir.Bytes, "a"), v, b.Word(ir.Bool, 1))
		},
		"variable": func(b *ir.Builder, v *ir.Value) *ir.Value {
			l := b.NewLocal("x", ir.Bytes)
			b.Set(l, v)
			return b.Get(l)
		},
		"parameter": func(b *ir.Builder, v *ir.Value) *ir.Value {
			next, x := b.Join(ir.Bytes)
			b.Leave(ir.Jump, []*ir.Value{v}, next)
			b.Start(next)
			return x
		},
	} {
		for _, open := range []bool{true, false} {
			b := ir.NewBuilder(&ir.Func{Name: "approval", Entry: true, Results: []ir.Type{ir.Bool}})
			v := b.Add(&ir.Instr{Op: "app_global_get_ex", Args: []*ir.Value{b.Word(ir.Uint, 0), b.Text(ir.Bytes, "k")}}, ir.Cell, ir.Bool)[0]
			if open {
				v = b.Op(ir.OpTrust, ir.Bytes, v)
			} else {
				v = b.Text(ir.Bytes, "b")
			}
			b.Op("len", ir.Uint, way(b, v))
			b.Leave(ir.Finish, []*ir.Value{b.Word(ir.Bool, 1)})
			dropUnused(b.Fn)
			kept := false
			for _, block := range b.Fn.Blocks {
				for _, in := range block.Code {
					kept = kept || in.Op == "len"
				}
			}
			if kept != open {
				t.Errorf("%s: kept is %t for a value with an open kind %t", name, kept, open)
			}
		}
	}
}
