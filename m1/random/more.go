package main

import (
	"crypto/sha512"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// This file has the everyday forms of the mode "forms" that work on lists, keyed
// state and text, and the other spellings of what forms.go and statements.go write.

const moreHead = `type Tag = Pair
type Paid struct {
	N  uint64
	Ok bool
}

const size = 3

// Entries for the keys 0 to 2.
var seats = GlobalMap[uint64, uint64]("m")

func odd[T ~uint64 | ~uint8](x T) T { return x | 1 }
func count[T any](xs []T) uint64 { return len(xs) }
func last[T any](xs []T) T { return xs[len(xs)-1] }
func (l Label) Size() uint64 { return len(l) }

`

var (
	two  = &kind{name: "[2]uint64", form: "array", n: 2, elem: u64}
	grid = &kind{name: "[2][2]uint64", form: "array", n: 2, elem: two}

	seats = []string{"seat0", "seat1", "seat2"}
)

func init() {
	all = append(all, grid)
	stored = append(stored, seats...)
}

// called gives one of the names of a type.
func (m *maker) called(k *kind) string {
	switch {
	case k == pair && m.Intn(3) == 0:
		return "Tag"
	case k == three && m.Intn(3) == 0:
		return "[size]uint64"
	}
	return k.name
}

// seat is a key of the map in state, usually a constant.
func (m *maker) seat() (string, func(*env) string) {
	n := m.Intn(3)
	if m.Intn(3) == 0 {
		v := m.value(u64, 1)
		if v.fixed {
			v = known(v)
		}
		return "(" + v.src + " % 3)", func(e *env) string {
			return seats[new(big.Int).Mod(v.eval(e).(*big.Int), big.NewInt(3)).Int64()]
		}
	}
	return strconv.Itoa(n), func(*env) string { return seats[n] }
}

func found(e *env, name string) (any, bool) {
	if v := e.vars[name]; v != nil {
		return v, true
	}
	return new(big.Int), false
}

// more reports whether the statement always ends its path, and whether there is one.
func (m *maker) more(nest int) (s stmt, done, ok bool) {
	switch m.Intn(9) {
	case 0: // two elements change places
		if v, ok := m.pickVar(func(v variable) bool { return !v.bound && v.of == three }); ok {
			i, j := m.index(three), m.index(three)
			return stmt{fmt.Sprintf("%s[%s], %[1]s[%[3]s] = %[1]s[%[3]s], %[1]s[%[2]s]", v.name, i.src, j.src), func(e *env) {
				xs := slices.Clone(e.vars[v.name].([]any))
				p, q := i.eval(e).(*big.Int).Uint64(), j.eval(e).(*big.Int).Uint64()
				must(p < 3 && q < 3)
				xs[p], xs[q] = xs[q], xs[p]
				e.vars[v.name] = xs
			}}, false, true
		}
	case 1:
		k, l := all[m.Intn(len(all))], scalars[m.Intn(len(scalars))]
		v, w := m.value(k, 2), known(m.value(l, 1))
		a := m.declare(k, false)
		b, c := m.declare(l, false), m.declare(u64, false)
		return stmt{fmt.Sprintf("var (\n%s %s = %s\n%s = %s\n%s uint64\n)\n_, _, _ = %[1]s, %[4]s, %[6]s", a, m.called(k), v.src, b, w.src, c), func(e *env) {
			e.vars[a] = v.eval(e)
			e.vars[b] = w.eval(e)
			e.vars[c] = u64.zero()
		}}, false, true
	case 2: // one of the two names exists
		here := m.scopes[len(m.scopes)-1]
		here = slices.DeleteFunc(slices.Clone(here), func(v variable) bool { return v.bound || v.of.form == "open" })
		if len(here) > 0 {
			old := here[m.Intn(len(here))]
			k := scalars[m.Intn(len(scalars))]
			v, w := m.value(old.of, 2), known(m.value(k, 1))
			name := m.declare(k, false)
			return stmt{old.name + ", " + name + " := " + v.src + ", " + w.src + "\n_ = " + name, func(e *env) {
				x := v.eval(e)
				y := w.eval(e)
				e.vars[old.name], e.vars[name] = x, y
			}}, false, true
		}
	case 3:
		a, b := m.value(list, 1), m.value(u64, 1)
		xs, x := m.declare(list, false), m.declare(u64, false)
		src := "append(" + a.src + ", " + b.src + ")"
		full := m.Intn(15) > 0
		if !full {
			src = "id(" + a.src + ")"
		}
		return stmt{fmt.Sprintf("%s, %s := Pop(%s)\n_, _ = %[1]s, %[2]s", xs, x, src), func(e *env) {
			all := slices.Clone(a.eval(e).([]any))
			if full {
				all = append(all, b.eval(e))
			}
			must(len(all) > 0)
			e.vars[xs], e.vars[x] = all[:len(all)-1], all[len(all)-1]
		}}, false, true
	case 4:
		n, ok := m.value(u64, 1), m.value(boolean, 1)
		sum := sha512.Sum512_256([]byte("Paid(uint64,bool)"))
		return stmt{"Emit(Paid{" + n.src + ", " + ok.src + "})", func(e *env) {
			x := n.eval(e)
			*e.logs = append(*e.logs, string(sum[:4])+u64.encode(x)+boolean.encode(ok.eval(e)))
		}}, false, true
	}
	if !m.reads {
		return stmt{}, false, false
	}
	k, at := m.seat()
	switch m.Intn(5) {
	case 0:
		return stmt{"delete(seats, " + k + ")", func(e *env) { e.vars[at(e)] = nil }}, false, true
	case 1:
		v := m.value(u64, 1)
		return stmt{"seats[" + k + "] |= " + v.src, func(e *env) {
			name := at(e)
			old, ok := found(e, name)
			must(ok)
			e.vars[name] = new(big.Int).Or(old.(*big.Int), v.eval(e).(*big.Int))
		}}, false, m.Intn(4) == 0
	case 2:
		if nest > 0 {
			var out stmt
			m.in(func() {
				v, ok := m.declare(u64, false), m.declare(boolean, false)
				a, over := m.block(1+m.Intn(2), nest-1, false)
				b, both := m.block(1, nest-1, false)
				done = over && both
				out = stmt{fmt.Sprintf("if %s, %s := seats[%s]; %[2]s {\n%[4]s} else {\n_ = %[1]s\n%[5]s}", v, ok, k, a.src, b.src), func(e *env) {
					x, there := found(e, at(e))
					e.vars[v], e.vars[ok] = x, there
					if there {
						a.exec(e)
					} else {
						b.exec(e)
					}
				}}
			})
			return out, done, true
		}
		fallthrough
	default:
		v := m.value(u64, 2)
		return stmt{"seats[" + k + "] = " + v.src, func(e *env) {
			name := at(e)
			e.vars[name] = v.eval(e)
		}}, false, true
	}
}

// moreValue writes the forms of a type that forms.go does not have.
func (m *maker) moreValue(k *kind, depth int) (value, bool) {
	switch k {
	case list:
		a := m.value(k, depth-1)
		if m.Intn(2) == 0 {
			b := m.value(k, depth-1)
			return value{"append(" + a.src + ", " + b.src + "...)", k, false, func(e *env) any {
				x := slices.Clone(a.eval(e).([]any))
				return append(x, b.eval(e).([]any)...)
			}}, true
		}
		if m.Intn(2) == 0 {
			a = m.value(three, depth-1)
		}
		i := m.Intn(2)
		return value{"id(" + a.src + ")[" + strconv.Itoa(i) + ":]", k, false, func(e *env) any {
			x := a.eval(e).([]any)
			must(i <= len(x))
			return x[i:]
		}}, true
	case three:
		v, w := m.value(u64, depth-1), m.value(u64, depth-1)
		if m.Intn(2) == 0 {
			return value{"[...]uint64{" + v.src + ", 2: " + w.src + "}", k, false, func(e *env) any {
				x := v.eval(e)
				return []any{x, new(big.Int), w.eval(e)}
			}}, true
		}
		return value{"[size]uint64{1: " + v.src + "}", k, false, func(e *env) any { return []any{new(big.Int), v.eval(e), new(big.Int)} }}, true
	case boolean:
		of := []*kind{raw, text}[m.Intn(2)]
		a, b := m.value(of, depth-1), m.value(of, depth-1)
		if a.fixed {
			a = known(a)
		}
		way := m.Intn(3)
		name := []string{"Contains", "HasPrefix", "HasSuffix"}[way]
		return value{name + "(" + a.src + ", " + b.src + ")", k, false, func(e *env) any {
			x := a.eval(e).(string)
			y := b.eval(e).(string)
			if way == 0 && len(x) > 60 {
				panic(skip{})
			}
			return []func(string, string) bool{strings.Contains, strings.HasPrefix, strings.HasSuffix}[way](x, y)
		}}, true
	case raw:
		a, b, c := m.value(k, depth-1), m.value(k, depth-1), m.value(k, depth-1)
		return value{"Join([]bytes{" + a.src + ", " + b.src + "}, " + c.src + ")", k, false, func(e *env) any {
			x := a.eval(e).(string)
			y := b.eval(e).(string)
			return limited(x + c.eval(e).(string) + y)
		}}, true
	case u8, amount:
		a := m.value(k, depth-1)
		return value{"odd(" + a.src + ")", k, false, func(e *env) any { return new(big.Int).Or(a.eval(e).(*big.Int), big.NewInt(1)) }}, true
	case u64:
		switch m.Intn(4) {
		case 0:
			a := m.value(list, depth-1)
			return value{"count(" + a.src + ")", k, false, func(e *env) any { return number(uint64(len(a.eval(e).([]any)))) }}, true
		case 1:
			a, b := m.value(list, depth-1), m.value(u64, depth-1)
			return value{"last(append(" + a.src + ", " + b.src + "))", k, false, func(e *env) any { a.eval(e); return b.eval(e) }}, true
		case 2:
			a := m.value(label, depth-1)
			return value{"id(" + a.src + ").Size()", k, false, func(e *env) any { return number(uint64(len(a.eval(e).(string)))) }}, true
		}
		if key, at := m.seat(); m.reads {
			if m.Intn(9) == 0 {
				return value{"seats[" + key + "]", k, false, func(e *env) any {
					v, ok := found(e, at(e))
					must(ok)
					return v
				}}, true
			}
			or := m.value(u64, depth-1)
			return value{"seats.GetOr(" + key + ", " + or.src + ")", k, false, func(e *env) any {
				name := at(e)
				other := or.eval(e)
				if v, ok := found(e, name); ok {
					return v
				}
				return other
			}}, true
		}
	}
	return value{}, false
}

// spell writes a constant number in one of the forms of Go.
func (m *maker) spell(n *big.Int) string {
	switch m.Intn(12) {
	case 0:
		return "0x" + n.Text(16)
	case 1:
		return "0b" + n.Text(2)
	case 2:
		return "0o" + n.Text(8)
	case 3:
		if s := n.String(); len(s) > 3 {
			return s[:len(s)-3] + "_" + s[len(s)-3:]
		}
	case 4:
		if n.IsUint64() && n.Uint64() == 200 {
			return "'È'"
		}
		if n.IsUint64() && n.Uint64() == 7 {
			return `'\a'`
		}
	}
	return n.String()
}
