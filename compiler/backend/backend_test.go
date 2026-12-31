package backend

import (
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// shape builds a random function with many live values, branches and loops.
type shape struct {
	*rand.Rand
	fn  *ir.Func
	cur *ir.Block
	ids int
}

func (s *shape) start(b *ir.Block) {
	b.ID = len(s.fn.Blocks)
	s.fn.Blocks = append(s.fn.Blocks, b)
	s.cur = b
}

func (s *shape) op(name string, args ...*ir.Value) *ir.Value {
	s.ids++
	v := &ir.Value{ID: s.ids, Type: ir.Uint}
	s.cur.Code = append(s.cur.Code, &ir.Instr{Op: name, Args: args, Res: []*ir.Value{v}})
	return v
}

func (s *shape) end(exit ir.Exit, args []*ir.Value, to ...*ir.Block) {
	s.cur.Exit, s.cur.Args, s.cur.To = exit, args, to
}

// code extends the current block. seen lists the values in scope.
func (s *shape) code(depth int, seen []*ir.Value) {
	pick := func() *ir.Value { return seen[s.Intn(len(seen))] }
	for range 2 + s.Intn(8) {
		if s.Intn(3) == 0 {
			seen = append(seen, s.op("global")) // can be made again at any time
			s.cur.Code[len(s.cur.Code)-1].Imm = []string{"Round"}
		}
		switch n := s.Intn(10); {
		case n < 7 || depth == 0:
			seen = append(seen, s.op("+", pick(), pick()))
		case n < 9:
			yes, no, end := &ir.Block{}, &ir.Block{}, &ir.Block{}
			s.end(ir.Branch, []*ir.Value{pick()}, yes, no)
			for _, arm := range []*ir.Block{yes, no} {
				s.start(arm)
				s.code(depth-1, seen[:len(seen):len(seen)])
				s.end(ir.Jump, nil, end)
			}
			s.start(end)
		default:
			body, end := &ir.Block{}, &ir.Block{}
			s.end(ir.Jump, nil, body)
			s.start(body)
			s.code(depth-1, seen[:len(seen):len(seen)])
			s.end(ir.Branch, []*ir.Value{pick()}, body, end)
			s.start(end)
		}
	}
	// Late uses keep early values alive across everything above.
	seen = append(seen, s.op("*", seen[0], pick()))
	s.op("-", pick(), seen[len(seen)-1])
}

func (s *shape) build() *ir.Func {
	s.fn = &ir.Func{Name: "approval", Entry: true}
	s.start(&ir.Block{})
	first := s.op("txn")
	s.cur.Code[0].Imm = []string{"Fee"}
	s.code(3, []*ir.Value{first})
	done := s.op("!", first)
	done.Type = ir.Bool
	s.end(ir.Finish, []*ir.Value{done})
	return s.fn
}

// Program checks for itself that every load finds the intended value.
func TestSlotReuse(t *testing.T) {
	loads := 0
	for seed := range int64(2000) {
		s := &shape{Rand: rand.New(rand.NewSource(seed))}
		fn := s.build()
		if _, err := Program(fn); err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
		// The check must have seen every load and store.
		r := &routine{fn: fn}
		r.plan()
		if err := r.emit(); err != nil {
			t.Fatal(err)
		}
		left := map[string]int{}
		for _, moves := range r.moves {
			for _, m := range moves {
				left[map[bool]string{true: "load ", false: "store "}[m.load]+m.slot]++
			}
		}
		for _, in := range r.code {
			if in.Op == "load" || in.Op == "store" {
				left[in.Op+" "+in.Imm[0]]--
				loads++
			}
		}
		for at, n := range left {
			if n != 0 {
				t.Fatalf("seed %d: %s is off by %d", seed, at, n)
			}
		}
	}
	if loads < 20000 {
		t.Fatal("the generated programs hardly use scratch:", loads)
	}
}

// The check must object to a slot that one path overwrites.
func TestCheckMoves(t *testing.T) {
	a, b := &ir.Value{ID: 1}, &ir.Value{ID: 2}
	first, left, right, end := &ir.Block{ID: 0}, &ir.Block{ID: 1}, &ir.Block{ID: 2}, &ir.Block{ID: 3}
	first.To, left.To, right.To = []*ir.Block{left, right}, []*ir.Block{end}, []*ir.Block{end}
	r := &routine{fn: &ir.Func{Name: "f", Blocks: []*ir.Block{first, left, right, end}}}
	r.moves = map[*ir.Block][]move{first: {{"0", a, false}}, left: {{"1", b, false}}, end: {{"0", a, true}}}
	if err := r.checkMoves(); err != nil {
		t.Fatal(err)
	}
	r.moves[left][0].slot = "0"
	if r.checkMoves() == nil {
		t.Fatal("missed a reused slot")
	}
	r.moves[left], r.moves[end][0].slot = nil, "7"
	if r.checkMoves() == nil {
		t.Fatal("missed a load without a store")
	}
}

// A subject is read once even when its cases need several instructions.
func TestWideMatchReadsSubjectOnce(t *testing.T) {
	s := &shape{fn: &ir.Func{Name: "approval", Entry: true}}
	s.start(&ir.Block{})
	head := s.cur
	v := s.op("global")
	head.Code[0].Imm = []string{"OpcodeBudget"}
	end := &ir.Block{}
	for i := range uint64(avm.MaxLabels + 1) {
		head.Cases = append(head.Cases, ir.Const{Type: ir.Uint, Word: i})
		head.To = append(head.To, end)
	}
	head.To = append(head.To, end)
	head.Exit, head.Args = ir.Match, []*ir.Value{v}
	s.start(end)
	s.end(ir.Trap, nil)
	code, err := Program(s.fn)
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, in := range code {
		count[in.Op]++
	}
	if count["global"] != 1 || count["match"] != 2 {
		t.Fatal(count)
	}
}

// A jump that skips an empty loop head must not give its loop the bound of the
// loop where it lands, also not over a second empty head.
func TestTurns(t *testing.T) {
	loop := avm.Span{Start: 7, End: 10}
	for _, outer := range []uint64{0, 3, avm.Unbounded} {
		for _, second := range []bool{false, true} {
			code := []avm.Ins{
				{Label: "outer", Turns: outer, Span: loop}, {Op: "b", Imm: []string{"inner"}},
				{Label: "body"}, {Op: "pushint", Imm: []string{"1"}}, {Op: "bnz", Imm: []string{"outer"}}, {Op: "err"},
				{Label: "inner", Turns: 5, Falls: true, Counts: 1}, {Op: "pushint", Imm: []string{"1"}}, {Op: "bnz", Imm: []string{"inner"}}, {Op: "b", Imm: []string{"body"}},
			}
			if second {
				code[1].Imm = []string{"middle"}
				code = append(code, avm.Ins{Label: "middle"}, avm.Ins{Op: "b", Imm: []string{"inner"}})
			}
			found := false
			for _, in := range tidy(code) {
				if in.Label != "inner" {
					continue
				}
				found = true
				if merged := in.Turns == avm.Unbounded && !in.Falls && in.Counts == 0 && in.Span == loop; merged != (outer > 0) || !merged && (in.Turns != 5 || !in.Falls) {
					t.Fatalf("outer %d, second head %v: inner loop has %+v", outer, second, in)
				}
			}
			if !found {
				t.Fatal("the inner loop is gone")
			}
		}
	}
}

// A jump to a logged failure that is saved leaves its place in the source with
// the failure: right in front of it, behind an assertion, and where one of two
// failures stands behind a jump to the other.
func TestLoggedPlaces(t *testing.T) {
	fail := func(op, code string, at int) avm.Ins {
		return avm.Ins{Op: op, Imm: []string{"err_" + code}, Fail: &avm.Fail{Span: avm.Span{Start: at, End: at + 1}, Message: code, Log: prefix + code}}
	}
	word, yes := avm.Ins{Op: "txn", Imm: []string{"Fee"}}, []avm.Ins{{Op: "pushint", Imm: []string{"1"}}, {Op: "return"}}
	to := func(op, label string) avm.Ins { return avm.Ins{Op: op, Imm: []string{label}} }
	for i, code := range [][]avm.Ins{
		{fail("b", "X", 1)},
		{word, fail("bz", "X", 1), fail("b", "X", 2)},
		{word, fail("bz", "X", 1), fail("b", "Y", 2)},
		{word, to("bz", "a"), fail("b", "Y", 1), {Label: "a"}, word, fail("bz", "X", 2), fail("b", "Y", 3)},
		{word, to("bz", "a"), fail("b", "Y", 1), {Label: "a"}, word, fail("bnz", "X", 2), fail("b", "Y", 3)},
		{word, to("bnz", "a"), fail("b", "X", 1), {Label: "a"}, word, fail("bz", "X", 2), yes[0], yes[1]},
		{word, to("bnz", "a"), word, to("bz", "b"), yes[0], yes[1], {Label: "a"}, fail("b", "X", 1), {Label: "b"}, fail("b", "X", 2)},
		{word, to("bnz", "a"), word, to("bz", "a"), yes[0], yes[1], {Label: "a"}, fail("b", "Y", 1)},
	} {
		for _, split := range []bool{false, true} {
			want, got := map[string]bool{}, map[string]bool{}
			for _, in := range code {
				if in.Fail != nil {
					want[fmt.Sprint(in.Fail.Message, in.Fail.Span.Start)] = true
				}
			}
			out, err := tails(slices.Clone(code), split)
			if err != nil {
				t.Fatal(err)
			}
			out = tidy(pool(tidy(place(tidy(dropUnusedLabels(out))))))
			describe(out)
			for _, in := range out {
				if in.Op != "err" {
					continue
				}
				for _, at := range append(in.Places, in.Span) {
					got[fmt.Sprint(in.Message, at.Start)] = true
				}
			}
			if !maps.Equal(got, want) {
				t.Errorf("%d, split %t: places %v, want %v\n%s", i, split, got, want, avm.V14.Text(out))
			}
		}
	}
}
