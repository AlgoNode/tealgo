package opt

import (
	"encoding/binary"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// simplify runs the passes until none of them finds work. The wide form keeps
// more values in slots of their own instead of the slots of locals. The passes
// run again if change reports work.
func simplify(f *ir.Func, wide bool, change func(*ir.Func) bool) {
	rounds := func(last bool) {
		for again := true; again; {
			again = joinBlocks(f)
			again = forward(f, wide) || again
			again = proven(f) || again
			again = reduce(f, last) || again
			again = dropUnused(f) || again
		}
	}
	rounds(false)
	rounds(true)
	if change != nil && change(f) {
		rounds(true)
	}
	trust(f)
}

// replace rewrites every use of the keys of with.
func replace(f *ir.Func, with map[*ir.Value]*ir.Value) {
	resolve := func(vs []*ir.Value) {
		for i, v := range vs {
			for with[v] != nil {
				v = with[v]
			}
			vs[i] = v
		}
	}
	for _, b := range f.Blocks {
		for _, in := range b.Code {
			resolve(in.Args)
		}
		resolve(b.Args)
	}
}

func definitions(f *ir.Func) map[*ir.Value]*ir.Instr {
	def := map[*ir.Value]*ir.Instr{}
	for _, b := range f.Blocks {
		for _, in := range b.Code {
			for _, v := range in.Res {
				def[v] = in
			}
		}
	}
	return def
}

// joinBlocks appends blocks to their only predecessor and skips empty ones.
func joinBlocks(f *ir.Func) bool {
	changed := arrange(f)
	before := map[*ir.Block]int{f.Blocks[0]: 1}
	for _, b := range f.Blocks {
		for i, to := range b.To {
			for range f.Blocks {
				if len(to.Code) > 0 || len(to.Params) > 0 || to.Exit != ir.Jump || len(to.Args) > 0 {
					break
				}
				if to.Turns > 0 { // two loops may start there now
					next := to.To[0]
					next.Turns, next.Counts, next.Falls = avm.Unbounded, 0, false
					if next.Loop == (avm.Span{}) {
						next.Loop = to.Loop
					}
				}
				to = to.To[0]
			}
			changed = changed || b.To[i] != to
			b.To[i] = to
			before[to]++
		}
	}
	with, gone := map[*ir.Value]*ir.Value{}, map[*ir.Block]bool{}
	for _, b := range f.Blocks {
		for !gone[b] && b.Exit == ir.Jump && b.To[0] != b {
			to := b.To[0]
			if before[to] > 1 {
				break
			}
			gone[to] = true
			for i, p := range to.Params {
				with[p] = b.Args[i]
			}
			b.Code = append(b.Code, to.Code...)
			b.Exit, b.Args, b.Cases, b.To, b.Span, b.Note, b.Text, b.Log = to.Exit, to.Args, to.Cases, to.To, to.Span, to.Note, to.Text, to.Log
			changed = true
		}
	}
	f.Blocks = slices.DeleteFunc(f.Blocks, func(b *ir.Block) bool { return gone[b] })
	replace(f, with)
	return changed
}

// arrange drops unreachable blocks and orders the others so that most jumps
// fall through. It follows each path as far as it goes before starting another.
func arrange(f *ir.Func) bool {
	todo, placed := []*ir.Block{f.Blocks[0]}, map[*ir.Block]bool{}
	old, before := f.Blocks, map[*ir.Block]int{}
	for _, b := range f.Blocks {
		for _, to := range b.To {
			before[to]++
		}
	}
	f.Blocks = nil
	for len(todo) > 0 {
		b := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if placed[b] {
			continue
		}
		placed[b] = true
		b.ID = len(f.Blocks)
		f.Blocks = append(f.Blocks, b)
		next := slices.Clone(b.To)
		if b.Exit == ir.Match {
			slices.Reverse(next[:len(b.Cases)]) // the default case falls through
		} else if !(b.Exit == ir.Branch && len(next[0].Code) == 0 && next[0].Exit == ir.Trap && before[next[0]] > 1) {
			slices.Reverse(next) // a failure that several jumps share goes to one of the others
		}
		todo = append(todo, next...)
	}
	return len(old) != len(f.Blocks)
}

// cheap reports a value that costs no more to make again than to load.
func cheap(def map[*ir.Value]*ir.Instr, v *ir.Value) bool {
	d := def[v]
	for d != nil && d.Op == ir.OpView {
		d = def[d.Args[0]]
	}
	return d != nil && (d.Op == ir.OpConst || len(d.Args) == 0 && avm.Pure(d.Op, d.Imm))
}

// known finds the values that locals hold on every path to each block. Unless
// wide is set it keeps to cheap ones.
func known(f *ir.Func, def map[*ir.Value]*ir.Instr, wide bool) map[*ir.Block]map[int]*ir.Value {
	in := map[*ir.Block]map[int]*ir.Value{f.Blocks[0]: {}}
	todo := []*ir.Block{f.Blocks[0]}
	for len(todo) > 0 {
		b := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		out := maps.Clone(in[b])
		for _, x := range b.Code {
			if x.Op == ir.OpSet {
				delete(out, x.Local.Slot)
				if wide || cheap(def, x.Args[0]) {
					out[x.Local.Slot] = x.Args[0]
				}
			}
		}
		for _, to := range b.To {
			old, seen := in[to]
			if !seen {
				in[to] = maps.Clone(out)
				todo = append(todo, to)
				continue
			}
			n := len(old)
			maps.DeleteFunc(old, func(slot int, v *ir.Value) bool { return out[slot] != v })
			if len(old) != n {
				todo = append(todo, to)
			}
		}
	}
	return in
}

// forward gives reads of a local the value itself when the local never leaves
// the block, or when the value is cheap. Then it drops the writes that nobody
// reads.
func forward(f *ir.Func, wide bool) bool {
	live, def := f.Live(), definitions(f)
	held := known(f, def, wide)
	with := map[*ir.Value]*ir.Value{}
	changed := false
	for i, b := range f.Blocks {
		// reads collects the reads of each slot that follow in the block.
		reads, crosses := map[int][]*ir.Instr{}, live[b]
		gone := map[*ir.Instr]bool{}
		give := func(slot int, v *ir.Value) {
			for _, in := range reads[slot] {
				if in.Res[0] != v {
					with[in.Res[0]], gone[in] = v, true
				}
			}
		}
		for j := len(b.Code) - 1; j >= 0; j-- {
			in := b.Code[j]
			switch in.Op {
			case ir.OpGet:
				reads[in.Local.Slot] = append(reads[in.Local.Slot], in)
			case ir.OpSet:
				slot := in.Local.Slot
				if !crosses[slot] || cheap(def, in.Args[0]) {
					give(slot, in.Args[0])
				}
				gone[in] = !crosses[slot]
				delete(reads, slot)
				delete(crosses, slot)
			}
		}
		for slot, v := range held[b] {
			give(slot, v)
		}
		if i == 0 {
			for _, p := range f.Params {
				if n := len(reads[p.Slot]); n > 0 && !crosses[p.Slot] {
					give(p.Slot, reads[p.Slot][n-1].Res[0])
				}
			}
		}
		n := len(b.Code)
		b.Code = slices.DeleteFunc(b.Code, func(in *ir.Instr) bool { return gone[in] })
		changed = changed || n != len(b.Code)
	}
	replace(f, with)
	return changed
}

// trusted finds the values whose kind nobody has checked. An operation that
// needs the kind can fail.
func trusted(f *ir.Func) map[*ir.Value]bool {
	open, slots := map[*ir.Value]bool{}, map[int]bool{}
	is := func(v *ir.Value) bool { return open[v] }
	for n := -1; n != len(open)+len(slots); {
		n = len(open) + len(slots)
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				switch {
				case in.Op == ir.OpTrust, (in.Op == ir.OpView || in.Op == "select") && slices.ContainsFunc(in.Args, is), in.Op == ir.OpGet && slots[in.Local.Slot]:
					open[in.Res[0]] = true
				case in.Op == ir.OpSet && open[in.Args[0]]:
					slots[in.Local.Slot] = true
				}
			}
			if b.Exit == ir.Jump {
				for i, v := range b.Args {
					if open[v] {
						open[b.To[0].Params[i]] = true
					}
				}
			}
		}
	}
	return open
}

