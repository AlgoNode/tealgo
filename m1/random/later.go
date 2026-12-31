package main

import (
	"fmt"
	"math/big"
	"strings"
)

// This file has the forms of Go that were added last to TealGo 0.9.

const laterHead = `func (Amount) None(n uint64) uint64 { return n ^ 5 }
func (_ Pair) Blank() bool { return true }
func (*Pair) Still(b bytes) bytes { return b + "s" }
func known(n uint64) uint64 {
	if n == 3 {
		panic("a sum" + (" of " + texts))
	}
	Assert(n != 5, "five " + texts)
	return n
}

func halves(n uint64) (uint64, uint64) { return n >> 1, n ^ 9 }
func meet(a, b uint64) uint64 { return a ^ (b >> 2) }
func paired[T any](x, y T) []T { return []T{1: y, 0: x} }
func ending[T any](xs []T) T { return xs[len(xs)-1] }
func latter[A, B any](a A, b B) B { return b }
func (p Pair) Mix(a, b uint64) uint64 { return p.A ^ a ^ (b & 7) }

const texts = "te" + "xts"

`

// later writes a statement with one of these forms, if there is one.
func (m *maker) later(nest int) (s stmt, done, ok bool) {
	switch m.Intn(8) {
	case 0: // the variable stays as it is
		if v, ok := m.pickVar(func(v variable) bool { return !v.bound && v.of == pair }); ok {
			b := m.value(raw, 1)
			return stmt{"Log(" + v.name + ".Still(" + b.src + "))", func(e *env) {
				*e.logs = append(*e.logs, limited(b.eval(e).(string)+"s"))
			}}, false, true
		}
	case 1:
		if nest > 0 {
			a, on := m.first(), m.value(boolean, 2)
			yes, _ := m.block(1, nest-1, m.Intn(4) == 0)
			b, off := m.first(), m.value(boolean, 1)
			no, _ := m.block(1, nest-1, false)
			return stmt{"if " + a.src + "; (" + on.src + ") {\n" + yes.src + "} else if " + b.src + "; (" + off.src + ") {\n" + no.src + "}", func(e *env) {
				a.exec(e)
				if on.eval(e).(bool) {
					yes.exec(e)
				} else if b.exec(e); off.eval(e).(bool) {
					no.exec(e)
				}
			}}, false, true
		}
	case 2:
		if nest > 0 {
			a, v := m.first(), m.value(u64, 2)
			one, over := m.block(1, nest-1, false)
			other, ends := m.block(1, nest-1, m.Intn(4) == 0)
			return stmt{"switch " + a.src + "; (" + v.src + ") % 3 {\ncase 1:\n" + one.src + "default:\n" + other.src + "}", func(e *env) {
				a.exec(e)
				if v.eval(e).(*big.Int).Uint64()%3 == 1 {
					one.exec(e)
				} else {
					other.exec(e)
				}
			}}, over && ends, true
		}
	case 3: // neither index nor element
		xs, s := m.value([]*kind{list, raw}[m.Intn(2)], 1), m.log()
		if xs.of == raw { // no loop over the characters of a text
			xs.src = "bytes(" + xs.src + ")"
		}
		return stmt{"for _, _ = range (" + xs.src + ") {\n" + s.src + "\n}", func(e *env) {
			n := 0
			switch xs := xs.eval(e).(type) {
			case string:
				n = len(xs)
			case []any:
				n = len(xs)
			}
			for range n {
				tick(e)
				s.exec(e)
			}
		}}, false, true
	case 7: // a variable that counts and keeps its value
		if v, ok := m.pickVar(func(v variable) bool { return !v.bound && !v.fixed && v.of == u64 }); ok {
			from, to, stop := below(m.value(u64, 1), 5), below(m.value(u64, 1), 9), below(m.value(u64, 1), 9)
			by, s := 1+m.Intn(3), m.log()
			return stmt{fmt.Sprintf("for %[1]s = %[2]s; %[1]s < %[3]s; %[1]s += %[4]d {\nif %[1]s == %[5]s { break }\n%[6]s\n}\nLog(Itob(%[1]s))", v.name, from.src, to.src, by, stop.src, s.src), func(e *env) {
				at := from.eval(e).(*big.Int)
				for {
					e.vars[v.name] = at
					if at.Cmp(to.eval(e).(*big.Int)) >= 0 {
						break
					}
					tick(e)
					if at.Cmp(stop.eval(e).(*big.Int)) == 0 {
						break
					}
					s.exec(e)
					at = new(big.Int).Add(at, number(uint64(by)))
				}
				*e.logs = append(*e.logs, word(at.Uint64()))
			}}, false, true
		}
	case 6: // a switch whose cases are no constants, or on a bool
		if nest > 0 {
			k := []*kind{u64, boolean, boolean, text, raw, u8, amount}[m.Intn(7)]
			on := m.value(k, 2)
			var tests []value
			for range 3 {
				v := m.value(k, 1)
				if v.fixed { // no constant twice
					v = known(v)
				}
				tests = append(tests, v)
			}
			one, a := m.block(1, nest-1, false)
			two, b := m.block(1, nest-1, m.Intn(4) == 0)
			other, c := m.block(1, nest-1, false)
			src := "switch (" + on.src + ") {\ncase " + tests[0].src + ", " + tests[1].src + ":\n" + one.src
			rest := "default:\n" + other.src
			if m.Intn(2) == 0 {
				src, rest = src+rest, ""
			}
			return stmt{src + "case " + tests[2].src + ":\n" + two.src + rest + "}", func(e *env) {
				x := on.eval(e)
				if equal(x, tests[0].eval(e)) || equal(x, tests[1].eval(e)) {
					one.exec(e)
				} else if equal(x, tests[2].eval(e)) {
					two.exec(e)
				} else {
					other.exec(e)
				}
			}}, a && b && c, true
		}
	case 5: // over a small integer or a type of its own
		k := []*kind{u8, amount}[m.Intn(2)]
		n := below(m.value(k, 1), 5)
		s := m.log()
		return stmt{"for at := range (" + n.src + ") {\nif at == " + k.name + "(2) { continue }\nLog(Encode(at))\n" + s.src + "\n}", func(e *env) {
			for i := range n.eval(e).(*big.Int).Int64() {
				tick(e)
				if i != 2 {
					*e.logs = append(*e.logs, k.encode(big.NewInt(i)))
					s.exec(e)
				}
			}
		}}, false, true
	case 4: // a bound with a prefix or in parentheses, which gofmt drops behind range
		n, s := m.Intn(4), m.log()
		head := []string{"for range %#x {\n", "for at := 0; at < (%d); at++ {\nLog(Itob(at))\n", "for range %#b {\n", "for at := 0; at < %O; at++ {\nLog(Itob(at))\n"}[m.Intn(4)]
		return stmt{fmt.Sprintf(head, n) + s.src + "\n}", func(e *env) {
			for i := range n {
				tick(e)
				if strings.Contains(head, "at++") {
					*e.logs = append(*e.logs, word(uint64(i)))
				}
				s.exec(e)
			}
		}}, false, true
	}
	return stmt{}, false, false
}

