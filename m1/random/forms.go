package main

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
)

// This file writes the programs of the mode "forms". They have what those of
// main.go never do: functions that only fail, constants that become known
// through a call, values that nobody uses, all widths, declared types, methods,
// type parameters, records, arrays, state and every kind of switch and jump.
// Their purpose is to let the optimizer know more than the direct translation
// does. The values are those of the specification, evaluated here.

type (
	reject struct{} // Reject()
	skip   struct{} // a program that a limit of the AVM would decide
	exit   struct { // break or continue with a label
		word, label string
	}
)

// kind is a type of a value. Numbers are *big.Int, text is string, arrays and
// records are []any. None of them is ever changed in place.
type kind struct {
	name   string
	form   string // number, text, bool, array, list, record or open
	bits   uint
	elem   *kind // of an array or a list
	n      int   // of an array
	fields []*kind
	names  []string
}

var (
	u64     = &kind{name: "uint64", form: "number", bits: 64}
	u8      = &kind{name: "uint8", form: "number", bits: 8}
	u40     = &kind{name: "uint40", form: "number", bits: 40}
	u128    = &kind{name: "uint128", form: "number", bits: 128}
	u256    = &kind{name: "uint256", form: "number", bits: 256}
	amount  = &kind{name: "Amount", form: "number", bits: 64}
	rights  = &kind{name: "Rights", form: "number", bits: 256}
	boolean = &kind{name: "bool", form: "bool"}
	raw     = &kind{name: "bytes", form: "text"}
	text    = &kind{name: "string", form: "text"}
	label   = &kind{name: "Label", form: "text"}
	three   = &kind{name: "[3]uint64", form: "array", n: 3, elem: u64}
	small   = &kind{name: "[2]Amount", form: "array", n: 2, elem: amount}
	list    = &kind{name: "[]uint64", form: "list", elem: u64}
	pair    = &kind{name: "Pair", form: "record", names: []string{"A", "B", "C"}, fields: []*kind{u64, raw, boolean}}
	row     = &kind{name: "Row", form: "record", names: []string{"P", "L", "W", "S"}, fields: []*kind{pair, three, u256, u8}}
	open    = &kind{name: "T", form: "open"}

	scalars = []*kind{u64, u64, u64, boolean, boolean, raw, raw, u8, u40, u128, u256, amount, rights, text, label}
	all     = append(slices.Clone(scalars), three, small, list, pair, pair, row)
)

const formsHead = `//tealgo:app global=5,1 extra=3
package forms

type Amount uint64
type Rights uint256
type Label bytes
type Pair struct {
	A uint64
	B bytes
	C bool
}
type Row struct {
	P Pair
	L [3]uint64
	W uint256
	S uint8
}

const (
	first uint64 = iota
	second
	third
	large = 1<<64 - 1
	word  = "ab" + "c"
	grant Rights = 1 << 200
)

var total = Global[uint64]("t")
var spare = Global[uint64]("s")
var note = Global[bytes]("n")
var ErrLogged = errors.Logged("LOW", "the value is low")
var ErrNamed = errors.New("named")

func id[T any](x T) T { return x }
func pick[T any](on bool, a, b T) T {
	if on {
		return a
	}
	return b
}
func need[T any](x T, ok bool) T {
	if !ok {
		panic("need")
	}
	return x
}
func alike[T comparable](a, b T) bool { return a == b }
func fail() { panic("fail") }
func failLogged() { panic(ErrLogged) }
func failLate(n uint64) {
	m := AddWrap(n, 7)
	k := txn.Fee
	_, _ = m, k
	Trap()
}
func failDeep() { fail() }
func failWith[T any](x T) T { panic(ErrNamed) }
func refuse() { Reject() }
func check(ok bool) {
	if !ok {
		panic("check")
	}
}
func checkBelow(n, most uint64) uint64 {
	if n >= most {
		Reject()
	}
	return n
}
func (a Amount) Next() Amount { return a ^ 1 }
func (a *Amount) Flip() uint64 {
	*a ^= 3
	return uint64(*a)
}
func (p Pair) Low() uint64 { return p.A & 0xff }
func (p *Pair) Turn(b bytes) (old bytes) {
	old = p.B
	p.B = b
	p.C = !p.C
	return
}
func (p *Pair) Fail() { panic("pair") }

`

