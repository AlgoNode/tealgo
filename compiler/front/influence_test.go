package front

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// writer makes random signature programs. Each test on the fee looks at its own
// bit, so all of them can go both ways, whatever the others did.
type writer struct {
	*rand.Rand
	bits int
	out  strings.Builder

	members bool // read the group too, by all kinds of places
	args    bool // read arguments of the signature too
}

func (w *writer) word(vars []string) string {
	if len(vars) > 0 && w.IntN(3) > 0 {
		return vars[w.IntN(len(vars))]
	}
	if w.members && w.IntN(2) == 0 {
		return []string{"txn.GroupIndex", "place()"}[w.IntN(2)]
	}
	if w.args && w.IntN(2) == 0 {
		return []string{"n", "m", "(n + 1)", "min(n, 2)", "max(m, 1)"}[w.IntN(5)]
	}
	return []string{"0", "1", "2", "txn.FirstValid"}[w.IntN(4)]
}

func (w *writer) test(vars []string, depth int) string {
	switch n := w.IntN(8); {
	case n < 3 && w.bits < 6:
		w.bits++
		fee := []string{"txn.Fee", "fee()", "second(txn.LastValid, txn.Fee)", "first(txn.Fee, 1)"}[w.IntN(4)]
		if w.members && w.IntN(4) > 0 {
			fee = fmt.Sprintf([]string{"Group(%s).Fee", "member(%s)"}[w.IntN(2)], w.word(vars))
		}
		return fmt.Sprintf("%s & %d == 0", fee, 1<<(w.bits-1))
	case n == 3 && w.args && w.bits < 6:
		// Four bits, of which an argument may choose the value. The constants that
		// a program can fix it to are fewer than the values.
		at := w.bits
		w.bits += 4
		return fmt.Sprintf([]string{"fee() >> %d & 15 == %s & 15", "txn.Fee >> %d & 15 ^ %s & 15 == 0"}[w.IntN(2)], at, w.word(vars))
	case n < 5 && depth > 0:
		return "(" + w.test(vars, depth-1) + []string{" && ", " || "}[w.IntN(2)] + w.test(vars, depth-1) + ")"
	case n == 5 && depth > 0:
		return "!(" + w.test(vars, depth-1) + ")"
	case n == 6:
		return "is(" + w.test(vars, 0) + ")"
	}
	return w.word(vars) + []string{" == ", " < "}[w.IntN(2)] + w.word(vars)
}

func (w *writer) body(vars, flags []string, depth int) {
	for range 1 + w.IntN(3) {
		switch n := w.IntN(9); {
		case n == 0 && depth > 0:
			fmt.Fprintf(&w.out, "for range %d {\n", 1+w.IntN(3))
			w.body(vars, flags, 0)
			w.out.WriteString("}\n")
		case n < 4 && depth > 0:
			fmt.Fprintf(&w.out, "if %s {\n", w.test(vars, 1))
			w.body(vars, flags, depth-1)
			if w.IntN(2) == 0 {
				w.out.WriteString("} else {\n")
				w.body(vars, flags, depth-1)
			}
			w.out.WriteString("}\n")
		case n < 5:
			fmt.Fprintf(&w.out, "Assert(%s)\n", w.test(vars, 1))
		case n < 7:
			fmt.Fprintf(&w.out, "%s = %s\n", flags[w.IntN(len(flags))], w.test(vars, 1))
		case n < 8:
			fmt.Fprintf(&w.out, "Assert(%s || %s == 1)\n", flags[w.IntN(len(flags))], w.word(vars))
		default:
			fmt.Fprintf(&w.out, "%s = %s\n", vars[w.IntN(len(vars))], w.word(vars))
		}
	}
}

