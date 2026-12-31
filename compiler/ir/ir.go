// Package ir defines TGIR, the ordered and typed form between source and AVM.
//
// A block runs its instructions in written order, so every trap, state access,
// budget read and log keeps its source position. Values are assigned once.
// Mutable source variables are explicit locals.
package ir

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// Type is a source-level type. Several types share one AVM kind.
type Type string

const (
	Uint    Type = "uint64"
	Bool    Type = "bool"
	Bytes   Type = "bytes"
	String  Type = "string"
	Address Type = "address"
	Cell    Type = "cell"
	Big     Type = "biguint"
	Legacy  Type = "legacyuint"

	// Group is a transaction by absolute position. The others are method
	// inputs that hold an already resolved address or ID.
	Group       Type = "group transaction" // no record can have this name
	Account     Type = "account"
	Application Type = "application"
	Asset       Type = "asset"
)

// Kind maps a type to its AVM stack kind.
func (t Type) Kind() avm.Kind {
	switch t {
	case Bool, Group, Application, Asset:
		return avm.Word
	case Cell:
		return avm.Any
	}
	if bits, _ := t.Number(); bits > 0 && bits <= 64 {
		return avm.Word
	}
	return avm.Bytes
}

// Number returns the bits of a fixed unsigned or fixed-point type, and the
// decimals of the latter. Any other type has no bits. Up to 64 bits a value is
// an AVM word below 2^bits, above it is a byte string of exactly bits/8 bytes.
// A fixed-point value is held as an integer, scaled by 10^decimals.
func (t Type) Number() (bits, decimals uint64) {
	if t == "byte" {
		return 8, 0
	}
	digits, ok := strings.CutPrefix(string(t), "uint")
	if !ok {
		if digits, ok = strings.CutPrefix(string(t), "ufixed"); !ok {
			return 0, 0
		}
		var places string
		digits, places, _ = strings.Cut(digits, "x")
		if decimals = canonical(places); decimals == 0 || decimals > 160 {
			return 0, 0
		}
	}
	if bits = canonical(digits); bits == 0 || bits%8 != 0 || bits > 512 {
		return 0, 0
	}
	return bits, decimals
}

// canonical reads a positive decimal number without leading zeros. It returns
// zero for anything else.
func canonical(s string) uint64 {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil || strconv.FormatUint(n, 10) != s {
		return 0
	}
	return n
}

// Const is a literal word or byte string.
type Const struct {
	Type Type
	Word uint64
	Data string
}

func (c Const) String() string {
	if c.Type.Kind() == avm.Word {
		return fmt.Sprint(c.Word)
	}
	return fmt.Sprintf("0x%x", c.Data)
}

// Value is the single result of one instruction or a block parameter.
type Value struct {
	ID   int
	Type Type
}

// Local is a mutable variable with a slot private to its function.
type Local struct {
	Name string
	Type Type
	Slot int
}

// Compiler operations that are not AVM mnemonics.
const (
	OpConst = "const" // literal
	OpGet   = "get"   // read a local
	OpSet   = "set"   // write a local
	OpCall  = "call"  // private function
	OpView  = "view"  // reinterpret a value without code
	OpCheck = "check" // require the AVM kind, and for an address the width, of the result type

	OpDefaultFee = "default fee" // keep the fee of an inner transaction, without code
	OpTrust      = "trust"       // a check left to the next consumer, which rejects the other kind itself
)

// Instr is one ordered operation.
type Instr struct {
	Op      string
	Imm     []string
	Args    []*Value
	Res     []*Value
	Const   Const
	Local   *Local
	Callee  *Func
	Span    avm.Span
	Message string
	Log     string // what an assertion logs before it fails, or empty
	Note    string
	Limit   bool // part of a check of an operand that byte math before AVM 14 does itself
	// Arg is the parameter that this binds before the body of a method runs, or
	// zero. Only the source map uses it.
	Arg avm.Span
}

// Exit classifies how a block ends.
type Exit byte

const (
	Open   Exit = iota // still under construction
	Jump               // To[0], passing Args to its parameters
	Branch             // Args[0] nonzero goes to To[0], otherwise To[1]
	Match              // Args[0] equal to Cases[i] goes to To[i], otherwise the last target
	Return             // leave a private function with Args
	Finish             // end the program with the result Args[0]
	Trap               // err
)

var exitNames = [...]string{"open", "jump", "branch", "match", "return", "finish", "trap"}

type Block struct {
	ID     int
	Params []*Value
	Code   []*Instr
	Exit   Exit
	Args   []*Value
	Cases  []Const
	To     []*Block
	Span   avm.Span
	Note   string
	Text   string // of a panic, which only the source map shows
	Log    string // what a panic logs before it fails, or empty
	Turns  uint64 // see avm.Ins
	Counts uint64
	Falls  bool
	Loop   avm.Span // in the source, if one without a constant bound starts here

	Several bool // a match with several values of the source for one target
}

// Func is an entry program or a private function.
type Func struct {
	Name    string
	Params  []*Local
	Results []Type
	Blocks  []*Block
	Slots   int // slots needed by all locals including parameters
	Entry   bool
	Signs   bool // an entry that runs in signature mode
	Staged  bool // an entry whose groups of inner transactions can grow in loops, so that no check follows them
	Loose   bool // an entry of Algorand Python: it may put operations for inner transactions where they fail, and checks operands of byte math
	Library bool // from a package that comes with the compiler
	Router  *Router
	Keep    []string // scratch slots that only operations of the source may use, on an entry
}