// value is an expression with its type.
type value struct {
	src   string
	of    *kind
	fixed bool // the compiler calculates it
	eval  func(*env) any
}

type variable struct {
	name  string
	of    *kind
	bound bool // of a loop or a constant, which cannot change
	fixed bool // a constant
}

// target is a loop or a switch around a statement.
type target struct {
	name   string
	choice bool // a switch
	left   bool // by a break
}

type routine struct {
	name    string
	in, out []*kind
	names   []string // of the results, or nothing
	generic bool
	body    stmt
}

type maker struct {
	*gen
	scopes   [][]variable
	routines []routine
	count    int
	left     int // calls that this function may still have
	results  []*kind
	returns  []string
	loops    []*target
	labels   int
	reads    bool // the state may be used
	lists    bool // elements of lists too
}

func (m *maker) pickVar(ok func(variable) bool) (variable, bool) {
	var found []variable
	for _, s := range m.scopes {
		for _, v := range s {
			if ok(v) {
				found = append(found, v)
			}
		}
	}
	if len(found) == 0 {
		return variable{}, false
	}
	return found[m.Intn(len(found))], true
}

func (m *maker) declare(of *kind, bound bool) string {
	name := fmt.Sprintf("v%d", m.count)
	m.count++
	m.scopes[len(m.scopes)-1] = append(m.scopes[len(m.scopes)-1], variable{name: name, of: of, bound: bound})
	return name
}

func (m *maker) in(do func()) {
	m.scopes = append(m.scopes, nil)
	do()
	m.scopes = m.scopes[:len(m.scopes)-1]
}

func (k *kind) limit() *big.Int { return new(big.Int).Lsh(big.NewInt(1), k.bits) }

func number(n uint64) *big.Int { return new(big.Int).SetUint64(n) }

// inRange fails the call if a result does not fit.
func (k *kind) inRange(n *big.Int) any {
	must(n.Sign() >= 0 && n.Cmp(k.limit()) < 0)
	return n
}

func (k *kind) zero() any {
	switch k.form {
	case "number":
		return new(big.Int)
	case "bool":
		return false
	case "text":
		return ""
	case "list":
		return []any{}
	case "array":
		out := make([]any, k.n)
		for i := range out {
			out[i] = k.elem.zero()
		}
		return out
	}
	var out []any
	for _, f := range k.fields {
		out = append(out, f.zero())
	}
	return out
}

func equal(a, b any) bool {
	switch a := a.(type) {
	case *big.Int:
		return a.Cmp(b.(*big.Int)) == 0
	case []any:
		return slices.EqualFunc(a, b.([]any), equal)
	}
	return a == b
}

func quote(s string) string {
	src := `"`
	for i := range len(s) {
		if c := s[i]; c >= 'a' && c <= 'z' {
			src += string(rune(c))
		} else {
			src += fmt.Sprintf(`\x%02x`, c)
		}
	}
	return src + `"`
}

