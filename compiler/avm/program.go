package avm

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Span is a half-open byte range in the source unit.
type Span struct{ Start, End int }

// Ins is one instruction, or a label definition when Label is set.
type Ins struct {
	Label   string
	Op      string
	Imm     []string
	Span    Span
	Message string // source-map note of an assertion, never emitted as code
	Note    string // synthetic role such as dispatch or decode
	Origin  any    // identity of the operation that needed this instruction
	Turns   uint64 // at the label of a loop: most turns that begin for each entry, zero if unknown
	// Counts says that the code up to the next branch compares an index with a
	// limit, by < or >, and that each turn begins with an index below the limit
	// and raises it by this much. Zero if the loop has no such index.
	Counts uint64
	// Falls says that the loop starts with the test of a word that each turn
	// lowers by at least one, and no turn begins at zero. The word that the loop
	// is entered with is then a bound as well.
	Falls bool
	// Fail is set at a jump to a logged failure, and at the start of one that has
	// no jump in front of it. It says for which place in the source this is.
	Fail *Fail
	// Places has every such place, in the order of the source, at the
	// instructions of a logged failure that several places share.
	Places []Span
}

// Fail is one place in the source that logs an error and fails. All places
// with the same error can share the instructions that do it. They need nothing
// from the stack, so paths with different stacks can lead to them.
type Fail struct {
	Span    Span
	Message string // for the source map
	Log     string // what goes on the chain
}

// Fails reports whether an instruction leaves for a logged failure. A
// conditional jump does so on one of its two ways.
func (in Ins) Fails() bool {
	return in.Fail != nil && (in.Op == "b" || in.Op == "bz" || in.Op == "bnz")
}

// Unbounded marks the start of a loop whose turns nobody counts. Zero would not
// do: a loop that a bounded one shares its start with must be seen as one, also
// by a third that takes over the start of both.
const Unbounded = math.MaxUint64

// Rounds counts the numbers from low on that are below high, in steps of by.
func Rounds(low, high, by uint64) uint64 {
	if low >= high {
		return 0
	}
	return (high-low-1)/by + 1
}

// Header is the number of lines before the first instruction of a listing.
const Header = 3