// dropUnused removes operations without a used result, a possible failure or
// an effect.
func dropUnused(f *ir.Func) bool {
	uses := map[*ir.Value]int{}
	count := func(vs []*ir.Value, n int) {
		for _, v := range vs {
			uses[v] += n
		}
	}
	for _, b := range f.Blocks {
		for _, in := range b.Code {
			count(in.Args, 1)
		}
		count(b.Args, 1)
	}
	open := trusted(f)
	changed := false
	for again := true; again; {
		again = false
		for _, b := range f.Blocks {
			n := len(b.Code)
			b.Code = slices.DeleteFunc(b.Code, func(in *ir.Instr) bool {
				idle := in.Op == ir.OpConst || in.Op == ir.OpGet || in.Op == ir.OpView || avm.Pure(in.Op, in.Imm) && !slices.ContainsFunc(in.Args, func(v *ir.Value) bool { return open[v] })
				if !idle || slices.ContainsFunc(in.Res, func(v *ir.Value) bool { return uses[v] > 0 }) {
					return false
				}
				count(in.Args, -1)
				return true
			})
			again = again || n != len(b.Code)
		}
		changed = changed || again
	}
	return changed
}

// short forms take constants as immediates. The key lists the operands that
// must be constant.
var short = map[string]struct {
	op   string
	args []int
}{
	"extract3": {"extract", []int{1, 2}},
	"replace3": {"replace2", []int{1}},
	"txnas":    {"txna", []int{0}},
}

