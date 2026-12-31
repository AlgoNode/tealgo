package backend

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// stack follows the evaluation stack through one block. Entries whose value
// has no use left are garbage that only the end of the program removes.
type stack struct {
	r    *routine
	b    *ir.Block
	vs   []*ir.Value
	left map[*ir.Value]int // uses still ahead in this block
}

// mirrored names the operation that computes the same with swapped operands.
var mirrored = map[string]string{
	"+": "+", "*": "*", "&": "&", "|": "|", "^": "^", "&&": "&&", "||": "||", "==": "==", "!=": "!=", "addw": "addw", "mulw": "mulw",
	"<": ">", ">": "<", "<=": ">=", ">=": "<=",
	"b+": "b+", "b*": "b*", "b&": "b&", "b|": "b|", "b^": "b^", "b==": "b==", "b!=": "b!=", "b<": "b>", "b>": "b<", "b<=": "b>=", "b>=": "b<=",
}

// final reports whether the block ends the program, which discards the stack.
func (s *stack) final() bool { return s.b.Exit == ir.Finish || s.b.Exit == ir.Trap }

func (s *stack) drop() { s.vs = s.vs[:len(s.vs)-1] }

// raise brings the entry at a depth to the top.
func (s *stack) raise(depth int) {
	if depth == 0 {
		return
	}
	at := len(s.vs) - 1 - depth
	v := s.vs[at]
	if depth == 1 {
		s.r.op("swap")
	} else {
		s.r.op("uncover", strconv.Itoa(depth))
	}
	s.vs = append(slices.Delete(s.vs, at, at+1), v)
}

// discard removes the entry at a depth.
func (s *stack) discard(depth int) {
	if depth == 1 {
		s.r.op("bury", "1")
		s.vs = slices.Delete(s.vs, len(s.vs)-2, len(s.vs)-1)
		return
	}
	s.raise(depth)
	s.r.op("pop")
	s.drop()
}

// store moves the top, which is no longer an entry, to the slot of v.
func (s *stack) store(v *ir.Value) {
	at := s.r.slot(v)
	s.r.op("store", at)
	s.r.moves[s.b] = append(s.r.moves[s.b], move{at, v, false})
}

// land places fresh results.
func (s *stack) land(vs []*ir.Value) {
	garbage := s.final() && !slices.ContainsFunc(s.vs, func(v *ir.Value) bool { return s.left[v] > 0 })
	s.vs = append(s.vs, vs...)
	kept := 0
	for i := len(vs) - 1; i >= 0; i-- {
		switch v := vs[i]; {
		case s.r.uses[v] == 0:
			if garbage && !slices.ContainsFunc(vs[:i], func(v *ir.Value) bool { return s.r.uses[v] > 0 }) {
				return
			}
			s.discard(kept)
		case s.r.home[v] == inSlot:
			s.raise(kept)
			s.drop()
			s.store(v)
		default:
			kept++
		}
	}
}

// price returns the bytes that take would emit, apart from constants.
func (s *stack) price(args []*ir.Value) int {
	r, vs, n, moves := s.r, slices.Clone(s.vs), len(s.r.code), s.r.moves[s.b]
	left := map[*ir.Value]int{}
	for _, v := range args {
		left[v] = s.left[v]
	}
	err := s.take(args)
	bytes := 0
	for _, in := range r.code[n:] {
		bytes += 1 + len(in.Imm)
	}
	if err != nil {
		bytes = math.MaxInt
	}
	r.code, r.moves[s.b], s.vs = r.code[:n], moves, vs
	maps.Copy(s.left, left)
	return bytes
}

// take moves the operands of one operation to the top, copies those that are
// needed again, and removes them from the model.
func (s *stack) take(args []*ir.Value) error {
	ready := min(len(args), len(s.vs))
	for ; ready > 0; ready-- {
		if slices.Equal(s.vs[len(s.vs)-ready:], args[:ready]) && !slices.ContainsFunc(args[:ready], func(v *ir.Value) bool { return s.left[v] > 1 }) {
			break
		}
	}
	for _, v := range args[:ready] {
		s.left[v]--
	}
	for i, v := range args[ready:] {
		s.left[v]--
		placed := ready + i // operands already on top
		at := len(s.vs) - placed - 1
		for at >= 0 && s.vs[at] != v {
			at--
		}
		switch depth := len(s.vs) - 1 - at; {
		case s.r.home[v] == remake:
			s.r.remake(v)
			s.vs = append(s.vs, v)
		case s.r.home[v] == inSlot:
			slot := s.r.slot(v)
			s.r.op("load", slot)
			s.r.moves[s.b] = append(s.r.moves[s.b], move{slot, v, true})
			s.vs = append(s.vs, v)
		case at < 0:
			return fmt.Errorf("%s: b%d lost v%d", s.r.fn.Name, s.b.ID, v.ID)
		case depth > 255:
			return fmt.Errorf("%w: %s: b%d reaches %d entries down", avm.ErrStack, s.r.fn.Name, s.b.ID, depth)
		case s.left[v] > 0:
			if depth == 0 {
				s.r.op("dup")
			} else {
				s.r.op("dig", strconv.Itoa(depth))
			}
			s.vs = append(s.vs, v)
		default:
			// Equal entries need no exchange.
			if slices.ContainsFunc(s.vs[at:], func(w *ir.Value) bool { return w != v }) {
				s.raise(depth)
			}
		}
	}
	s.vs = s.vs[:len(s.vs)-len(args)]
	return nil
}
