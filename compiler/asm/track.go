package asm

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// kind is what the assembler knows about a value: bytes with their least and
// greatest length, a number with its bounds, or nothing for avm.Any.
type kind struct {
	of     avm.Kind
	lo, hi uint64
}

var (
	unknown  = kind{of: avm.Any}
	number   = kind{avm.Word, 0, math.MaxUint64}
	anyBytes = kind{avm.Bytes, 0, maxBytes}
	truth    = kind{avm.Word, 0, 1}
)

// documented reads a type of the instruction tables.
func documented(name string) kind {
	switch name {
	case "", "any":
		return unknown
	case "uint64":
		return number
	case "bool":
		return truth
	case "[]byte":
		return anyBytes
	case "address":
		return kind{avm.Bytes, 32, 32}
	case "boxName":
		return kind{avm.Bytes, 1, 64}
	case "stateKey", "bigint":
		return kind{avm.Bytes, 0, 64}
	}
	var n uint64
	if _, err := fmt.Sscanf(name, "[%d]byte", &n); err != nil {
		panic("unknown type " + name)
	}
	return kind{avm.Bytes, n, n}
}

func (k kind) String() string {
	span := fmt.Sprintf("%d to %d", k.lo, k.hi)
	if k.lo == k.hi {
		span = strconv.FormatUint(k.lo, 10)
	}
	switch {
	case k.of == avm.Any:
		return "any value"
	case k == number:
		return "a number"
	case k == anyBytes:
		return "bytes"
	case k.of == avm.Word:
		return "the number " + span
	}
	return span + " bytes"
}

// fits reports whether a value of type got can be one of type k.
func (k kind) fits(got kind) bool {
	return k.of == avm.Any || got.of == avm.Any || k.of == got.of && k.lo <= got.hi && got.lo <= k.hi
}

// exactly returns the slot that a number names, if only one is possible.
func (k kind) exactly() (uint64, bool) {
	return k.lo, k.of == avm.Word && k.lo == k.hi && k.lo < 256
}

// leaves reports whether the next line is not the next step.
func leaves(op string) bool { return op == "b" || op == "return" || op == "err" || op == "retsub" }

// or is the type of a value that has one of two types.
func (k kind) or(other kind) kind {
	if k.of != other.of {
		return unknown
	}
	return kind{k.of, min(k.lo, other.lo), max(k.hi, other.hi)}
}

// tracker follows the types on the stack and in scratch space from line to
// line, as the reference assembler does with its pragma typetrack. It knows
// nothing at a label that the line before cannot reach and after a call. It
// ignores that a label can also be reached from elsewhere, so it refuses some
// programs that could run. Those need #pragma typetrack false.
type tracker struct {
	off   bool
	dead  bool // the line before never continues here
	open  bool // unknown values can lie below the stack
	stack []kind
	frame int // height of the stack at proto, or negative outside a known routine
	slots [256]kind
}

func newTracker() *tracker {
	t := &tracker{frame: -1}
	for i := range t.slots {
		t.slots[i] = kind{of: avm.Word}
	}
	return t
}

// forget drops everything known.
func (t *tracker) forget() {
	t.open, t.stack, t.frame = true, nil, -1
	for i := range t.slots {
		t.slots[i] = unknown
	}
}

func (t *tracker) set(on bool) {
	if on && t.off {
		t.forget()
		t.dead = false
	}
	t.off = !on
}

func (t *tracker) label() {
	if t.dead {
		t.forget()
		t.dead = false
	}
}

// peek is the type of the value below i others.
func (t *tracker) peek(i int) kind {
	if i < len(t.stack) {
		return t.stack[len(t.stack)-1-i]
	}
	return unknown
}

func (t *tracker) pop(n int)          { t.stack = t.stack[:max(0, len(t.stack)-n)] }
func (t *tracker) push(kinds ...kind) { t.stack = append(t.stack, kinds...) }