// Fixed has the parameters, by number, that the code of a private function does
// without, because every call would give them the same constant.
type Fixed map[*Func]map[int]Const

// Router describes the generated dispatch at the start of an entry, so that a
// pass can build another one. Every way out that is no body leads to Miss.
type Router struct {
	Routes []Route
	Miss   *Block
}

// Route is one method, or a bare route if it has no selector.
type Route struct {
	Selector string
	Args     int       // application arguments with the selector, or zero for any number
	Allowed  [2]uint64 // bits of the actions for a call and for a creation
	Body     *Block    // behind all checks of the route
}

// Live lists the local slots that each block may leave to a later one.
func (f *Func) Live() map[*Block]map[int]bool {
	in, out := map[*Block]map[int]bool{}, map[*Block]map[int]bool{}
	for changed := true; changed; {
		changed = false
		for i := len(f.Blocks) - 1; i >= 0; i-- {
			b := f.Blocks[i]
			live := map[int]bool{}
			for _, to := range b.To {
				maps.Copy(live, in[to])
			}
			out[b] = maps.Clone(live)
			for j := len(b.Code) - 1; j >= 0; j-- {
				switch x := b.Code[j]; x.Op {
				case OpSet:
					delete(live, x.Local.Slot)
				case OpGet:
					live[x.Local.Slot] = true
				}
			}
			// Sets only grow, so the size tells whether anything is new.
			changed = changed || len(live) != len(in[b])
			in[b] = live
		}
	}
	return out
}

// Cycles numbers the functions that entry reaches and that can call themselves.
// Those that call each other have the same number, which is not zero.
func Cycles(entry *Func) map[*Func]int {
	groups, index, low := map[*Func]int{}, map[*Func]int{}, map[*Func]int{}
	var open []*Func
	var visit func(*Func)
	visit = func(f *Func) {
		index[f], low[f] = len(index)+1, len(index)+1
		open = append(open, f)
		self := false
		for _, b := range f.Blocks {
			for _, in := range b.Code {
				if in.Op != OpCall {
					continue
				}
				if to := in.Callee; index[to] == 0 {
					visit(to)
					low[f] = min(low[f], low[to])
				} else if slices.Contains(open, to) {
					low[f], self = min(low[f], index[to]), self || to == f
				}
			}
		}
		if low[f] != index[f] {
			return
		}
		at := slices.Index(open, f)
		if len(open)-at > 1 || self {
			for _, g := range open[at:] {
				groups[g] = index[f]
			}
		}
		open = open[:at]
	}
	visit(entry)
	return groups
}

func names(vs []*Value) string {
	var s []string
	for _, v := range vs {
		s = append(s, fmt.Sprintf("v%d", v.ID))
	}
	return strings.Join(s, " ")
}

// String prints a stable listing for goldens and debugging.
func (f *Func) String() string {
	var out strings.Builder
	fmt.Fprintf(&out, "func %s(", f.Name)
	for i, p := range f.Params {
		if i > 0 {
			out.WriteString(", ")
		}
		fmt.Fprintf(&out, "%s.%d %s", p.Name, p.Slot, p.Type)
	}
	fmt.Fprintf(&out, ") %v\n", f.Results)
	for _, b := range f.Blocks {
		fmt.Fprintf(&out, "b%d:", b.ID)
		for _, p := range b.Params {
			fmt.Fprintf(&out, " v%d %s", p.ID, p.Type)
		}
		out.WriteByte('\n')
		for _, in := range b.Code {
			out.WriteString("  ")
			for i, r := range in.Res {
				if i > 0 {
					out.WriteString(", ")
				}
				fmt.Fprintf(&out, "v%d %s", r.ID, r.Type)
			}
			if len(in.Res) > 0 {
				out.WriteString(" = ")
			}
			words := []string{in.Op}
			switch in.Op {
			case OpConst:
				words = append(words, in.Const.String())
			case OpGet, OpSet:
				words = append(words, fmt.Sprintf("%s.%d", in.Local.Name, in.Local.Slot))
			case OpCall:
				words = append(words, in.Callee.Name)
			}
			words = append(words, in.Imm...)
			if len(in.Args) > 0 {
				words = append(words, names(in.Args))
			}
			if in.Log != "" {
				words = append(words, strconv.Quote(in.Log))
			}
			fmt.Fprintf(&out, "%s @%d:%d\n", strings.Join(words, " "), in.Span.Start, in.Span.End)
		}
		words := []string{exitNames[b.Exit]}
		if len(b.Args) > 0 {
			words = append(words, names(b.Args))
		}
		if b.Log != "" {
			words = append(words, strconv.Quote(b.Log))
		}
		for i, to := range b.To {
			if i < len(b.Cases) {
				words = append(words, b.Cases[i].String()+"=>")
			}
			words = append(words, fmt.Sprintf("b%d", to.ID))
		}
		fmt.Fprintf(&out, "  %s @%d:%d\n", strings.Join(words, " "), b.Span.Start, b.Span.End)
	}
	return out.String()
}