// approves runs TGIR on words. The fields of all other members are zero, and
// strange tells whether the program read one.
func approves(t *testing.T, f *ir.Func, fields map[string]uint64) (ok, strange bool) {
	var call func(f *ir.Func, args []uint64) (results []uint64, end *bool)
	call = func(f *ir.Func, args []uint64) ([]uint64, *bool) {
		locals, values := map[int]uint64{}, map[*ir.Value]uint64{}
		for i, p := range f.Params {
			locals[p.Slot] = args[i]
		}
		get := func(vs []*ir.Value) (words []uint64) {
			for _, v := range vs {
				words = append(words, values[v])
			}
			return words
		}
		no := false
		for b := f.Blocks[0]; ; {
			for _, in := range b.Code {
				args, results := get(in.Args), []uint64(nil)
				switch in.Op {
				case ir.OpConst:
					results = []uint64{in.Const.Word}
				case ir.OpGet:
					results = []uint64{locals[in.Local.Slot]}
				case ir.OpSet:
					locals[in.Local.Slot] = args[0]
				case ir.OpCall:
					var end *bool
					if results, end = call(in.Callee, args); end != nil {
						return nil, end
					}
				case "assert":
					if args[0] == 0 {
						return nil, &no
					}
				case "arg_0", "arg_1":
					results = []uint64{fields[in.Op]}
				case "len":
					results = []uint64{8}
				case "btoi":
					results = args
				case "shr":
					results = []uint64{args[0] >> args[1]}
				case "select":
					results = []uint64{args[min(args[2], 1)]}
				case "txn":
					results = []uint64{fields[in.Imm[0]]}
				case ir.OpView:
					results = args
				case "gtxns":
					results = []uint64{0}
					if args[0] == fields["GroupIndex"] {
						results = []uint64{fields[in.Imm[0]]}
					} else {
						strange = true
					}
				default:
					n, ok := ir.Fold(in.Op, args)
					if !ok {
						t.Fatal("cannot run", in.Op)
					}
					results = []uint64{n}
				}
				for i, v := range in.Res {
					values[v] = results[i]
				}
			}
			args := get(b.Args)
			switch b.Exit {
			case ir.Return:
				return args, nil
			case ir.Finish:
				ok := args[0] != 0
				return nil, &ok
			case ir.Trap:
				return nil, &no
			case ir.Branch:
				if args[0] != 0 {
					b = b.To[0]
				} else {
					b = b.To[1]
				}
			case ir.Jump:
				for i, p := range b.To[0].Params {
					values[p] = args[i]
				}
				b = b.To[0]
			}
		}
	}
	_, end := call(f, nil)
	return *end, strange
}

// Whatever the rest of the transaction is, a program without a loose end must
// refuse some fee. Most programs that do so must pass.
func TestInfluenceRandom(t *testing.T) {
	passed, missed, loose := 0, 0, 0
	for seed := range uint64(2500) {
		w := &writer{Rand: rand.New(rand.NewPCG(seed, 1))}
		vars, flags := []string{"a", "b"}, []string{"p", "q"}
		w.out.WriteString("//tealgo:lsig\npackage p\n//tealgo:sign any allow=rekey,close,asset-close,fee\nfunc Approve() bool {\na := 0\nb := txn.FirstValid\np := true\nq := false\n_, _, _, _ = a, b, p, q\n")
		w.body(vars, flags, 2)
		fmt.Fprintf(&w.out, "return %s\n}\n", []string{w.test(vars, 1), "p", "q || p", "p && a < 2", "true"}[w.IntN(5)])
		w.out.WriteString("func fee() uint64 { return txn.Fee }\nfunc is(on bool) bool {\nif on {\nreturn true\n}\nreturn false\n}\n" +
			"func first(a uint64, b uint64) uint64 { return a }\nfunc second(a uint64, b uint64) uint64 { return b }\n")
		app, err := Compile("a.go", []byte(w.out.String()), nil, avm.V14, nil, nil)
		if err != nil {
			t.Fatal(err, w.out.String())
		}
		free := len(explore(app.Approval).loose(risky("Fee"))) > 0
		safe := !slices.ContainsFunc([]uint64{0, 1, 2, 3}, func(first uint64) bool {
			for fee := range uint64(1) << w.bits {
				if ok, _ := approves(t, app.Approval, map[string]uint64{"Fee": fee, "FirstValid": first, "LastValid": 5}); !ok {
					return false
				}
			}
			return true
		})
		switch {
		case safe && !free:
			passed++
		case safe:
			missed++
		case !free:
			t.Fatalf("seed %d accepts every fee:\n%s", seed, w.out.String())
		default:
			loose++
		}
	}
	t.Log(passed, "proved,", missed, "safe but not proved,", loose, "loose")
	if passed < 1000 || loose < 500 || missed*4 > passed {
		t.Error("the programs say too little", passed, missed, loose)
	}
}

