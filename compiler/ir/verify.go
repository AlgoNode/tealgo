package ir

import (
	"fmt"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// Verify checks types, single assignment, dominance and the calls of f. Every
// pass must leave a function that satisfies it.
func Verify(f *Func) error {
	index := map[*Block]int{}
	for i, b := range f.Blocks {
		if _, dup := index[b]; dup {
			return fmt.Errorf("%s: block b%d listed twice", f.Name, b.ID)
		}
		index[b] = i
	}
	if len(f.Blocks) == 0 || len(f.Blocks[0].Params) != 0 {
		return fmt.Errorf("%s: bad first block", f.Name)
	}
	home := map[*Value]*Block{}
	order := map[*Value]int{}
	define := func(b *Block, at int, vs []*Value) error {
		for _, v := range vs {
			if home[v] != nil {
				return fmt.Errorf("%s: v%d assigned twice", f.Name, v.ID)
			}
			home[v], order[v] = b, at
		}
		return nil
	}
	preds := map[*Block][]*Block{}
	for _, b := range f.Blocks {
		if err := define(b, -1, b.Params); err != nil {
			return err
		}
		for i, in := range b.Code {
			if err := define(b, i, in.Res); err != nil {
				return err
			}
		}
		for _, to := range b.To {
			if _, ok := index[to]; !ok {
				return fmt.Errorf("%s: b%d leaves the function", f.Name, b.ID)
			}
			preds[to] = append(preds[to], b)
		}
	}
	dom := dominators(f, preds, index)
	for bi, b := range f.Blocks {
		use := func(at int, vs []*Value) error {
			for _, v := range vs {
				d := home[v]
				if d == nil || (d == b && order[v] >= at) || (d != b && !dom[bi][index[d]]) {
					return fmt.Errorf("%s: b%d uses v%d before its definition", f.Name, b.ID, v.ID)
				}
			}
			return nil
		}
		if bi > 0 && len(preds[b]) == 0 {
			return fmt.Errorf("%s: b%d is unreachable", f.Name, b.ID)
		}
		for i, in := range b.Code {
			if err := use(i, in.Args); err != nil {
				return err
			}
			if err := typed(in); err != nil {
				return fmt.Errorf("%s: b%d %s: %w", f.Name, b.ID, in.Op, err)
			}
		}
		if err := use(len(b.Code), b.Args); err != nil {
			return err
		}
		if err := leaves(f, b); err != nil {
			return fmt.Errorf("%s: b%d %s: %w", f.Name, b.ID, exitNames[b.Exit], err)
		}
	}
	return nil
}

func dominators(f *Func, preds map[*Block][]*Block, index map[*Block]int) [][]bool {
	n := len(f.Blocks)
	dom := make([][]bool, n)
	for i := range dom {
		dom[i] = make([]bool, n)
		for j := range dom[i] {
			dom[i][j] = i != 0 || j == 0
		}
	}
	for changed := true; changed; {
		changed = false
		for i := 1; i < n; i++ {
			for j := 0; j < n; j++ {
				if j == i || !dom[i][j] {
					continue
				}
				for _, p := range preds[f.Blocks[i]] {
					if !dom[index[p]][j] {
						dom[i][j], changed = false, true
						break
					}
				}
			}
		}
	}
	return dom
}

func same(vs []*Value, want []Type) error {
	if len(vs) != len(want) {
		return fmt.Errorf("want %d values, got %d", len(want), len(vs))
	}
	for i, v := range vs {
		if v.Type != want[i] {
			return fmt.Errorf("value %d: want %s, got %s", i, want[i], v.Type)
		}
	}
	return nil
}

func typed(in *Instr) error {
	switch in.Op {
	case OpConst:
		return same(in.Res, []Type{in.Const.Type})
	case OpGet:
		return same(in.Res, []Type{in.Local.Type})
	case OpSet:
		return same(in.Args, []Type{in.Local.Type})
	case OpView, OpCheck, OpTrust:
		if len(in.Args) != 1 || len(in.Res) != 1 {
			return fmt.Errorf("want one value")
		}
		if from := in.Args[0].Type.Kind(); (in.Op != OpView) != (from == avm.Any) || (from != avm.Any && from != in.Res[0].Type.Kind()) {
			return fmt.Errorf("cannot turn %s into %s", in.Args[0].Type, in.Res[0].Type)
		}
		return nil
	case OpDefaultFee:
		return same(append(in.Args, in.Res...), nil)
	case OpCall:
		var want []Type
		for _, p := range in.Callee.Params {
			want = append(want, p.Type)
		}
		if err := same(in.Args, want); err != nil {
			return err
		}
		return same(in.Res, in.Callee.Results)
	}
	op := avm.Ops[in.Op]
	if op == nil {
		return fmt.Errorf("unknown operation")
	}
	if len(in.Args) != len(op.In) || len(in.Res) != len(op.Out) {
		return fmt.Errorf("wrong operand count")
	}
	field, known := op.Field(in.Imm)
	if len(op.Fields) > 0 && !known {
		return fmt.Errorf("unknown field %v", in.Imm)
	}
	for i, k := range op.In {
		if in.Op == "itxn_field" {
			k = field
		}
		if got := in.Args[i].Type.Kind(); k != avm.Any && got != k {
			return fmt.Errorf("operand %d: want %c, got %s", i, k, in.Args[i].Type)
		}
	}
	if in.Op == "select" && in.Args[0].Type != in.Args[1].Type {
		return fmt.Errorf("cannot select between %s and %s", in.Args[0].Type, in.Args[1].Type)
	}
	if in.Op == "==" || in.Op == "!=" {
		if a, b := in.Args[0].Type.Kind(), in.Args[1].Type.Kind(); a != b || a == avm.Any {
			return fmt.Errorf("cannot compare %s and %s", in.Args[0].Type, in.Args[1].Type)
		}
	}
	for i, k := range op.Out {
		if i == 0 {
			k = Produces(in)
		}
		got := in.Res[i].Type.Kind()
		if k == avm.Any && got != avm.Any {
			return fmt.Errorf("result %d needs a check before use as %s", i, in.Res[i].Type)
		}
		if got != avm.Any && got != k {
			return fmt.Errorf("result %d: want %c, got %s", i, k, in.Res[i].Type)
		}
	}
	return nil
}

// Produces returns the AVM kind of the first result of an operation as far as
// its field and its operands tell.
func Produces(in *Instr) avm.Kind {
	op := avm.Ops[in.Op]
	if op == nil || len(op.Out) == 0 {
		return avm.Any
	}
	if in.Op == "setbit" || in.Op == "select" {
		return in.Args[0].Type.Kind() // the result keeps its operand kind
	}
	if k, ok := op.Field(in.Imm); ok {
		return k
	}
	return op.Out[0]
}

func leaves(f *Func, b *Block) error {
	targets := func(n int) error {
		if len(b.To) != n {
			return fmt.Errorf("want %d targets, got %d", n, len(b.To))
		}
		for _, to := range b.To {
			if b.Exit != Jump && len(to.Params) != 0 {
				return fmt.Errorf("b%d expects values", to.ID)
			}
		}
		return nil
	}
	switch b.Exit {
	case Jump:
		if err := targets(1); err != nil {
			return err
		}
		var want []Type
		for _, p := range b.To[0].Params {
			want = append(want, p.Type)
		}
		return same(b.Args, want)
	case Branch:
		if err := targets(2); err != nil {
			return err
		}
		if len(b.Args) != 1 || b.Args[0].Type.Kind() != avm.Word {
			return fmt.Errorf("want one word")
		}
		return nil
	case Match:
		if err := targets(len(b.Cases) + 1); err != nil {
			return err
		}
		if len(b.Args) != 1 || len(b.Cases) == 0 {
			return fmt.Errorf("want one subject and at least one case")
		}
		seen := map[Const]bool{}
		for _, c := range b.Cases {
			if c.Type != b.Args[0].Type || seen[c] {
				return fmt.Errorf("bad case %s", c)
			}
			seen[c] = true
		}
		return nil
	case Return:
		if f.Entry {
			return fmt.Errorf("entry program cannot return to a caller")
		}
		if err := targets(0); err != nil {
			return err
		}
		return same(b.Args, f.Results)
	case Finish:
		if err := targets(0); err != nil {
			return err
		}
		return same(b.Args, []Type{Bool})
	case Trap:
		return targets(0)
	}
	return fmt.Errorf("unfinished block")
}
