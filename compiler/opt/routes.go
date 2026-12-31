package opt

import (
	"fmt"
	"slices"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// share returns an entry with the same routes that makes their checks once: the
// action, then the phase, then the selector together with the number of
// arguments. That is another order, but all these checks fail in the same way
// at the same position. prove.Routes compares both. The result is nil without
// a generated dispatch.
func share(f *ir.Func) *ir.Func {
	if f.Router == nil {
		return nil
	}
	at := f.Blocks[0]
	s := &sharer{Router: f.Router, span: at.Span, note: at.Note, made: map[string]*ir.Block{}}
	first := s.actions()
	reached := map[*ir.Block]bool{}
	var visit func(b *ir.Block)
	visit = func(b *ir.Block) {
		if !reached[b] {
			reached[b] = true
			for _, to := range b.To {
				visit(to)
			}
		}
	}
	visit(first)
	out := *f
	out.Blocks = []*ir.Block{first}
	for _, b := range append(s.blocks, f.Blocks...) {
		if reached[b] && b != first {
			out.Blocks = append(out.Blocks, b)
		}
	}
	return &out
}

type sharer struct {
	*ir.Router
	span   avm.Span
	note   string
	made   map[string]*ir.Block // by the routes that it chooses from
	blocks []*ir.Block
}

func (s *sharer) block(exit ir.Exit, to ...*ir.Block) *ir.Block {
	b := &ir.Block{Exit: exit, To: to, Span: s.span, Note: s.note}
	s.blocks = append(s.blocks, b)
	return b
}

func (s *sharer) op(b *ir.Block, name string, t ir.Type, imm []string, args ...*ir.Value) *ir.Value {
	in := &ir.Instr{Op: name, Imm: imm, Args: args, Span: s.span, Note: s.note}
	if t != "" {
		in.Res = []*ir.Value{{Type: t}}
	}
	b.Code = append(b.Code, in)
	return append(in.Res, nil)[0]
}

func (s *sharer) txn(b *ir.Block, field string) *ir.Value {
	return s.op(b, "txn", ir.Uint, []string{field})
}

// fork goes to yes if a field is not zero.
func (s *sharer) fork(field string, yes, no *ir.Block) *ir.Block {
	b := s.block(ir.Branch, yes, no)
	b.Args = []*ir.Value{s.txn(b, field)}
	return b
}

// actions lists every action up to the last one in use, so that the backend
// can take a switch.
func (s *sharer) actions() *ir.Block {
	var to []*ir.Block
	used := 0
	for action := range 6 {
		var sets [2][]int // the routes for a call and for a creation
		for i, r := range s.Routes {
			for phase, mask := range r.Allowed {
				if mask>>action&1 != 0 {
					sets[phase] = append(sets[phase], i)
				}
			}
		}
		if len(sets[0])+len(sets[1]) == 0 {
			to = append(to, s.Miss)
			continue
		}
		to, used = append(to, s.phases(sets)), action+1
	}
	if used == 1 {
		return s.fork("OnCompletion", s.Miss, to[0])
	}
	b := s.block(ir.Match, append(to[:used:used], s.Miss)...)
	for action := range used {
		b.Cases = append(b.Cases, ir.Const{Type: ir.Uint, Word: uint64(action)})
	}
	b.Args = []*ir.Value{s.txn(b, "OnCompletion")}
	return b
}

// phases tells a creation from a call and a bare call from a method. At most
// one bare route fits each.
func (s *sharer) phases(sets [2][]int) *ir.Block {
	key := fmt.Sprint(sets)
	if s.made[key] != nil {
		return s.made[key]
	}
	bare, methods := [2]*ir.Block{s.Miss, s.Miss}, [2]*ir.Block{}
	for phase, set := range sets {
		methods[phase] = s.methods(slices.DeleteFunc(set, func(i int) bool {
			if s.Routes[i].Selector != "" {
				return false
			}
			bare[phase] = s.Routes[i].Body
			return true
		}))
	}
	split := func(call, create *ir.Block) *ir.Block {
		if call == create {
			return call
		}
		return s.fork("ApplicationID", call, create)
	}
	count := func(some, none *ir.Block) *ir.Block {
		if some == none || none == s.Miss && none.Exit == ir.Trap && some != s.Miss {
			return some // reading the selector would fail
		}
		return s.fork("NumAppArgs", some, none)
	}
	if bare[0] == bare[1] {
		s.made[key] = count(split(methods[0], methods[1]), bare[0])
	} else {
		s.made[key] = split(count(methods[0], bare[0]), count(methods[1], bare[1]))
	}
	return s.made[key]
}

// methods matches the selector. If all misses fail like a wrong number of
// arguments, that number becomes a fifth byte of the selector.
func (s *sharer) methods(set []int) *ir.Block {
	if len(set) == 0 {
		return s.Miss
	}
	key := fmt.Sprint(set)
	if s.made[key] != nil {
		return s.made[key]
	}
	b := s.block(ir.Match)
	s.made[key] = b
	subject := s.op(b, "txna", ir.Bytes, []string{"ApplicationArgs", "0"})
	joined := s.Miss.Exit == ir.Trap && len(set) > 1 && !slices.ContainsFunc(set, func(i int) bool { return s.Routes[i].Args == 0 })
	if joined {
		count := s.op(b, "itob", ir.Bytes, nil, s.txn(b, "NumAppArgs"))
		count = s.op(b, "extract", ir.Bytes, []string{"7", "1"}, count)
		subject = s.op(b, "concat", ir.Bytes, nil, subject, count)
	}
	for _, i := range set {
		r := s.Routes[i]
		c, to := r.Selector, r.Body
		if joined {
			c += string(rune(r.Args))
		} else if r.Args > 0 {
			to = s.counted(r)
		}
		b.Cases, b.To = append(b.Cases, ir.Const{Type: ir.Bytes, Data: c}), append(b.To, to)
	}
	b.Args, b.To = []*ir.Value{subject}, append(b.To, s.Miss)
	return b
}

func (s *sharer) counted(r ir.Route) *ir.Block {
	key := "args " + r.Selector
	if s.made[key] == nil {
		b := s.block(ir.Jump, r.Body)
		n := &ir.Instr{Op: ir.OpConst, Const: ir.Const{Type: ir.Uint, Word: uint64(r.Args)}, Res: []*ir.Value{{Type: ir.Uint}}, Span: s.span, Note: s.note}
		got := s.txn(b, "NumAppArgs")
		b.Code = append(b.Code, n)
		s.op(b, "assert", "", nil, s.op(b, "==", ir.Bool, nil, got, n.Res[0]))
		s.made[key] = b
	}
	return s.made[key]
}