// step checks one instruction and applies its effect. Values are the constants
// that it pushes, if it is one of the pseudo-instructions for constants.
func (t *tracker) step(op *avm.Op, imm []string, values ...kind) error {
	if t.off {
		t.dead = leaves(op.Name) || t.dead && op.Name != "callsub"
		return nil
	}
	n := 0 // the first number
	if len(imm) > 0 {
		n, _ = strconv.Atoi(imm[0])
	}
	switch {
	case op.Name == "proto":
		return t.proto(n)
	case op.Name == "bury" && n == 0:
		return errors.New("bury 0 always fails")
	case op.Name == "callsub" && t.dead: // the routine is taken to return here
		t.forget()
		t.dead = false
		return nil
	case t.dead:
		if t.frame >= 0 && strings.HasPrefix(op.Name, "frame_") {
			_, err := t.slot(n)
			return err
		}
		return nil
	}
	need := func(count int) error {
		if !t.open && len(t.stack) < count {
			return fmt.Errorf("%s needs %d values on the stack, which has %d", strings.Join(append([]string{op.Name}, imm...), " "), count, len(t.stack))
		}
		return nil
	}
	in := make([]kind, len(op.Operands))
	for i, name := range op.Operands {
		in[i] = documented(name)
	}
	out := make([]kind, len(op.Results))
	for i, name := range op.Results {
		out[i] = documented(name)
	}
	field, known := op.Field(imm)
	if known && field != 0 {
		if k := documented(op.Type(imm)); op.Name == "itxn_field" {
			in[0] = k
		} else if k != unknown && len(out) > 0 {
			out[0] = k
		}
	}
	if op.Name == "falcon_verify" || op.Name == "mldsa_verify" { // their types do not have the lengths
		for i := range in {
			if l, ok := op.Lengths(imm, i); ok {
				in[i] = kind{avm.Bytes, l.Least, l.Most}
			}
		}
	}
	if op.Name == "bzero" {
		in[0].hi = maxBytes
	}
	switch op.Name {
	case "frame_dig":
		if t.frame < 0 {
			t.push(unknown)
			return nil
		}
		at, err := t.slot(n)
		if err == nil {
			t.push(t.stack[at])
		}
		return err
	case "frame_bury":
		if err := need(1); err != nil {
			return err
		}
		top := t.peek(0)
		t.pop(1)
		if t.frame < 0 { // it can replace any value
			for i, k := range t.stack {
				if k != top {
					t.stack[i] = unknown
				}
			}
			return nil
		}
		at, err := t.slot(n)
		if err == nil {
			t.stack[at] = top
		}
		return err
	case "dig", "uncover", "cover", "bury":
		return t.move(op.Name, n, need)
	case "dupn", "popn":
		if op.Name == "popn" {
			err := need(n)
			t.pop(n)
			return err
		}
		if err := need(1); err != nil {
			return err
		}
		if len(t.stack) > 0 {
			t.push(slices.Repeat([]kind{t.peek(0)}, n)...)
		}
		return nil
	case "match":
		if err := need(len(imm) + 1); err != nil {
			return err
		}
		t.pop(len(imm) + 1)
		return nil
	}
	if err := need(len(in)); err != nil {
		return err
	}
	args := make([]kind, len(in))
	for i := range args {
		args[i] = t.peek(len(args) - 1 - i)
	}
	if op.Name == "==" || op.Name == "!=" { // of one kind, whatever it is
		for i := range in {
			switch args[1-i].of {
			case avm.Word:
				in[i] = number
			case avm.Bytes:
				in[i] = anyBytes
			}
		}
	}
	for i := range in {
		if !in[i].fits(args[i]) {
			return fmt.Errorf("%s wants %v as operand %d, got %v", strings.Join(append([]string{op.Name}, imm...), " "), in[i], i+1, args[i])
		}
	}
	switch op.Name {
	case "dup", "dup2":
		out = append(args, args...)
	case "swap":
		out = []kind{args[1], args[0]}
	case "select":
		out[0] = args[0].or(args[1])
	case "setbit":
		out[0] = args[0]
	case "pushints", "pushbytess":
		out = make([]kind, len(imm))
		for i := range out {
			out[i] = number
			if op.Name == "pushbytess" {
				out[i] = anyBytes
			}
		}
	case "load":
		out[0] = t.slots[n]
	case "store":
		if len(t.stack) > 0 { // the node overlooks the write of a value that it does not know at all
			t.slots[n] = args[0]
		}
	case "loads":
		if at, ok := args[0].exactly(); ok {
			out[0] = t.slots[at]
			break
		}
		out[0] = t.slots[0]
		for _, k := range t.slots {
			if k != out[0] {
				out[0] = unknown
			}
		}
	case "stores":
		if len(t.stack) == 0 { // as for store
			break
		}
		if at, ok := args[0].exactly(); ok {
			t.slots[at] = args[1]
			break
		}
		for i, old := range t.slots {
			t.slots[i] = old.or(args[1])
		}
	case "callsub":
		t.forget()
	}
	if t.dead = leaves(op.Name); t.dead {
		t.stack = nil
		return nil
	}
	if len(values) > 0 {
		out = values
	}
	t.pop(len(in))
	t.push(out...)
	return nil
}

// proto starts a routine, so nothing can be known in front of it.
func (t *tracker) proto(args int) error {
	if !t.open || len(t.stack) > 0 {
		return errors.New("proto must follow a label that only callsub reaches")
	}
	t.frame, t.stack = args, slices.Repeat([]kind{unknown}, args)
	return nil
}

// slot is the place of a value that is n above the start of the frame.
func (t *tracker) slot(n int) (int, error) {
	switch at := t.frame + n; {
	case at < 0:
		return 0, fmt.Errorf("the routine has %d arguments, so there is no %d", t.frame, n)
	case at >= len(t.stack):
		return 0, fmt.Errorf("%d is above the stack of the routine", n)
	default:
		return at, nil
	}
}

// move carries out the instructions that reach n values deep. Where that is
// below everything known, only the height stays known, except after bury.
func (t *tracker) move(name string, n int, need func(int) error) error {
	if err := need(n + 1); err != nil {
		return err
	}
	at := len(t.stack) - 1 - n
	if at < 0 && name != "bury" {
		t.stack, at = slices.Repeat([]kind{unknown}, n+1), 0
	}
	top := t.peek(0)
	switch name {
	case "dig":
		t.push(t.stack[at])
	case "uncover":
		k := t.stack[at]
		t.stack = append(slices.Delete(t.stack, at, at+1), k)
	case "cover":
		t.pop(1)
		t.stack = slices.Insert(t.stack, at, top)
	case "bury":
		if at >= 0 {
			t.stack[at] = top
		}
		t.pop(1)
	}
	return nil
}