// first writes a call that stands before a condition or the value of a switch.
func (m *maker) first() stmt {
	if m.Intn(6) == 0 {
		if s := m.failure(); !strings.Contains(s.src, "=") {
			return s
		}
	}
	return m.log()
}

// laterValue writes a value with one of these forms, if there is one of its type.
func (m *maker) laterValue(k *kind, depth int) (value, bool) {
	if (k == u64 || k == amount || k == u8) && m.Intn(4) == 0 { // constants inside of min and max
		a, b, c, v := m.Intn(200), m.Intn(300), m.Intn(300), m.value(k, depth-1)
		low := min(b, c)
		form := m.Intn(3)
		src := []string{"max(%d, min(%d, %d), %s)", "max(min(%[2]d, %[3]d), %[4]s, %[1]d)", "max(%[1]d, %[4]s, min(%[3]d, %[2]d))"}[form]
		if k != u8 || low < 256 {
			return value{fmt.Sprintf(src, a, b, c, v.src), k, false, func(e *env) any {
				got := v.eval(e).(*big.Int)
				if n := number(uint64(max(a, low))); got.Cmp(n) < 0 {
					return n
				}
				return got
			}}, true
		}
	}
	if k == three || k == list { // indexes in any order
		a, b := m.value(u64, depth-1), m.value(u64, depth-1)
		return value{k.name + "{2: " + a.src + ", 0: " + b.src + "}", k, false, func(e *env) any {
			x := a.eval(e)
			return []any{b.eval(e), number(0), x}
		}}, true
	}
	switch k {
	case u8: // []T for T = byte is bytes
		a := m.value(raw, depth-1)
		return value{"ending(bytes(" + a.src + "))", k, false, func(e *env) any {
			b := a.eval(e).(string)
			must(b != "")
			return number(uint64(b[len(b)-1]))
		}}, true
	case raw: // of a text or of bytes
		if m.Intn(2) == 0 {
			a, b := m.value(u8, depth-1), m.value(u8, depth-1)
			return value{"paired(byte(" + a.src + "), byte(" + b.src + "))", k, false, func(e *env) any {
				y := b.eval(e).(*big.Int)
				return string([]byte{byte(a.eval(e).(*big.Int).Uint64()), byte(y.Uint64())})
			}}, true
		}
		a := m.value([]*kind{raw, text}[m.Intn(2)], depth-1)
		return value{"[]byte(" + a.src + ")", k, false, a.eval}, true
	case u64:
		if m.Intn(3) == 0 {
			a := below(m.value(u64, depth-1), 40)
			return value{"known(" + a.src + ")", k, false, func(e *env) any {
				n := a.eval(e).(*big.Int)
				must(n.Uint64() != 3 && n.Uint64() != 5)
				return n
			}}, true
		}
		if m.Intn(3) == 0 { // several results as the arguments
			on, a := m.value(pair, depth-1), m.value(u64, depth-1)
			form := m.Intn(3)
			src := []string{"meet(halves(", "latter(halves(", "(" + on.src + ").Mix(halves("}[form] + a.src + "))"
			return value{src, k, false, func(e *env) any {
				var own uint64
				if form == 2 {
					own = on.eval(e).([]any)[0].(*big.Int).Uint64()
				}
				n := a.eval(e).(*big.Int).Uint64()
				return number([]uint64{n>>1 ^ (n^9)>>2, n ^ 9, own ^ n>>1 ^ (n^9)&7}[form])
			}}, true
		}
		a, b := m.value(amount, depth-1), m.value(u64, depth-1)
		return value{"(" + a.src + ").None(" + b.src + ")", k, false, func(e *env) any {
			a.eval(e)
			return new(big.Int).Xor(b.eval(e).(*big.Int), number(5))
		}}, true
	case boolean:
		a := m.value(pair, depth-1)
		return value{a.src + ".Blank()", k, false, func(e *env) any { a.eval(e); return true }}, true
	}
	return value{}, false
}