// The same with fields of group members. A program that seems to read no other
// member must never do so, and only the own fee counts, wherever the
// transaction stands in the group.
func TestInfluenceMembers(t *testing.T) {
	passed, missed, loose, alone := 0, 0, 0, 0
	for seed := range uint64(1500) {
		w := &writer{Rand: rand.New(rand.NewPCG(seed, 2)), members: true}
		vars, flags := []string{"a", "b"}, []string{"p", "q"}
		w.out.WriteString("//tealgo:lsig\npackage p\n//tealgo:sign any allow=rekey,close,asset-close,fee,group\nfunc Approve() bool {\na := txn.GroupIndex\nb := txn.FirstValid\np := true\nq := false\n_, _, _, _ = a, b, p, q\n")
		w.body(vars, flags, 2)
		fmt.Fprintf(&w.out, "return %s\n}\n", []string{w.test(vars, 1), "p", "q || p", "p && a < 2", "true"}[w.IntN(5)])
		w.out.WriteString("func fee() uint64 { return txn.Fee }\nfunc is(on bool) bool {\nif on {\nreturn true\n}\nreturn false\n}\n" +
			"func first(a uint64, b uint64) uint64 { return a }\nfunc second(a uint64, b uint64) uint64 { return b }\n" +
			"func place() uint64 { return txn.GroupIndex }\nfunc member(i uint64) uint64 { return Group(i).Fee }\n")
		app, err := Compile("a.go", []byte(w.out.String()), nil, avm.V14, nil, nil)
		if err != nil {
			t.Fatal(err, w.out.String())
		}
		x := explore(app.Approval)
		free, safe := len(x.loose(risky("Fee"))) > 0, true
		for at := range uint64(3) {
			for first := range uint64(4) {
				refused := false
				for fee := range uint64(1) << w.bits {
					ok, strange := approves(t, app.Approval, map[string]uint64{"Fee": fee, "FirstValid": first, "LastValid": 5, "GroupIndex": at})
					refused = refused || !ok
					if strange && !x.members {
						t.Fatalf("seed %d reads another member at place %d:\n%s", seed, at, w.out.String())
					}
				}
				safe = safe && refused
			}
		}
		if len(x.own) > 0 && !x.members {
			alone++
		}
		switch {
		case safe && !free:
			passed++
		case safe:
			missed++
		case !free:
			t.Fatalf("seed %d accepts every fee:\n%s", seed, w.out.String())
		default:
			loose++
		}
	}
	t.Log(passed, "proved,", missed, "safe but not proved,", loose, "loose,", alone, "read only the own place")
	if passed < 300 || loose < 400 || alone < 200 {
		t.Error("the programs say too little", passed, missed, loose, alone)
	}
}

// The same with arguments. Whoever sends the transaction chooses them with the
// fields, so some fee must be refused whatever they are.
func TestInfluenceArguments(t *testing.T) {
	passed, missed, loose := 0, 0, 0
	for seed := range uint64(600) {
		w := &writer{Rand: rand.New(rand.NewPCG(seed, 3)), args: true}
		vars, flags := []string{"a", "b"}, []string{"p", "q"}
		w.out.WriteString("//tealgo:lsig\npackage p\n//tealgo:sign any allow=rekey,close,asset-close,fee\nfunc Approve(n, m uint64) bool {\na := n\nb := txn.FirstValid\np := true\nq := false\n_, _, _, _ = a, b, p, q\n")
		w.body(vars, flags, 2)
		fmt.Fprintf(&w.out, "return %s\n}\n", []string{w.test(vars, 1), "p", "q || p", "p && a < 2", "true"}[w.IntN(5)])
		w.out.WriteString("func fee() uint64 { return txn.Fee }\nfunc is(on bool) bool {\nif on {\nreturn true\n}\nreturn false\n}\n" +
			"func first(a uint64, b uint64) uint64 { return a }\nfunc second(a uint64, b uint64) uint64 { return b }\n")
		app, err := Compile("a.go", []byte(w.out.String()), nil, avm.V14, nil, nil)
		if err != nil {
			t.Fatal(err, w.out.String())
		}
		const most = 16
		free := len(explore(app.Approval).loose(risky("Fee"))) > 0
		accepts := func(first, fee uint64) bool {
			for n := range uint64(most) {
				for m := range uint64(most) {
					if ok, _ := approves(t, app.Approval, map[string]uint64{"Fee": fee, "FirstValid": first, "LastValid": 5, "arg_0": n, "arg_1": m}); ok {
						return true
					}
				}
			}
			return false
		}
		safe := true
		for first := range uint64(4) {
			refused := false
			for fee := uint64(1) << w.bits; fee > 0 && !refused; fee-- {
				refused = !accepts(first, fee-1)
			}
			safe = safe && refused
		}
		switch {
		case safe && !free:
			passed++
		case safe:
			missed++
		case !free:
			t.Fatalf("seed %d accepts every fee:\n%s", seed, w.out.String())
		default:
			loose++
		}
	}
	t.Log(passed, "proved,", missed, "safe but not proved,", loose, "loose")
	if passed < 200 || loose < 150 {
		t.Error("the programs say too little", passed, missed, loose)
	}
}

