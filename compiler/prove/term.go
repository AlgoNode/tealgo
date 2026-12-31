package prove

import (
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// term is a run-time value written as the operations that produce it. Equal
// terms have equal numbers.
type term int

type node struct {
	op     string // operation with immediates, or a constant's text
	args   []term
	kind   avm.Kind
	flag   bool         // always zero or one
	word   *uint64      // value of a constant word
	fixed  bool         // a constant of either kind
	places map[int]bool // where unknown values below this term arose
}

type terms struct {
	list []node
	ids  map[string]term
}

func (t *terms) add(n node) term {
	key := fmt.Sprintf("%s %c %v", n.op, n.kind, n.args)
	if id, ok := t.ids[key]; ok {
		return id
	}
	if n.places == nil {
		for _, a := range n.args {
			for p := range t.list[a].places {
				if n.places == nil {
					n.places = map[int]bool{}
				}
				n.places[p] = true
			}
		}
	}
	t.list = append(t.list, n)
	t.ids[key] = term(len(t.list) - 1)
	return t.ids[key]
}

func (t *terms) constant(kind avm.Kind, text string) term {
	if avm.HoleSize(text) > 0 { // the term of its operation in the source
		return t.add(node{op: avm.Hole + " " + text + ".0", kind: avm.Bytes})
	}
	n := node{op: text, kind: kind, fixed: true}
	if kind == avm.Word {
		w, _ := strconv.ParseUint(text, 10, 64)
		n.word, n.flag = &w, w < 2
	}
	return t.add(n)
}

// plain reports whether a constant is written in the one form that ir.Const has
// for its value. Then two constants differ exactly when their texts do.
func plain(kind avm.Kind, text string) bool {
	if kind == avm.Word {
		w, err := strconv.ParseUint(text, 10, 64)
		return err == nil && strconv.FormatUint(w, 10) == text
	}
	if avm.HoleSize(text) > 0 {
		return true
	}
	digits, ok := strings.CutPrefix(text, "0x")
	b, err := hex.DecodeString(digits)
	return ok && err == nil && hex.EncodeToString(b) == digits
}

func (t *terms) number(w uint64) term { return t.constant(avm.Word, strconv.FormatUint(w, 10)) }

// unknown is a value that a place produces, such as a state read or a merge.
func (t *terms) unknown(place int, name string, kind avm.Kind, flag bool) term {
	return t.add(node{op: fmt.Sprintf("?%d %s", place, name), kind: kind, flag: flag, places: map[int]bool{place: true}})
}

func (t *terms) is(a term, word uint64) bool {
	w := t.list[a].word
	return w != nil && *w == word
}

var flags = map[string]bool{"!": true, "==": true, "!=": true, ">": true, ">=": true, "<": true, "<=": true, "&&": true, "||": true, "b==": true, "b<": true, "b<=": true}
var commutes = map[string]bool{"+": true, "*": true, "&": true, "|": true, "^": true, "&&": true, "||": true, "==": true,
	"b+": true, "b*": true, "b&": true, "b|": true, "b^": true, "b==": true, "addw": true, "mulw": true}
var turned = map[string]string{">": "<", ">=": "<=", "b>": "b<", "b>=": "b<="}

// normal rewrites one operation into the form that both sides share.
func (t *terms) normal(op string, imm []string, args []term) (string, []string, []term, bool) {
	args = slices.Clone(args)
	not := op == "!=" || op == "b!="
	if not {
		op = op[:len(op)-2] + "=="
	}
	if o := turned[op]; o != "" {
		op = o
		slices.Reverse(args)
	}
	if commutes[op] {
		slices.Sort(args)
	}
	number := func(s string) term {
		n, _ := strconv.ParseUint(s, 10, 64)
		return t.number(n)
	}
	if op == "substring" {
		op, args = "substring3", []term{args[0], number(imm[0]), number(imm[1])}
	}
	if op == "substring3" {
		// Constant bounds in order fail exactly like a start and a length.
		if from, to := t.list[args[1]].word, t.list[args[2]].word; from != nil && to != nil && *from <= *to {
			op, args = "extract3", []term{args[0], args[1], t.number(*to - *from)}
		}
		return op, nil, args, not
	}
	switch {
	case op == "extract" && imm[1] == "0":
		return "substring3", nil, []term{args[0], number(imm[0]), t.pure("len", nil, args)[0]}, not
	case op == "extract":
		return "extract3", nil, []term{args[0], number(imm[0]), number(imm[1])}, not
	case op == "replace2":
		return "replace3", nil, []term{args[0], number(imm[0]), args[1]}, not
	case op == "txna":
		return "txnas", imm[:1], []term{number(imm[1])}, not
	}
	return op, imm, args, not
}

// fold computes an operation on constant words.
func (t *terms) fold(op string, args []term) (term, bool) {
	var words []uint64
	for _, a := range args {
		w := t.list[a].word
		if w == nil {
			return 0, false
		}
		words = append(words, *w)
	}
	w, ok := ir.Fold(op, words)
	return t.number(w), ok
}

// pure builds the results of an operation that cannot fail.
func (t *terms) pure(op string, imm []string, args []term) []term {
	if w, ok := t.fold(op, args); ok {
		return []term{w}
	}
	if (op == "==" || op == "!=") && t.list[args[0]].fixed && t.list[args[1]].fixed {
		// Two constants are equal exactly when they are one term, see plain.
		if (args[0] == args[1]) == (op == "==") {
			return []term{t.number(1)}
		}
		return []term{t.number(0)}
	}
	return t.build(op, imm, args)
}

// build does the same without looking at constants.
func (t *terms) build(op string, imm []string, args []term) []term {
	name, imm, args, not := t.normal(op, imm, args)
	var out []term
	switch {
	case name == "==" && t.is(args[0], 0):
		out = []term{t.not(args[1])}
	case name == "==" && t.is(args[1], 0):
		out = []term{t.not(args[0])}
	case name == "<" && t.is(args[0], 0): // positive
		out = []term{t.not(t.not(args[1]))}
	case name == "!":
		out = []term{t.not(args[0])}
	default:
		spec := avm.Ops[name]
		text := strings.Join(append([]string{name}, imm...), " ")
		for i, k := range spec.Out {
			if i == 0 && len(imm) > 0 && spec.Fields[imm[0]] != 0 {
				k = spec.Fields[imm[0]]
			}
			if name == "select" && t.list[args[0]].kind == t.list[args[1]].kind {
				k = t.list[args[0]].kind // it is one of the two
			}
			out = append(out, t.add(node{op: fmt.Sprintf("%s.%d", text, i), args: args, kind: k, flag: flags[name]}))
		}
	}
	if not {
		out[0] = t.not(out[0])
	}
	return out
}

func (t *terms) not(a term) term {
	n := t.list[a]
	if n.word != nil {
		w, _ := ir.Fold("!", []uint64{*n.word})
		return t.number(w)
	}
	if n.op == "!" && t.list[n.args[0]].flag {
		return n.args[0]
	}
	return t.add(node{op: "!", args: []term{a}, kind: avm.Word, flag: true})
}

// truth strips negations. The result is nonzero when a is, or when it is not.
func (t *terms) truth(a term) (base term, same bool) {
	for same = true; t.list[a].op == "!"; same = !same {
		a = t.list[a].args[0]
	}
	return a, same
}