// shorten rewrites a slice with constant bounds, or from a constant to the end of
// the value. An inverted one stays, since only the long form can express it. A
// length that stays an operand is returned as well.
func shorten(in *ir.Instr, def map[*ir.Value]*ir.Instr) (size *ir.Instr, changed bool) {
	if in.Op != "substring3" {
		return nil, false
	}
	from, to := def[in.Args[1]], def[in.Args[2]]
	if from == nil || from.Op != ir.OpConst || to == nil {
		return nil, false
	}
	a, b := from.Const.Word, to.Const.Word
	switch {
	case to.Op == "len" && to.Args[0] == in.Args[0] && a < 256:
		in.Op, in.Imm = "extract", []string{fmt.Sprint(a), "0"}
	case to.Op != ir.OpConst || b < a || a == 0 && b > 255:
		return nil, false
	case b < 256:
		in.Op, in.Imm = "substring", []string{fmt.Sprint(a), fmt.Sprint(b)}
	case a < 256 && b-a < 256:
		in.Op, in.Imm = "extract", []string{fmt.Sprint(a), fmt.Sprint(b - a)}
	default:
		size = &ir.Instr{Op: ir.OpConst, Const: ir.Const{Type: ir.Uint, Word: b - a}, Res: []*ir.Value{{Type: ir.Uint}}, Span: in.Span, Note: in.Note}
		in.Op, in.Args[2] = "extract3", size.Res[0]
		return size, true
	}
	in.Args = in.Args[:1]
	return nil, true
}