// Text prints a complete listing with the version and the salt policy. The
// assembler's type hints are off, since they refuse legal programs that always
// trap or read a field of a missing asset as integer zero. Check replaces them.
func (t *Target) Text(code []Ins) string {
	var out strings.Builder
	fmt.Fprintf(&out, "#pragma version %d\n#pragma autosalt false\n#pragma typetrack false\n", t.Version)
	for _, in := range code {
		if in.Label != "" {
			out.WriteString(in.Label + ":\n")
			continue
		}
		out.WriteString(in.Op)
		for _, imm := range t.Ops[in.Op].written(in.Imm) {
			if HoleSize(imm) > 0 {
				imm, _, _ = strings.Cut(imm, "/")
			}
			out.WriteString(" " + imm)
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// Signature gives the stack effect that a subroutine promises to its callers.
type Signature struct{ In, Out []Kind }

const maxStack = MaxStack

// ErrStack reports a program that can exceed the evaluation stack.
var ErrStack = errors.New("more than 1000 stack entries")

type checker struct {
	code   []Ins
	labels map[string]int
	subs   map[string]Signature
	depth  map[string]int
	mode   Mode
}

// Check verifies an application program, see CheckMode.
func Check(code []Ins, subs map[string]Signature) error { return CheckMode(AppMode, code, subs) }

// CheckMode verifies that the mode allows every instruction, operand kinds,
// stack heights and every branch target without using any knowledge from the
// code generator except subroutine signatures.
func CheckMode(mode Mode, code []Ins, subs map[string]Signature) error {
	c := checker{mode: mode, code: code, labels: map[string]int{}, subs: subs, depth: map[string]int{}}
	for i, in := range code {
		if in.Label == "" {
			continue
		}
		if _, dup := c.labels[in.Label]; dup {
			return fmt.Errorf("duplicate label %s", in.Label)
		}
		c.labels[in.Label] = i
	}
	if len(code) == 0 {
		return nil
	}
	peak, err := c.walk(0, nil, nil)
	if err == nil && peak > maxStack {
		err = fmt.Errorf("%w: %d needed", ErrStack, peak)
	}
	return err
}

func accepts(want, got Kind) bool { return want == Any || got == Any || want == got }

// walk visits every path of one routine. A nil signature marks the main body.
func (c *checker) walk(start int, stack []Kind, sig *Signature) (int, error) {
	seen := map[int][]Kind{}
	peak := len(stack)
	type state struct {
		pc    int
		stack []Kind
	}
	todo := []state{{start, stack}}
	for len(todo) > 0 {
		s := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		pc, st := s.pc, append([]Kind(nil), s.stack...)
		fail := func(format string, args ...any) error {
			return fmt.Errorf("instruction %d %s: %s", pc, c.code[pc].Op, fmt.Sprintf(format, args...))
		}
		for {
			if pc >= len(c.code) {
				return 0, fmt.Errorf("execution runs past the last instruction")
			}
			if old, ok := seen[pc]; ok {
				if len(old) != len(st) {
					return 0, fail("stack height %d joins %d", len(st), len(old))
				}
				changed := false
				for i := range old {
					if old[i] != st[i] && old[i] != Any {
						changed = true
						st[i] = Any
					} else {
						st[i] = old[i]
					}
				}
				if !changed {
					break
				}
			}
			seen[pc] = append([]Kind(nil), st...)
			in := c.code[pc]
			if in.Label != "" {
				pc++
				continue
			}
			op := Ops[in.Op]
			if op == nil || !op.Allows(c.mode, in.Imm) {
				return 0, fail("not available")
			}
			pop := func(want Kind) (Kind, error) {
				if len(st) == 0 {
					return 0, fail("empty stack")
				}
				got := st[len(st)-1]
				st = st[:len(st)-1]
				if !accepts(want, got) {
					return 0, fail("want %c, got %c", want, got)
				}
				return got, nil
			}
			target := func(name string) (int, error) {
				at, ok := c.labels[name]
				if !ok {
					return 0, fail("missing target %s", name)
				}
				return at, nil
			}
			number := func(i int) (int, error) {
				if i >= len(in.Imm) {
					return 0, fail("missing immediate")
				}
				n, err := strconv.Atoi(in.Imm[i])
				if err != nil || n < 0 || n > 255 {
					return 0, fail("bad immediate %s", in.Imm[i])
				}
				return n, nil
			}
			ended := false
			switch in.Op {
			case "dup":
				k, err := pop(Any)
				if err != nil {
					return 0, err
				}
				st = append(st, k, k)
			case "dup2":
				b, err := pop(Any)
				if err != nil {
					return 0, err
				}
				a, err := pop(Any)
				if err != nil {
					return 0, err
				}
				st = append(st, a, b, a, b)
			case "swap":
				b, err := pop(Any)
				if err != nil {
					return 0, err
				}
				a, err := pop(Any)
				if err != nil {
					return 0, err
				}
				st = append(st, b, a)
			case "bury":
				n, err := number(0)
				if err != nil {
					return 0, err
				}
				k, err := pop(Any)
				if err != nil {
					return 0, err
				}
				if n == 0 || n > len(st) {
					return 0, fail("depth %d", n)
				}
				st[len(st)-n] = k
			case "dig", "uncover", "cover":
				n, err := number(0)
				if err != nil {
					return 0, err
				}
				if n >= len(st) {
					return 0, fail("depth %d", n)
				}
				at := len(st) - 1 - n
				k := st[at]
				switch in.Op {
				case "uncover":
					st = append(slices.Delete(st, at, at+1), k)
				case "cover":
					k, st = st[len(st)-1], st[:len(st)-1]
					st = slices.Insert(st, at, k)
				default:
					st = append(st, k)
				}
			case "dupn", "popn":
				n, err := number(0)
				if err != nil {
					return 0, err
				}
				if in.Op == "popn" {
					if n > len(st) {
						return 0, fail("depth %d", n)
					}
					st = st[:len(st)-n]
					break
				}
				k, err := pop(Any)
				if err != nil {
					return 0, err
				}
				st = append(st, slices.Repeat([]Kind{k}, n+1)...)
			case "proto", "frame_dig", "frame_bury":
				// The compiler emits none of these, and the table does not say what
				// they do to the stack.
				return 0, fail("not checked")
			case "pushints", "pushbytess":
				k := Word
				if in.Op == "pushbytess" {
					k = Bytes
				}
				for range in.Imm {
					st = append(st, k)
				}
			case "match", "switch":
				if len(in.Imm) > MaxLabels {
					return 0, fail("%d labels", len(in.Imm))
				}
				k, err := pop(op.In[0])
				if err != nil {
					return 0, err
				}
				for range in.Imm {
					if in.Op == "switch" {
						break
					}
					if _, err := pop(k); err != nil {
						return 0, err
					}
				}
				for _, name := range in.Imm {
					at, err := target(name)
					if err != nil {
						return 0, err
					}
					todo = append(todo, state{at, append([]Kind(nil), st...)})
				}
			case "callsub":
				at, err := target(in.Imm[0])
				if err != nil {
					return 0, err
				}
				sub, ok := c.subs[in.Imm[0]]
				if !ok {
					return 0, fail("unknown subroutine")
				}
				for i := len(sub.In) - 1; i >= 0; i-- {
					if _, err := pop(sub.In[i]); err != nil {
						return 0, err
					}
				}
				if _, done := c.depth[in.Imm[0]]; !done {
					c.depth[in.Imm[0]] = 0 // how often a function calls itself is not known
					inner, err := c.walk(at, sub.In, &sub)
					if err != nil {
						return 0, fmt.Errorf("%s: %w", in.Imm[0], err)
					}
					c.depth[in.Imm[0]] = inner
				}
				if n := len(st) + c.depth[in.Imm[0]]; n > peak {
					peak = n
				}
				st = append(st, sub.Out...)
			case "retsub":
				if sig == nil || len(st) != len(sig.Out) {
					return 0, fail("wrong result count")
				}
				for i, k := range sig.Out {
					if !accepts(k, st[i]) {
						return 0, fail("result %d has kind %c", i, st[i])
					}
				}
				ended = true
			case "b", "bz", "bnz":
				if in.Op != "b" {
					if _, err := pop(Word); err != nil {
						return 0, err
					}
				}
				at, err := target(in.Imm[0])
				if err != nil {
					return 0, err
				}
				if ended = in.Op == "b"; !in.Fails() {
					todo = append(todo, state{at, append([]Kind(nil), st...)})
					break
				}
				// It must do without what is on the stack.
				if _, done := c.depth[in.Imm[0]]; !done {
					if c.depth[in.Imm[0]], err = c.walk(at, nil, nil); err != nil {
						return 0, fmt.Errorf("%s: %w", in.Imm[0], err)
					}
				}
				peak = max(peak, len(st)+c.depth[in.Imm[0]])
			default:
				args, out := op.In, op.Out
				if len(op.Fields) > 0 {
					if len(in.Imm) == 0 {
						return 0, fail("missing field")
					}
					k, ok := op.Field(in.Imm)
					if !ok {
						return 0, fail("unknown field %v", in.Imm)
					}
					if in.Op == "itxn_field" {
						args = []Kind{k}
					} else if len(out) > 0 {
						out = append([]Kind{k}, out[1:]...)
					}
				}
				for i := len(args) - 1; i >= 0; i-- {
					if _, err := pop(args[i]); err != nil {
						return 0, err
					}
				}
				st = append(st, out...)
				ended = in.Op == "return" || in.Op == "err"
			}
			if len(st) > peak {
				peak = len(st)
			}
			if ended {
				break
			}
			pc++
		}
	}
	return peak, nil
}