// literal is a constant or a literal of a compound type.
func (m *maker) literal(k *kind, depth int) value {
	switch k.form {
	case "number":
		if m.Intn(8) == 0 { // a number without a type is exact, so ^7 is -8
			l, most := m.Intn(300), 3+m.Intn(90)
			src := fmt.Sprintf("(^%d %% %d + %d)", l, most, most)
			if k != u64 {
				src = k.name + src
			}
			n := big.NewInt(int64(^l%most + most))
			return value{src, k, true, func(*env) any { return n }}
		}
		n := []*big.Int{number(0), number(1), number(2), number(7), number(uint64(k.bits - 1)), number(200), number(1 << 7),
			new(big.Int).Sub(k.limit(), big.NewInt(1)), new(big.Int).Rsh(k.limit(), 1), new(big.Int).Rand(m.Rand, k.limit())}[m.Intn(10)]
		src := n.String()
		plain := m.spell(n)
		switch k {
		case u64:
			names := map[string]string{"0": "first", "1": "second", "2": "third", "18446744073709551615": "large"}
			if s := names[src]; s != "" && m.Intn(2) == 0 {
				return value{s, k, true, func(*env) any { return n }}
			}
		case rights:
			if m.Intn(4) == 0 {
				return value{"grant", k, true, func(*env) any { return new(big.Int).Lsh(big.NewInt(1), 200) }}
			}
		}
		src = plain
		if k != u64 {
			src = k.name + "(" + src + ")"
		}
		return value{src, k, true, func(*env) any { return n }}
	case "bool":
		on := m.Intn(2) == 0
		return value{strconv.FormatBool(on), k, true, func(*env) any { return on }}
	case "text":
		s := []string{"", "a", "b", "abc", "ab", "\x00", "a\x00", "xyzw"}[m.Intn(8)]
		src := quote(s)
		if s == "abc" && m.Intn(2) == 0 {
			src = []string{"word", "`abc`"}[m.Intn(2)]
		}
		if k != raw {
			src = k.name + "(" + src + ")"
		}
		return value{src, k, true, func(*env) any { return s }}
	case "list", "array":
		var parts []value
		var src []string
		n := m.Intn(4)
		if k.form == "array" {
			n = m.Intn(k.n + 1)
		}
		for range n {
			v := m.value(k.elem, depth-1)
			parts, src = append(parts, v), append(src, v.src)
		}
		return value{k.name + "{" + strings.Join(src, ", ") + "}", k, false, func(e *env) any {
			out := []any{}
			for _, v := range parts {
				out = append(out, v.eval(e))
			}
			for k.form == "array" && len(out) < k.n {
				out = append(out, k.elem.zero())
			}
			return out
		}}
	}
	parts := map[int]value{}
	var src []string
	full := m.Intn(3) == 0
	for i, f := range k.fields {
		if !full && m.Intn(3) == 0 {
			continue
		}
		v := m.value(f, depth-1)
		parts[i] = v
		if full {
			src = append(src, v.src)
		} else {
			src = append(src, k.names[i]+": "+v.src)
		}
	}
	return value{"(" + m.called(k) + "{" + strings.Join(src, ", ") + "})", k, false, func(e *env) any {
		out := k.zero().([]any)
		for i := range k.fields {
			if v, ok := parts[i]; ok {
				out[i] = v.eval(e)
			}
		}
		return out
	}}
}

// known passes a value through a call, so only the optimizer knows it.
func known(v value) value {
	return value{"id(" + v.src + ")", v.of, false, v.eval}
}

func below(v value, n uint64) value {
	return value{fmt.Sprintf("(%s %% %d)", v.src, n), v.of, v.fixed, func(e *env) any {
		return new(big.Int).Mod(v.eval(e).(*big.Int), number(n))
	}}
}

// place is a variable or a part of it.
type place struct {
	src string
	of  *kind
	get func(*env) any
	set func(*env, any)
	at  func(*env) // evaluates the index
}

func (m *maker) place(want func(*kind) bool) (place, bool) {
	v, ok := m.pickVar(func(v variable) bool { return !v.bound && (want(v.of) || m.reaches(v.of, want)) })
	if !ok {
		return place{}, false
	}
	p := place{v.name, v.of, func(e *env) any { return e.vars[v.name] }, func(e *env, x any) { e.vars[v.name] = x }, func(*env) {}}
	for !want(p.of) || m.reaches(p.of, want) && m.Intn(2) == 0 {
		up := p
		if p.of.form == "record" {
			var ways []int
			for i, f := range p.of.fields {
				if want(f) || m.reaches(f, want) {
					ways = append(ways, i)
				}
			}
			i := ways[m.Intn(len(ways))]
			p.src, p.of = up.src+"."+up.of.names[i], up.of.fields[i]
			p.get = func(e *env) any { return up.get(e).([]any)[i] }
			p.set = func(e *env, x any) {
				all := slices.Clone(up.get(e).([]any))
				all[i] = x
				up.set(e, all)
			}
			continue
		}
		// An index that is a constant, a variable or out of range.
		i := m.index(p.of)
		p.src, p.of = up.src+"["+i.src+"]", up.of.elem
		slot := new(int)
		p.at = func(e *env) {
			up.at(e)
			n := i.eval(e).(*big.Int)
			must(n.Cmp(number(uint64(len(up.get(e).([]any))))) < 0)
			*slot = int(n.Int64())
		}
		p.get = func(e *env) any { return up.get(e).([]any)[*slot] }
		p.set = func(e *env, x any) {
			all := slices.Clone(up.get(e).([]any))
			all[*slot] = x
			up.set(e, all)
		}
	}
	return p, true
}

