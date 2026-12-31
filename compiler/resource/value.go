// Package resource proves how much a finished program can use at most. It
// follows the instructions that are shipped, not the source or the IR, so it
// stays correct whatever an optimizer did. The only facts it takes from the
// compiler are how often a loop can turn and where code came from.
package resource

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// value is what holds for a stack entry or scratch slot on every path. A value
// of kind Any can be a word within lo and hi or bytes within min and max.
type value struct {
	kind     avm.Kind
	lo, hi   uint64
	min, max int
	data     string // known leading bytes
	bits     int    // one more than the most bits without leading zeros, if known
	count    int    // one more than the most that the first two bytes say, if known
	lean     bool   // bytes without leading zeros
	id       int    // entries with the same nonzero id hold the same value
	from     string // field it was read from
	test     *test
}

// test says how a word was computed, so that a branch on it teaches something
// about its operands.
type test struct {
	op    string
	a, b  value
	depth int
}

func word(lo, hi uint64) value { return value{kind: avm.Word, lo: lo, hi: hi} }
func number(n uint64) value    { return word(n, n) }
func text(s string) value {
	return value{kind: avm.Bytes, min: len(s), max: len(s), data: s}
}
func blob(low, high int) value { return value{kind: avm.Bytes, min: min(low, high), max: high} }
func anything(high int) value  { return value{kind: avm.Any, hi: math.MaxUint64, max: high} }

func (v value) known() bool { return v.kind == avm.Bytes && v.min == v.max && len(v.data) == v.max }
func (v value) fixed() bool { return v.kind == avm.Word && v.lo == v.hi }
func (v value) size() avm.Size {
	return avm.Size{Min: v.min, Max: v.max, Data: v.data, Known: v.known()}
}

func (v value) key(out *strings.Builder) {
	fmt.Fprintf(out, "%c%d,%d,%d,%d,%q,%d,%d,%t,%d,%s", v.kind, v.lo, v.hi, v.min, v.max, v.data, v.bits, v.count, v.lean, v.id, v.from)
	if v.test != nil {
		out.WriteString("(" + v.test.op)
		v.test.a.key(out)
		v.test.b.key(out)
		out.WriteByte(')')
	}
	out.WriteByte(';')
}

func same(a, b value) bool {
	x, y := a.test, b.test
	a.test, b.test = nil, nil
	return a == b && (x == y || x != nil && y != nil && x.op == y.op && same(x.a, y.a) && same(x.b, y.b))
}

// join covers both values. Widening jumps to the end of a range that still
// grows, so that loops settle.
func join(a, b value, widen bool) value {
	if same(a, b) {
		return a
	}
	out := a
	if a.kind != b.kind {
		out.kind = avm.Any
		if a.kind == avm.Word { // the word has no bytes to compare
			out.min, out.max, out.data = b.min, b.max, b.data
		} else if a.kind == avm.Bytes {
			out.lo, out.hi = b.lo, b.hi
		}
	}
	if b.kind != avm.Word && a.kind != avm.Word {
		n := 0
		for n < min(len(a.data), len(b.data)) && a.data[n] == b.data[n] {
			n++
		}
		out.min, out.max, out.data = min(a.min, b.min), max(a.max, b.max), a.data[:n]
		if widen && out.min < a.min {
			out.min = 0
		}
		if widen && out.max > a.max {
			out.max = avm.MaxValue
		}
		if widen && n < len(a.data) {
			out.data = ""
		}
	}
	if b.kind != avm.Bytes && a.kind != avm.Bytes {
		out.lo, out.hi = min(a.lo, b.lo), max(a.hi, b.hi)
		if widen && out.lo < a.lo {
			out.lo = 0
		}
		if widen && out.hi > a.hi {
			out.hi = math.MaxUint64
		}
	}
	if out.bits = max(a.bits, b.bits); a.bits == 0 || b.bits == 0 || widen {
		out.bits = 0
	}
	if out.count = max(a.count, b.count); a.count == 0 || b.count == 0 || widen {
		out.count = 0
	}
	out.lean = a.lean && b.lean
	if a.id != b.id {
		out.id = 0
	}
	if a.from != b.from {
		out.from = ""
	}
	if a.test != nil && (b.test == nil || !same(value{test: a.test}, value{test: b.test})) {
		out.test = nil
	}
	return out
}