// reduce picks cheaper operations with the same results and failures. Until the
// last rounds a read of a local may still turn into the value itself.
func reduce(f *ir.Func, last bool) bool {
	def := definitions(f)
	zero := func(v *ir.Value) bool {
		d := def[v]
		return d != nil && d.Op == ir.OpConst && d.Const.Type.Kind() == avm.Word && d.Const.Word == 0
	}
	// test finds a word that is zero exactly when v is, or when it is not.
	test := func(v *ir.Value) (base *ir.Value, is, ok bool) {
		d := def[v]
		switch {
		case d == nil || v.Type.Kind() != avm.Word:
		case d.Op == "!":
			return d.Args[0], false, true
		case (d.Op == "==" || d.Op == "!=" || d.Op == ">") && zero(d.Args[1]):
			return d.Args[0], d.Op != "==", true
		case (d.Op == "==" || d.Op == "!=" || d.Op == "<") && zero(d.Args[0]):
			return d.Args[1], d.Op != "==", true
		}
		return nil, false, false
	}
	// A value that still needs its kind checked is better compared: the
	// comparison can do the check.
	raw := func(v *ir.Value) bool {
		return def[v] != nil && (def[v].Op == ir.OpCheck || def[v].Op == ir.OpGet && !last)
	}
	// plain drops pairs of negations and comparisons with zero that do not matter
	// to an operation which only asks whether its operand is zero.
	plain := func(vs []*ir.Value) (changed bool) {
		for i, v := range vs {
			base, is, ok := test(v)
			if ok && !raw(base) && !is {
				base, is, ok = test(base)
				is = !is
			}
			if ok && !raw(base) && is {
				vs[i], changed = base, true
			}
		}
		return changed
	}
	// fold evaluates an operation on words when that is not longer.
	fold := func(in *ir.Instr) (uint64, bool) {
		var args []uint64
		size := 1
		for _, v := range in.Args {
			d := def[v]
			if d == nil || d.Op != ir.OpConst || v.Type.Kind() != avm.Word {
				return 0, false
			}
			args = append(args, d.Const.Word)
			size += 1 + len(binary.AppendUvarint(nil, d.Const.Word))
		}
		n, ok := ir.Fold(in.Op, args)
		return n, ok && 1+len(binary.AppendUvarint(nil, n)) <= size
	}
	changed := false
	for _, b := range f.Blocks {
		if b.Exit == ir.Match {
			if d := def[b.Args[0]]; d != nil && d.Op == ir.OpConst {
				to := b.To[len(b.Cases)]
				for i, c := range b.Cases {
					if c.Word == d.Const.Word && c.Data == d.Const.Data {
						to = b.To[i]
						break
					}
				}
				b.Exit, b.Args, b.Cases, b.To, changed = ir.Jump, nil, nil, []*ir.Block{to}, true
				b.Counts, b.Falls = 0, false // another test comes first now
			}
		}
		if len(b.Cases) == 1 {
			value := func(t ir.Type) []*ir.Value { return []*ir.Value{{Type: t}} }
			c := &ir.Instr{Op: ir.OpConst, Const: b.Cases[0], Res: value(b.Cases[0].Type), Span: b.Span, Note: b.Note}
			same := &ir.Instr{Op: "==", Args: []*ir.Value{b.Args[0], c.Res[0]}, Res: value(ir.Bool), Span: b.Span, Note: b.Note}
			b.Code, b.Exit, b.Args, b.Cases, changed = append(b.Code, c, same), ir.Branch, slices.Clone(same.Res), nil, true
		}
		if b.Exit == ir.Branch {
			changed = plain(b.Args) || changed
			if d := def[b.Args[0]]; d != nil && d.Op == ir.OpConst {
				to := b.To[1]
				if d.Const.Word != 0 {
					to = b.To[0]
				}
				b.Exit, b.Args, b.To, changed = ir.Jump, nil, []*ir.Block{to}, true
				b.Counts, b.Falls = 0, false // as above
			}
		}
		var out []*ir.Instr
		for _, in := range b.Code {
			switch in.Op {
			case "assert", "!", "&&", "||":
				changed = plain(in.Args) || changed
			}
			if n, ok := fold(in); ok && in.Res[0].Type.Kind() == avm.Word {
				in.Op, in.Args, in.Const, changed = ir.OpConst, nil, ir.Const{Type: in.Res[0].Type, Word: n}, true
			}
			if len(in.Res) == 1 && in.Op != "!" {
				if base, is, ok := test(in.Res[0]); ok {
					changed = true
					if is {
						not := &ir.Instr{Op: "!", Args: []*ir.Value{base}, Res: []*ir.Value{{Type: ir.Bool}}, Span: in.Span, Note: in.Note}
						out, base = append(out, not), not.Res[0]
					}
					in.Op, in.Args = "!", []*ir.Value{base}
				}
			}
			if size, ok := shorten(in, def); ok {
				if changed = true; size != nil {
					out, def[size.Res[0]] = append(out, size), size
				}
			}
			if s, ok := short[in.Op]; ok {
				var args []*ir.Value
				imm := slices.Clone(in.Imm)
				for i, v := range in.Args {
					d := def[v]
					if !slices.Contains(s.args, i) {
						args = append(args, v)
					} else if d != nil && d.Op == ir.OpConst && d.Const.Word < 256 {
						imm = append(imm, strconv.Itoa(int(d.Const.Word)))
					}
				}
				// extract reads a zero length as the rest of the value.
				if len(args)+len(s.args) == len(in.Args) && len(imm) == len(in.Imm)+len(s.args) && (in.Op != "extract3" || imm[1] != "0") {
					in.Op, in.Args, in.Imm, changed = s.op, args, imm, true
				}
			}
			out = append(out, in)
		}
		b.Code = out
	}
	return changed
}