// reaches reports a part of a wanted type. A list is seldom long enough for an
// index, so only few programs try one.
func (m *maker) reaches(k *kind, want func(*kind) bool) bool {
	for _, f := range k.fields {
		if want(f) || m.reaches(f, want) {
			return true
		}
	}
	return (k.form == "array" || k.form == "list" && m.lists) && (want(k.elem) || m.reaches(k.elem, want))
}

func (m *maker) index(k *kind) value {
	n := m.Intn(3)
	if k.form == "array" && m.Intn(25) > 0 {
		n %= k.n
	}
	if m.Intn(3) == 0 {
		if v, ok := m.pickVar(func(v variable) bool { return v.of == u64 }); ok {
			most := uint64(max(k.n, 1))
			return value{v.name + " % " + strconv.Itoa(int(most)), u64, false, func(e *env) any {
				return new(big.Int).Mod(e.vars[v.name].(*big.Int), number(most))
			}}
		}
	}
	v := value{strconv.Itoa(n), u64, true, func(*env) any { return number(uint64(n)) }}
	if m.Intn(4) == 0 {
		v = known(v)
	}
	return v
}

// value writes an expression of a type.
func (m *maker) value(k *kind, depth int) value {
	if k.form == "open" { // nothing but a parameter is of this type
		v, _ := m.pickVar(func(v variable) bool { return v.of == k })
		x := value{v.name, k, false, func(e *env) any { return e.vars[v.name] }}
		if depth > 0 && m.Intn(3) == 0 {
			return known(x)
		}
		return x
	}
	if depth <= 0 || m.Intn(5) == 0 {
		if v, ok := m.pickVar(func(v variable) bool { return v.of == k }); ok && m.Intn(3) > 0 {
			return value{v.name, k, v.fixed, func(e *env) any { return e.vars[v.name] }}
		}
		if m.reads && m.Intn(4) == 0 {
			if name := map[*kind]string{u64: "total", raw: "note"}[k]; name != "" {
				if m.Intn(3) == 0 {
					name += ".Must()"
				}
				key, _, _ := strings.Cut(name, ".")
				return value{name, k, false, func(e *env) any { return e.vars[key] }}
			}
		}
		if depth < 0 && k.form != "number" && k.form != "bool" && k.form != "text" {
			return value{"id(" + k.name + "{})", k, false, func(*env) any { return k.zero() }}
		}
		v := m.literal(k, depth)
		if m.Intn(4) == 0 {
			v = known(v)
		}
		return v
	}
	switch m.Intn(12) {
	case 0:
		if c, ok := m.call(func(r routine) bool { return len(r.out) == 1 && (r.out[0] == k || r.out[0] == open) }, k, depth-1); ok {
			return value{c.src, k, false, func(e *env) any { return c.eval(e).([]any)[0] }}
		}
	case 1:
		on, a, b := m.value(boolean, depth-1), m.value(k, depth-1), m.value(k, depth-1)
		name := "pick"
		if m.Intn(3) == 0 {
			name += "[" + k.name + "]"
		}
		return value{fmt.Sprintf("%s(%s, %s, %s)", name, on.src, a.src, b.src), k, false, func(e *env) any {
			c, x, y := on.eval(e).(bool), a.eval(e), b.eval(e)
			if c {
				return x
			}
			return y
		}}
	case 2:
		a, on := m.value(k, depth-1), m.value(boolean, depth-1)
		if m.Intn(12) > 0 {
			old := on.eval
			on = value{"(" + on.src + " || true)", boolean, false, func(e *env) any { old(e); return true }}
		}
		return value{fmt.Sprintf("need(%s, %s)", a.src, on.src), k, false, func(e *env) any {
			x := a.eval(e)
			must(on.eval(e).(bool))
			return x
		}}
	case 3:
		if p, ok := m.place(func(o *kind) bool { return o == k }); ok {
			return value{p.src, k, false, func(e *env) any { p.at(e); return p.get(e) }}
		}
	case 4:
		return known(m.value(k, depth-1))
	case 5:
		if m.Intn(40) == 0 {
			a := m.value(k, depth-1)
			return value{"failWith(" + a.src + ")", k, false, func(e *env) any { a.eval(e); panic(trap{}) }}
		}
	}
	if m.Intn(6) == 0 {
		if v, ok := m.laterValue(k, depth); ok {
			return v
		}
	}
	if m.Intn(6) == 0 {
		if v, ok := m.moreValue(k, depth); ok {
			return v
		}
	}
	switch k.form {
	case "number":
		return m.number(k, depth)
	case "bool":
		return m.truth(depth)
	case "text":
		return m.text(k, depth)
	case "list":
		a, b := m.value(k, depth-1), m.value(k.elem, depth-1)
		return value{"append(" + a.src + ", " + b.src + ")", k, false, func(e *env) any {
			x := a.eval(e).([]any)
			return append(slices.Clone(x), b.eval(e))
		}}
	}
	return m.literal(k, depth)
}

