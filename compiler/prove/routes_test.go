package prove

import (
	"fmt"
	"slices"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/ir"
	"github.com/AlgoNode/tealgo/compiler/opt"
)

// Every change of one number, field, selector or jump of a dispatcher sends
// some call elsewhere, and each must be noticed.
func TestRoutesCatchChanges(t *testing.T) {
	total := 0
	for _, name := range []string{"events", "values", "context", "headeronly", "../../compiler/prove/testdata/routes",
		"../../compiler/prove/testdata/routes miss=reject action=reject"} {
		entry := approval(t, name)
		_, form, _, err := opt.Program(entry, opt.Lookup{})
		if err != nil || form == entry {
			t.Fatal(name, "keeps its checks:", err)
		}
		if err := Routes(entry, form); err != nil {
			t.Fatal(name, err)
		}
		caught := func(what string, change func() (undo func())) {
			undo := change()
			total++
			if Routes(entry, form) == nil {
				t.Errorf("%s: %s goes unnoticed\n%s", name, what, form)
			}
			undo()
		}
		old := map[*ir.Block]bool{}
		for _, b := range entry.Blocks {
			old[b] = true
		}
		for _, b := range form.Blocks {
			if old[b] {
				continue
			}
			for i, to := range b.To {
				for _, other := range []*ir.Block{b.To[(i+1)%len(b.To)], entry.Router.Routes[0].Body} {
					if other != to {
						caught(fmt.Sprintf("way %d of b%d to b%d", i, b.ID, other.ID), func() func() {
							b.To[i] = other
							return func() { b.To[i] = to }
						})
					}
				}
			}
			for i, c := range b.Cases {
				if c.Data == "" {
					continue
				}
				for _, data := range []string{c.Data[:len(c.Data)-1] + string(c.Data[len(c.Data)-1]^1), c.Data + "\x00", c.Data[1:]} {
					caught(fmt.Sprintf("case %x of b%d", data, b.ID), func() func() {
						b.Cases[i].Data = data
						return func() { b.Cases[i].Data = c.Data }
					})
				}
			}
			for _, in := range b.Code {
				was := *in
				var bad []ir.Instr
				change := func(f func(*ir.Instr)) {
					x := was
					f(&x)
					bad = append(bad, x)
				}
				switch in.Op {
				case "txn":
					for _, field := range []string{"NumAppArgs", "OnCompletion", "ApplicationID"} {
						if field != in.Imm[0] {
							change(func(x *ir.Instr) { x.Imm = []string{field} })
						}
					}
				case ir.OpConst:
					change(func(x *ir.Instr) { x.Const.Word++ })
				case "assert":
					change(func(x *ir.Instr) { x.Span.Start++ })
					change(func(x *ir.Instr) { x.Message = "?" })
				case "extract":
					change(func(x *ir.Instr) { x.Imm = []string{"6", "1"} })
				case "concat":
					change(func(x *ir.Instr) { x.Args = []*ir.Value{x.Args[1], x.Args[0]} })
				}
				for _, x := range bad {
					caught(fmt.Sprintf("%s %v of b%d", x.Op, x.Imm, b.ID), func() func() {
						*in = x
						return func() { *in = was }
					})
				}
			}
		}
		if err := Routes(entry, form); err != nil {
			t.Fatal(name, "after the changes:", err)
		}
	}
	t.Log(total, "changes")
	if total < 250 {
		t.Fatal("too few changes:", total)
	}
}