func add(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

func times(a, b uint64) uint64 {
	if high, low := bits.Mul64(a, b); high == 0 {
		return low
	}
	return math.MaxUint64
}

func flag(on bool) value {
	if on {
		return number(1)
	}
	return number(0)
}

func literal(op, s string) (value, bool) {
	if n := avm.HoleSize(s); n > 0 {
		return blob(n, n), true
	}
	if strings.HasPrefix(op, "pushint") || op == "intcblock" {
		n, err := strconv.ParseUint(s, 0, 64)
		return number(n), err == nil
	}
	b, err := hex.DecodeString(strings.TrimPrefix(s, "0x"))
	return text(string(b)), err == nil && strings.HasPrefix(s, "0x")
}

// typed covers a result by its documented type.
func typed(t string) value {
	switch t {
	case "uint64":
		return word(0, math.MaxUint64)
	case "bool":
		return word(0, 1)
	case "any":
		return anything(avm.MaxValue)
	case "address":
		return blob(0, 32)
	}
	n := 0
	if _, err := fmt.Sscanf(t, "[%d]byte", &n); err == nil {
		return blob(n, n)
	}
	return blob(0, avm.MaxValue)
}

// part is what remains of v from a start to an end.
func part(v value, from, to value) value {
	low, high := 0, int(min(to.hi, uint64(v.max)))
	if to.lo > from.hi {
		low = int(min(to.lo-from.hi, uint64(high)))
	}
	if from.lo < uint64(high) {
		high -= int(from.lo)
	} else {
		high = 0
	}
	out := blob(low, high)
	if from.lo == from.hi && from.lo <= uint64(len(v.data)) {
		out.data = v.data[from.lo:]
		if len(out.data) > out.min { // later bytes may lie behind the end
			out.data = out.data[:out.min]
		}
	}
	return out
}

// compute covers the results of an instruction that has no other effect on
// the stack than its documented operands and results.
func (c Call) compute(op *avm.Op, imm []string, a []value) []value {
	var out []value
	for _, t := range op.Results {
		out = append(out, typed(t))
	}
	if len(out) == 0 {
		return nil
	}
	if t := op.Type(imm); t != "" {
		v := typed(t)
		v.min = 0
		if len(out) > 1 { // integer zero stands for a missing object
			v = anything(max(v.max, 0))
		}
		out[0] = v
	}
	r := &out[0]
	set := func(v value) { *r = v }
	// Copy the operands, so that short lists read as empty values.
	var x, y, z value
	for i, to := range []*value{&x, &y, &z} {
		if i < len(a) {
			*to = a[i]
		}
	}
	longest := max(x.max, y.max)
	switch op.Name {
	case "txn", "txna", "global", "txnas":
		set(c.read(op.Name, imm, x, *r))
	case "app_global_get", "app_global_get_ex", "app_local_get", "app_local_get_ex":
		set(anything(avm.MaxStored))
	case "box_len", "app_box_len":
		set(word(0, avm.MaxBox))
	case "box_extract", "app_box_extract":
		n := a[len(a)-1]
		set(blob(int(min(n.lo, avm.MaxValue)), int(min(n.hi, avm.MaxValue))))
	case "len":
		set(word(uint64(x.min), uint64(x.max)))
	case "itob":
		if x.fixed() {
			set(text(string(binary.BigEndian.AppendUint64(nil, x.lo))))
		}
	case "btoi":
		if x.max < 8 {
			set(word(0, 1<<(8*x.max)-1))
		}
		if x.known() && x.max <= 8 {
			set(number(binary.BigEndian.Uint64([]byte(strings.Repeat("\x00", 8-x.max) + x.data))))
		}
	case "concat":
		v := blob(x.min+y.min, min(x.max+y.max, avm.MaxValue))
		if v.data = x.data; x.known() {
			v.data += y.data
		}
		if len(v.data) > v.min {
			v.data = v.data[:v.min]
		}
		set(v)
	case "extract":
		from, _ := strconv.ParseUint(imm[0], 0, 64)
		n, _ := strconv.ParseUint(imm[1], 0, 64)
		if n == 0 {
			set(part(x, number(from), word(uint64(x.min), uint64(x.max))))
		} else {
			set(part(value{min: 4096, max: 4096, data: x.data}, number(from), number(from+n)))
		}
	case "extract3":
		v := part(x, y, word(add(y.lo, z.lo), add(y.hi, z.hi)))
		v.max = int(min(uint64(v.max), z.hi))
		v.min = int(min(uint64(v.max), z.lo))
		v.data = v.data[:min(len(v.data), v.min)]
		set(v)
	case "substring":
		from, _ := strconv.ParseUint(imm[0], 0, 64)
		to, _ := strconv.ParseUint(imm[1], 0, 64)
		set(part(x, number(from), number(to)))
	case "substring3":
		set(part(x, y, z))
	case "replace2", "replace3", "setbyte", "setbit":
		if x.kind != avm.Bytes {
			if x.kind == avm.Word {
				set(typed("uint64"))
			}
			break
		}
		at := y.lo
		if op.Name == "setbit" {
			at /= 8
		} else if op.Name == "replace2" {
			at, _ = strconv.ParseUint(imm[0], 0, 64)
		}
		set(value{kind: avm.Bytes, min: x.min, max: x.max, data: x.data[:min(uint64(len(x.data)), at)]})
	case "bzero":
		set(blob(int(min(x.lo, avm.MaxValue)), int(min(x.hi, avm.MaxValue))))
		r.data = strings.Repeat("\x00", r.min)
	case "b+":
		set(blob(0, min(longest+1, avm.MaxValue)))
	case "b-", "b/":
		set(blob(0, x.max))
	case "b*":
		set(blob(0, min(x.max+y.max, avm.MaxValue)))
	case "b%":
		set(blob(0, min(x.max, y.max)))
	case "bsqrt":
		set(blob(0, (x.max+1)/2))
	case "bmodexp":
		set(blob(0, z.max))
	case "ec_add", "ec_scalar_mul", "ec_multi_scalar_mul", "ec_map_to": // one point
		n := map[string]int{"BN254g1": 64, "BN254g2": 128, "BLS12_381g1": 96, "BLS12_381g2": 192}[imm[0]]
		set(blob(n, n))
	case "base64_decode": // line breaks do not count
		set(blob(0, x.max*3/4))
	case "json_ref":
		switch imm[0] {
		case "JSONString": // each invalid byte becomes three
			set(blob(0, min(3*x.max, avm.MaxValue)))
		case "JSONObject":
			set(blob(0, x.max))
		}
	case "b|", "b&", "b^":
		set(blob(max(x.min, y.min), longest))
	case "b~":
		set(blob(x.min, x.max))
	case "bitlen":
		set(word(0, uint64(max(64, 8*x.max))))
	case "extract_uint16":
		set(word(0, math.MaxUint16))
		if y.fixed() && y.lo == 0 { // the length of a dynamic array
			if x.count > 0 {
				r.hi = uint64(x.count - 1)
			}
			r.test = &test{op: op.Name, a: x}
		}
	case "extract_uint32":
		set(word(0, math.MaxUint32))
	case "getbyte":
		set(word(0, 255))
		if y.fixed() && y.lo < uint64(len(x.data)) {
			set(number(uint64(x.data[y.lo])))
		}
	case "getbit":
		set(word(0, 1))
		if y.fixed() && y.lo/8 < uint64(len(x.data)) {
			set(number(uint64(x.data[y.lo/8]>>(7-y.lo%8)) & 1))
		}
		if x.fixed() && y.fixed() && y.lo < 64 {
			set(number(x.lo >> y.lo & 1))
		}
	case "+":
		set(word(add(x.lo, y.lo), add(x.hi, y.hi)))
	case "-":
		set(word(x.lo-min(x.lo, y.hi), x.hi-min(x.hi, y.lo)))
	case "*":
		set(word(times(x.lo, y.lo), times(x.hi, y.hi)))
	case "/":
		set(word(x.lo/max(y.hi, 1), x.hi/max(y.lo, 1)))
	case "%":
		set(word(0, min(x.hi, y.hi-min(y.hi, 1))))
		if x.fixed() && y.fixed() && y.lo > 0 {
			set(number(x.lo % y.lo))
		}
	case "&":
		set(word(0, min(x.hi, y.hi)))
	case "shr":
		if y.fixed() && y.lo < 64 {
			set(word(x.lo>>y.lo, x.hi>>y.lo))
		}
	case "select":
		if z.lo > 0 {
			set(y)
		} else if z.hi == 0 {
			set(x)
		} else {
			set(join(x, y, false))
			if t := z.test; t != nil && x.kind == avm.Word && y.kind == avm.Word && x.id != 0 && y.id != 0 {
				// min and max choose between the values that they compare.
				straight, turned := t.a.id == x.id && t.b.id == y.id, t.a.id == y.id && t.b.id == x.id
				switch {
				case t.op == ">" && straight, t.op == "<" && turned:
					*r = word(min(x.lo, y.lo), min(x.hi, y.hi))
				case t.op == "<" && straight, t.op == ">" && turned:
					*r = word(max(x.lo, y.lo), max(x.hi, y.hi))
				}
			}
		}
	case "!":
		set(word(0, 1))
	}
	// A comparison is decided if only one answer is possible.
	if b, yes, no := decide(op.Name, x, y); b {
		set(word(0, 1))
		if !no {
			set(number(1))
		} else if !yes {
			set(number(0))
		}
	}
	if r.kind == avm.Word && r.lo != r.hi {
		switch op.Name {
		case "len", "!", "&&", "||", "==", "!=", "<", ">", "<=", ">=":
			t := &test{op: op.Name, a: x, b: y}
			for _, v := range []value{x, y} {
				if v.test != nil {
					t.depth = max(t.depth, v.test.depth+1)
				}
			}
			if t.depth < 4 {
				r.test = t
			}
		}
	}
	return out
}

// significant follows the bytes behind leading zeros, which matter only where
// operands have a limit. The results of byte math have none.
func significant(op *avm.Op, args, out []value) {
	switch op.Name {
	case "bitlen":
		out[0].test = &test{op: op.Name, a: args[0]}
	case "b+":
		out[0].lean = true
		if x, y := args[0], args[1]; y.known() && y.max == 0 {
			out[0].max = x.max
			if x.bits > 0 {
				out[0].max = min(x.max, (x.bits+6)/8)
			}
		} else if max(x.max, y.max) > op.Limit { // a check of the sum can pay for its parts
			t := &test{op: op.Name, a: x, b: y}
			for _, v := range []value{x, y} {
				if v.test != nil {
					t.depth = max(t.depth, v.test.depth+1)
				}
			}
			if t.depth < 4 {
				out[0].test = t
			}
		}
	case "b-", "b*", "b/", "b%", "bsqrt":
		out[0].lean = true
	}
}

// decide reports whether op is a comparison or connective, and which answers
// are possible.
func decide(op string, x, y value) (is, yes, no bool) {
	switch op {
	case "!":
		return true, x.lo == 0, x.hi > 0
	case "&&":
		return true, x.hi > 0 && y.hi > 0, x.lo == 0 || y.lo == 0
	case "||":
		return true, x.hi > 0 || y.hi > 0, x.lo == 0 && y.lo == 0
	case "<":
		return true, x.lo < y.hi, x.hi >= y.lo
	case ">=":
		return true, x.hi >= y.lo, x.lo < y.hi
	case ">":
		return true, x.hi > y.lo, x.lo <= y.hi
	case "<=":
		return true, x.lo <= y.hi, x.hi > y.lo
	case "==":
		return true, meet(x, y), !(x.fixed() && y.fixed() && x.lo == y.lo || x.known() && y.known() && x.data == y.data)
	case "!=":
		_, equal, other := decide("==", x, y)
		return true, other, equal
	}
	return false, true, true
}

// meet reports whether two values can be equal.
func meet(x, y value) bool {
	words := x.kind != avm.Bytes && y.kind != avm.Bytes && max(x.lo, y.lo) <= min(x.hi, y.hi)
	n := min(len(x.data), len(y.data))
	texts := x.kind != avm.Word && y.kind != avm.Word && max(x.min, y.min) <= min(x.max, y.max) && x.data[:n] == y.data[:n]
	return words || texts
}