func (m *maker) number(k *kind, depth int) value {
	switch m.Intn(8) {
	case 0:
		if k == u64 {
			switch m.Intn(5) {
			case 0:
				a := m.value([]*kind{raw, text, label, list}[m.Intn(4)], depth-1)
				return value{"len(" + a.src + ")", k, false, func(e *env) any {
					if s, ok := a.eval(e).(string); ok {
						return number(uint64(len(s)))
					}
					return number(uint64(len(a.eval(e).([]any))))
				}}
			case 1:
				from := []*kind{u8, u40, amount}[m.Intn(3)]
				a := m.value(from, depth-1)
				return value{"uint64(" + a.src + ")", k, a.fixed, a.eval}
			case 2:
				from := []*kind{u128, u256, rights}[m.Intn(3)]
				a := m.value(from, depth-1)
				if m.Intn(3) > 0 {
					a = below(a, 1000)
				}
				return value{"Narrow[uint64](" + a.src + ")", k, false, func(e *env) any { return k.inRange(a.eval(e).(*big.Int)) }}
			case 3:
				a := m.value(pair, depth-1)
				return value{a.src + ".Low()", k, false, func(e *env) any { return new(big.Int).And(a.eval(e).([]any)[0].(*big.Int), number(255)) }}
			case 4:
				a, i := m.value(raw, depth-1), m.index(three)
				return value{"uint64((" + a.src + " + \"xyz\")[" + i.src + "])", k, false, func(e *env) any {
					s := limited(a.eval(e).(string) + "xyz")
					n := i.eval(e).(*big.Int).Int64()
					must(n < int64(len(s)))
					return number(uint64(s[n]))
				}}
			}
		}
		if k == amount && m.Intn(2) == 0 {
			a := m.value(k, depth-1)
			return value{a.src + ".Next()", k, false, func(e *env) any { return new(big.Int).Xor(a.eval(e).(*big.Int), number(1)) }}
		}
		if k == amount {
			a := m.value(u64, depth-1)
			return value{"Amount(" + a.src + ")", k, a.fixed, a.eval}
		}
		a := m.value(u64, depth-1)
		if a.fixed {
			a = known(a)
		}
		a = below(a, 256)
		return value{"Narrow[" + k.name + "](" + a.src + ")", k, false, a.eval}
	case 1:
		a := m.value(k, depth-1)
		if a.fixed && m.Intn(2) == 0 {
			a.src = k.name + "(" + a.src + ")" // a constant with a type
		} else if a.fixed {
			a = known(a)
		}
		return value{"^" + a.src, k, a.fixed, func(e *env) any {
			return new(big.Int).Sub(new(big.Int).Sub(k.limit(), big.NewInt(1)), a.eval(e).(*big.Int))
		}}
	case 2:
		a, b := m.value(k, depth-1), m.value(k, depth-1)
		name, sign := "min", -1
		if m.Intn(2) == 0 {
			name, sign = "max", 1
		}
		if a.fixed && b.fixed {
			a = known(a)
		}
		return value{fmt.Sprintf("%s(%s, %s)", name, a.src, b.src), k, false, func(e *env) any {
			x, y := a.eval(e).(*big.Int), b.eval(e).(*big.Int)
			if x.Cmp(y) == sign {
				return x
			}
			return y
		}}
	}
	op := []string{"+", "-", "*", "/", "%", "&", "|", "^", "&^", "<<", ">>"}[m.Intn(11)]
	a, b := m.value(k, depth-1), m.value(k, depth-1)
	if (op == "<<" || op == ">>") && (k.bits > 64 || m.Intn(2) == 0) {
		b = m.value(u64, depth-1)
	}
	if m.Intn(20) > 0 { // most of them cannot fail
		half := int(k.bits / 2)
		mask := func(v value, op string, n *big.Int) value {
			return value{"(" + v.src + " " + op + " " + n.String() + ")", v.of, v.fixed, func(e *env) any { return calculate(v.of, op, v.eval(e).(*big.Int), n) }}
		}
		if a.fixed {
			a = known(a)
		}
		if b.fixed {
			b = known(b)
		}
		top := new(big.Int).Rsh(k.limit(), 1)
		switch op {
		case "+":
			a, b = mask(a, ">>", big.NewInt(1)), mask(b, ">>", big.NewInt(1))
		case "-":
			a, b = mask(a, "|", top), mask(b, ">>", big.NewInt(1))
		case "*":
			a, b = mask(a, ">>", number(uint64(half))), mask(b, ">>", number(uint64(half)))
		case "/", "%":
			b = mask(b, "|", big.NewInt(1))
		case "<<", ">>":
			b = mask(b, "%", number(uint64(min(k.bits, 200))))
		}
	} else if a.fixed && b.fixed { // it fails in the call and not in the build
		a = known(a)
	}
	if b.fixed && (op == "/" || op == "%" || op == "<<" || op == ">>") {
		b = known(b)
	}
	return value{"(" + a.src + " " + op + " " + b.src + ")", k, false, func(e *env) any {
		x := a.eval(e).(*big.Int)
		return calculate(k, op, x, b.eval(e).(*big.Int))
	}}
}