// The dispatcher may ask whether the application ID is zero and nothing else,
// because the proof tries no other number. The same holds for what no list of
// values covers: a bit of the first argument, and values for a body.
func TestRoutesRefuseReads(t *testing.T) {
	for _, name := range []string{"headeronly", "context", "../../compiler/prove/testdata/routes"} {
		entry := approval(t, name)
		_, form, _, err := opt.Program(entry, opt.Lookup{})
		if err != nil || form == entry {
			t.Fatal(name, "keeps its checks:", err)
		}
		op := func(b *ir.Block, name string, args ...*ir.Value) *ir.Value {
			v := &ir.Value{Type: ir.Uint}
			b.Code = append(b.Code, &ir.Instr{Op: name, Args: args, Res: []*ir.Value{v}})
			return v
		}
		number := func(b *ir.Block, n uint64) *ir.Value {
			v := op(b, ir.OpConst)
			b.Code[len(b.Code)-1].Const = ir.Const{Type: ir.Uint, Word: n}
			return v
		}
		zero := func(b *ir.Block, id *ir.Value) *ir.Value { return op(b, "!", id) }
		branches, matches := 0, 0
		for _, b := range form.Blocks {
			if slices.Contains(entry.Blocks, b) || len(b.Code) == 0 || len(b.Args) != 1 {
				continue
			}
			in := b.Code[0]
			if b.Exit == ir.Branch && in.Op == "txn" && in.Imm[0] == "ApplicationID" && b.Args[0] == in.Res[0] {
				branches++
				id, code := in.Res[0], b.Code
				for _, tc := range []struct {
					what string
					good bool
					make func() *ir.Value
				}{
					{"not zero", true, func() *ir.Value { return zero(b, zero(b, id)) }},
					{"both", true, func() *ir.Value { return op(b, "&&", id, op(b, "||", id, number(b, 0))) }},
					{"chosen by it", true, func() *ir.Value { return op(b, "select", number(b, 0), number(b, 3), id) }},
					{"turned around", false, func() *ir.Value { return zero(b, id) }},
					{"lowest bit", false, func() *ir.Value { return op(b, "getbit", id, number(b, 0)) }},
					{"bit chosen by it", false, func() *ir.Value { return op(b, "getbit", number(b, 1<<63|2), id) }},
					{"odd", false, func() *ir.Value { return op(b, "&", id, number(b, 1)) }},
					{"no multiple of 6", false, func() *ir.Value { return op(b, "%", id, number(b, 6)) }},
					{"other than 5", false, func() *ir.Value { return op(b, "&&", id, op(b, "!=", id, number(b, 5))) }},
					{"other than 5, turned around", false, func() *ir.Value { return op(b, "&&", id, zero(b, op(b, "==", number(b, 5), id))) }},
					{"at most half", false, func() *ir.Value { return op(b, "&&", id, op(b, "<=", id, number(b, 1<<63))) }},
					{"itself", false, func() *ir.Value { return op(b, "select", id, id, number(b, 0)) }},
				} {
					b.Args[0] = tc.make()
					if err := ir.Verify(form); err != nil {
						t.Fatal(name, tc.what, err)
					}
					if err := Routes(entry, form); (err == nil) != tc.good {
						t.Errorf("%s: %s: %v", name, tc.what, err)
					}
					b.Args[0], b.Code = id, code
				}
				// A match on the ID has other values than the three.
				b.Exit, b.Cases, b.To = ir.Match, []ir.Const{{Type: ir.Uint}, {Type: ir.Uint, Word: 5}}, []*ir.Block{b.To[1], b.To[1], b.To[0]}
				if Routes(entry, form) == nil {
					t.Errorf("%s: a match on the application ID goes unnoticed", name)
				}
				b.Exit, b.Cases, b.To = ir.Branch, nil, []*ir.Block{b.To[2], b.To[0]}
			}
			if b.Exit == ir.Match && in.Op == "txna" {
				matches++
				code := b.Code
				bit := zero(b, op(b, "getbit", in.Res[0], number(b, 0)))
				b.Code = append(b.Code, &ir.Instr{Op: "assert", Args: []*ir.Value{bit}, Span: entry.Router.Miss.Span})
				if err := ir.Verify(form); err != nil {
					t.Fatal(name, err)
				}
				if Routes(entry, form) == nil {
					t.Errorf("%s: a bit of the selector goes unnoticed", name)
				}
				b.Code = code
			}
		}
		body := entry.Router.Routes[0].Body
		body.Params = []*ir.Value{{Type: ir.Uint}}
		if Routes(entry, form) == nil {
			t.Errorf("%s: a value for a body goes unnoticed", name)
		}
		body.Params = nil
		if err := Routes(entry, form); err != nil || branches*matches == 0 {
			t.Fatal(name, branches, err)
		}
		t.Log(name, branches, "branches,", matches, "matches")
	}
}