// Beyond its limit the search has not seen all reads, so any of them can be of
// another member.
func TestInfluenceTooLarge(t *testing.T) {
	src := func(turns int) *ir.Func {
		out, use := "//tealgo:lsig\npackage p\n//tealgo:sign any allow=rekey,close,asset-close,fee,group\nfunc Approve() bool {\nn := 0\n_ = Group(txn.GroupIndex).Amount\n", ""
		for i := range 7 {
			out += fmt.Sprintf("a%d := false\nif txn.FirstValid == %d {\na%d = true\n}\n", i, i, i)
			use += fmt.Sprintf(" && a%d", i)
		}
		for i := range turns {
			out += fmt.Sprintf("if txn.LastValid == %d {\nn = %d\n}\n", i, i)
		}
		app, err := Compile("a.go", []byte(out+"return n == 3"+use+"\n}\n"), nil, avm.V14, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		return app.Approval
	}
	if x := explore(src(10)); x.members || x.nodes > mostNodes {
		t.Error("a small program", x.members, x.nodes)
	}
	if x := explore(src(600)); !x.members || x.nodes <= mostNodes {
		t.Error("a large program", x.members, x.nodes)
	}
}

// The parameter of a block is one of several values too. The front end uses
// them for conditions only.
func TestInfluenceBlockPlace(t *testing.T) {
	for _, ways := range []int{1, 2} {
		id := 0
		value := func(t ir.Type) *ir.Value { id++; return &ir.Value{ID: id, Type: t} }
		read := func(op, field string, t ir.Type, args ...*ir.Value) *ir.Instr {
			return &ir.Instr{Op: op, Imm: []string{field}, Args: args, Res: []*ir.Value{value(t)}}
		}
		own, first := read("txn", "GroupIndex", ir.Uint), read("txn", "FirstValid", ir.Uint)
		place := value(ir.Uint)
		fee := read("gtxns", "Fee", ir.Uint, place)
		last := &ir.Block{ID: 3, Params: []*ir.Value{place}, Code: []*ir.Instr{fee}, Exit: ir.Finish, Args: fee.Res}
		one := &ir.Block{ID: 1, Exit: ir.Jump, Args: own.Res, To: []*ir.Block{last}}
		two := &ir.Block{ID: 2, Exit: ir.Jump, Args: own.Res, To: []*ir.Block{last}}
		if ways == 1 {
			two = &ir.Block{ID: 2, Exit: ir.Trap}
		}
		start := &ir.Block{Code: []*ir.Instr{own, first}, Exit: ir.Branch, Args: first.Res, To: []*ir.Block{one, two}}
		f := &ir.Func{Name: "approve", Entry: true, Signs: true, Blocks: []*ir.Block{start, one, two, last}}
		if x := explore(f); x.members != (ways == 2) {
			t.Error(ways, "ways to the place", x.members)
		}
	}
}

// No source of a signature program selects by a risky field today.
func TestInfluenceSelect(t *testing.T) {
	x := &explorer{terms: map[string]*term{}}
	fee, other, on := x.make("fee", "", 1, false), x.make("x", "", 0, false), x.make("on", "", 0, false)
	in := &ir.Instr{Op: "select", Res: []*ir.Value{{Type: ir.Uint}}}
	for i, tc := range []struct {
		args []*term
		want uint
	}{
		{[]*term{fee, other, on}, 0}, {[]*term{other, fee, on}, 0}, {[]*term{fee, x.not(fee), on}, 1}, {[]*term{fee, fee, on}, 1},
		{[]*term{other, on, fee}, 1}, {[]*term{other, other, fee}, 0}, {[]*term{fee, other, x.flag(false)}, 1}, {[]*term{fee, other, x.flag(true)}, 0},
	} {
		if got := x.term(in, tc.args, 0).risks; got != tc.want {
			t.Error(i, got)
		}
	}
}