func calculate(k *kind, op string, x, y *big.Int) any {
	z := new(big.Int)
	switch op {
	case "+":
		return k.inRange(z.Add(x, y))
	case "-":
		return k.inRange(z.Sub(x, y))
	case "*":
		return k.inRange(z.Mul(x, y))
	case "/":
		must(y.Sign() != 0)
		return z.Div(x, y)
	case "%":
		must(y.Sign() != 0)
		return z.Mod(x, y)
	case "&":
		return z.And(x, y)
	case "|":
		return z.Or(x, y)
	case "^":
		return z.Xor(x, y)
	case "&^":
		return z.AndNot(x, y)
	}
	must(y.Cmp(number(uint64(k.bits))) < 0)
	if op == "<<" {
		return z.Mod(z.Lsh(x, uint(y.Uint64())), k.limit())
	}
	return z.Rsh(x, uint(y.Uint64()))
}

func (m *maker) truth(depth int) value {
	switch m.Intn(6) {
	case 0:
		a := m.value(boolean, depth-1)
		return value{"!" + a.src, boolean, a.fixed, func(e *env) any { return !a.eval(e).(bool) }}
	case 1, 2:
		and := m.Intn(2) == 0
		op := map[bool]string{true: "&&", false: "||"}[and]
		a, b := m.value(boolean, depth-1), m.value(boolean, depth-1)
		return value{"(" + a.src + " " + op + " " + b.src + ")", boolean, false, func(e *env) any {
			if a.eval(e).(bool) != and {
				return !and
			}
			return b.eval(e)
		}}
	case 3:
		of := all[m.Intn(len(all))]
		if of == list {
			of = pair
		}
		a, b := m.value(of, depth-1), m.value(of, depth-1)
		if m.Intn(3) == 0 {
			return value{"alike(" + a.src + ", " + b.src + ")", boolean, false, func(e *env) any { x := a.eval(e); return equal(x, b.eval(e)) }}
		}
		same := m.Intn(2) == 0
		op := map[bool]string{true: "==", false: "!="}[same]
		return value{"(" + a.src + " " + op + " " + b.src + ")", boolean, false, func(e *env) any {
			x := a.eval(e)
			return equal(x, b.eval(e)) == same
		}}
	}
	of := []*kind{u64, u64, u8, u40, u128, u256, amount, rights}[m.Intn(8)]
	op := []string{"<", "<=", ">", ">="}[m.Intn(4)]
	a, b := m.value(of, depth-1), m.value(of, depth-1)
	return value{"(" + a.src + " " + op + " " + b.src + ")", boolean, false, func(e *env) any {
		x := a.eval(e).(*big.Int)
		c := x.Cmp(b.eval(e).(*big.Int))
		return map[string]bool{"<": c < 0, "<=": c <= 0, ">": c > 0, ">=": c >= 0}[op]
	}}
}