// proven drops assertions that the program has passed before with the same
// value and those of nonzero constants. Values get equal numbers when they
// come from equal operations on equal numbers.
func proven(f *ir.Func) bool {
	type facts struct {
		slots map[int]int
		true  map[int]bool
	}
	number, ids := map[*ir.Value]int{}, map[string]int{}
	before, at := map[*ir.Block][]*ir.Block{}, map[*ir.Block]facts{}
	for _, b := range f.Blocks {
		for _, to := range b.To {
			before[to] = append(before[to], b)
		}
	}
	changed := false
	for _, b := range f.Blocks {
		now := facts{map[int]int{}, map[int]bool{}}
		if from := before[b]; len(from) == 1 && at[from[0]].slots != nil {
			now = facts{maps.Clone(at[from[0]].slots), maps.Clone(at[from[0]].true)}
		}
		for _, v := range b.Params {
			number[v] = len(number)
		}
		b.Code = slices.DeleteFunc(b.Code, func(in *ir.Instr) bool {
			var args []int
			for _, v := range in.Args {
				args = append(args, number[v])
			}
			for _, v := range in.Res {
				number[v] = len(number)
			}
			switch {
			case in.Op == ir.OpView || in.Op == ir.OpCheck:
				number[in.Res[0]] = args[0]
			case in.Op == ir.OpSet:
				now.slots[in.Local.Slot] = args[0]
			case in.Op == ir.OpGet:
				if n, ok := now.slots[in.Local.Slot]; ok {
					number[in.Res[0]] = n
				}
				now.slots[in.Local.Slot] = number[in.Res[0]]
			case in.Op == ir.OpConst || avm.Pure(in.Op, in.Imm) && len(in.Res) == 1:
				key := fmt.Sprint(in.Op, in.Imm, args)
				if in.Op == ir.OpConst {
					key = in.Const.String()
				}
				if n, ok := ids[key]; ok {
					number[in.Res[0]] = n
				}
				ids[key] = number[in.Res[0]]
				if in.Op == ir.OpConst && in.Const.Word != 0 {
					now.true[ids[key]] = true
				}
			case in.Op == "assert":
				if now.true[args[0]] {
					changed = true
					return true
				}
				now.true[args[0]] = true
			}
			return false
		})
		at[b] = now
	}
	return changed
}

// trust leaves a kind check to the next operation that needs the kind, if
// nothing before it and nothing else in it can fail. The failure keeps the
// source position of the check.
func trust(f *ir.Func) {
	for _, b := range f.Blocks {
		for i, check := range b.Code {
			if check.Op != ir.OpCheck || check.Res[0].Type == ir.Address {
				continue
			}
			for _, in := range b.Code[i+1:] {
				at := slices.Index(in.Args, check.Res[0])
				if in.Op == ir.OpConst || in.Op == ir.OpGet || in.Op == ir.OpSet && at < 0 || in.Op == ir.OpView && at < 0 {
					continue
				}
				if !avm.Pure(in.Op, in.Imm) {
					break
				}
				if at < 0 {
					continue
				}
				// Comparisons reject operands of different kinds.
				same := (in.Op == "==" || in.Op == "!=") && in.Args[0] != in.Args[1]
				if same || avm.Ops[in.Op].In[at] != avm.Any {
					check.Op, in.Span = ir.OpTrust, check.Span
				}
				break
			}
		}
	}
}