func (m *maker) text(k *kind, depth int) value {
	switch m.Intn(5) {
	case 0:
		from := map[*kind]*kind{raw: text, text: raw, label: raw}[k]
		a := m.value(from, depth-1)
		return value{k.name + "(" + a.src + ")", k, false, a.eval}
	case 1:
		if k == raw {
			a := m.value(u64, depth-1)
			return value{"Itob(" + a.src + ")", k, false, func(e *env) any { return word(a.eval(e).(*big.Int).Uint64()) }}
		}
	case 2:
		if k != text { // a slice, usually in its bounds
			a, i := m.value(k, depth-1), m.Intn(3)
			j := i + m.Intn(3)
			from, to := strconv.Itoa(i), strconv.Itoa(j)
			if m.Intn(3) == 0 {
				from = "id(" + from + ")"
			}
			if m.Intn(15) > 0 {
				a = value{"(" + a.src + " + \"wxyz\")", k, false, a.eval}
				old := a.eval
				a.eval = func(e *env) any { return limited(old(e).(string) + "wxyz") }
			}
			return value{a.src + "[" + from + ":" + to + "]", k, false, func(e *env) any {
				s := a.eval(e).(string)
				must(j <= len(s))
				return s[i:j]
			}}
		}
	}
	a, b := m.value(k, depth-1), m.value(k, depth-1)
	return value{"(" + a.src + " + " + b.src + ")", k, false, func(e *env) any {
		x := a.eval(e).(string)
		return limited(x + b.eval(e).(string))
	}}
}

func limited(s string) string {
	if len(s) > 900 {
		panic(skip{})
	}
	return s
}

// call writes a call of an earlier function. T stands for of, or for another
// type if the result does not depend on it.
func (m *maker) call(ok func(routine) bool, of *kind, depth int) (expr, bool) {
	if m.left == 0 {
		return expr{}, false
	}
	var found []routine
	for _, r := range m.routines {
		if ok(r) {
			found = append(found, r)
		}
	}
	if len(found) == 0 {
		return expr{}, false
	}
	m.left--
	r := found[m.Intn(len(found))]
	if of == nil {
		of = all[m.Intn(len(all))]
	}
	if of == list { // T can be comparable
		return expr{}, false
	}
	if m.results != nil && len(m.scopes[0]) > 0 && m.scopes[0][0].of == open && r.generic && of != open {
		of = u64
	}
	var args []value
	var src []string
	for _, p := range r.in {
		if p == open {
			p = of
		}
		var a value
		if m.Intn(2) == 0 && p.form != "open" {
			a = m.literal(p, depth)
		} else {
			a = m.value(p, depth)
		}
		args, src = append(args, a), append(src, a.src)
	}
	name := r.name
	if r.generic {
		name += "[" + of.name + "]"
	}
	return expr{name + "(" + strings.Join(src, ", ") + ")", func(e *env) any {
		var in []any
		for _, a := range args {
			in = append(in, a.eval(e))
		}
		return r.run(in, e)
	}}, true
}

// run works on the state of the caller and on variables of its own.
func (r routine) run(in []any, from *env) (out []any) {
	e := &env{map[string]any{}, from.logs}
	for _, name := range stored {
		e.vars[name] = from.vars[name]
	}
	defer func() {
		for _, name := range stored {
			from.vars[name] = e.vars[name]
		}
	}()
	for i, v := range in {
		e.vars[fmt.Sprintf("v%d", i)] = v
	}
	for i, name := range r.names {
		e.vars[name] = r.out[i].zero()
	}
	defer func() {
		if p := recover(); p != nil {
			l, ok := p.(leave)
			if !ok {
				panic(p)
			}
			out = l.values
		}
	}()
	r.body.exec(e)
	return []any{}
}

var stored = []string{"total", "note", "steps"}

func tick(e *env) {
	n := e.vars["steps"].(int) + 1
	if e.vars["steps"] = n; n > 400 {
		panic(skip{}) // it would need more budget than a group has
	}
}
