package compiler

import (
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// A switch compares every value that == does, as a chain of ifs would.
func TestSwitchPairs(t *testing.T) {
	const top = "type Side [2]uint8\ntype Row struct { P Position; Names [2]string }\nfunc at(n uint64) Position { return Position{A: n, B: 1} }\nfunc (p *Position) Take(n uint64) Position { p.A = n; return *p }\n"
	chain := func(name, body, long string) pair { return pair{name, top, body, top, long} }
	comparePairs(t, []pair{
		chain("record", "switch p { case rows[0]: x = 1; case Position{A: 1}, at(y): x = 2; default: x = 3 }",
			"if p == rows[0] { x = 1 } else if p == (Position{A: 1}) || p == at(y) { x = 2 } else { x = 3 }"),
		chain("call", "switch at(x) { case p, at(y): x = 1 }", "{ v := at(x)\nif v == p || v == at(y) { x = 1 } }"),
		chain("array", "switch rows { case [2]Position{p, p}: x = 1 }", "if rows == [2]Position{p, p} { x = 1 }"),
		chain("array of a name", "side := Side{1, 2}\nswitch side { case Side{2, 1}: x = 1 }", "side := Side{1, 2}\nif side == (Side{2, 1}) { x = 1 }"),
		chain("record with texts", "r := Row{P: p}\nswitch r { case Row{Names: [2]string{\"a\", \"b\"}}: x = 1; case r: x = 2 }",
			"r := Row{P: p}\nif r == (Row{Names: [2]string{\"a\", \"b\"}}) { x = 1 } else if r == r { x = 2 }"),
		chain("fixed point", "f := ufixed64x2(1.5)\nswitch f { case 1.25, 1.5: x = 1; case f: x = 2 }", "f := ufixed64x2(1.5)\nif f == 1.25 || f == 1.5 { x = 1 } else if f == f { x = 2 }"),
		chain("biguint", "b := Big(x)\nswitch b { case Big(y): x = 1; case Big(3)*Big(y): x = 2 }", "b := Big(x)\nif b == Big(y) { x = 1 } else if b == Big(3)*Big(y) { x = 2 }"),
		chain("literal", "switch (Position{A: x, B: y}) { case p: x = 1 }", "{ v := Position{A: x, B: y}\nif v == p { x = 1 } }"),
		chain("variable that a case changes", "switch p { case p.Take(x), p: x = 1 }", "{ v := p\nif v == p.Take(x) || v == p { x = 1 } }"),
		{"generic", "func is[T comparable](a, b T) bool { switch a { case b: return true }; return false }\n", "on = is(p, rows[1]) && is(x, y)",
			"func is[T comparable](a, b T) bool { if a == b { return true }; return false }\n", "on = is(p, rows[1]) && is(x, y)"},
	})
}

// What has no == is no subject, and no case has another type.
func TestRejectSwitch(t *testing.T) {
	refusals(t, []struct{ at, body, reason string }{
		{"xs {", "switch xs { case xs: x = 1 }", "E_TYPE: switch needs a value that == compares, and []uint64 has no ==, as in Go: compare the bytes, as in switch Encode(x)"},
		{"xs {", "switch xs { default: x = 1 }", "E_TYPE: switch needs a value that == compares, and []uint64 has no ==, as in Go: compare the bytes, as in switch Encode(x)"},
		{"([2][]", "switch ([2][]uint64{xs, xs}) { default: x = 1 }", "E_TYPE: switch needs a value that == compares, and [2][]uint64 has no ==, as in Go, because it contains []uint64: compare the bytes, as in switch Encode(x)"},
		{"5: x", "switch p { case 5: x = 1 }", "E_TYPE: want a Point case, got uint64"},
		{"row:", "switch p { case row: x = 1 }", "E_TYPE: operator == on Point and Row"},
		{"p:", "switch x { case p: x = 1 }", "E_TYPE: operator == on uint64 and Point"},
		{"1.5: x = 2", "switch f { case 1.5: x = 1; case 1.5: x = 2 }", "E_TYPE: case is repeated"},
	}, func(body string) string { return strings.Replace(hinted, "%s", body, 1) })
	want(t, "E_TYPE", "a {", head+"func is[T any](a, b T) bool { switch a { case b: return true }; return false }\n//tealgo:method\nfunc Run() { Assert(is(1, 2)) }\n"+tail, 0)
	want(t, "E_TYPE", "p {", head+"//tealgo:method\nfunc Run(p pay) { switch p { case p: Trap() } }\n"+tail, 0)
}

// Random switches over records, arrays and numbers have the same logs in Go: the
// subject and the cases before the one that fits run once and in order.
func TestSwitchAsInGo(t *testing.T) {
	for n := range uint64(6) {
		t.Run(fmt.Sprint(n), func(t *testing.T) { t.Parallel(); switches(t, n) })
	}
}

func switches(t *testing.T, seed uint64) {
	r := rand.New(rand.NewPCG(310, seed))
	pick := func(list ...string) string { return list[r.IntN(len(list))] }
	var src strings.Builder
	src.WriteString(`//tealgo:app
package later

type P struct { A, B uint64 }
type L [2]uint64
type N struct { P P; On bool }

func seen(n uint64) uint64 { Log(Itob(n)); return n }
func mk(a, b uint64) P { return P{seen(a), b} }
func list(a, b uint64) L { return L{seen(a), b} }
func nest(p P, on bool) N { return N{P: P{seen(p.A), p.B}, On: on} }
func (p *P) Grow(n uint64) P { p.A += seen(n); return *p }
func (l *L) Turn() L { l[0], l[1] = l[1], seen(l[0]); return *l }
func (n *N) Flip() N { n.On = !n.On; Log(Itob(n.P.A)); return *n }
`)
	number := func() string { return pick("i", "j", "0", "1", "2", "3", "i", "j") }
	values := map[string]func() string{
		"P": func() string {
			return pick("p", "q", "rows[1]", "P{"+number()+", "+number()+"}", "mk("+number()+", "+number()+")", "p.Grow("+number()+")", "(P{B: 1})", "n.P")
		},
		"L": func() string {
			return pick("l", "L{"+number()+"}", "L{1: "+number()+"}", "list("+number()+", "+number()+")", "l.Turn()")
		},
		"N": func() string {
			return pick("n", "N{P: p}", "nest(p, i > j)", "nest(q, true)", "n.Flip()", "N{P: P{"+number()+", 1}, On: true}")
		},
		"uint64": func() string { return pick("i", "p.A", "seen(j)", "seen("+number()+")", "l[1]", "i + j") },
	}
	const methods = 10
	for m := range methods {
		fmt.Fprintf(&src, "//tealgo:method\nfunc M%d(i, j uint64) {\np, q := P{i, j}, P{j, i}\nrows, l, n := [2]P{q, p}, L{i, j}, N{P: q, On: i > 1}\n", m)
		for range 1 + r.IntN(2) {
			of := pick("P", "P", "L", "N", "uint64")
			subject := values[of]()
			if strings.Contains(subject, "{") {
				subject = "(" + subject + ")"
			}
			fmt.Fprintf(&src, "switch %s {\n", subject)
			rest := r.IntN(6)
			for c := range 1 + r.IntN(4) {
				if c == rest {
					src.WriteString("default:\nLog(\"none\")\n")
				}
				var list []string
				for range 1 + r.IntN(3) {
					list = append(list, values[of]())
				}
				fmt.Fprintf(&src, "case %s:\nLog(\"case %d\")\n%s\n", strings.Join(list, ", "), c, pick("p.A++", "q.B += i", "l[0] = 9", "if i > j { break }\nLog(\"end\")"))
			}
			src.WriteString("}\n")
		}
		src.WriteString("for _, x := range [7]uint64{p.A, p.B, q.B, rows[0].A, l[0], l[1], n.P.A} { Log(Itob(x)) }\nif n.On { Log(\"on\") }\n}\n")
	}
	text := src.String() + tail
	all := inGo(t, text)
	if len(all) != methods {
		t.Fatal(len(all))
	}
	for _, o := range levels {
		a, err := BuildWith("later.go", []byte(strings.Replace(text, "//tealgo:app\n", "//tealgo:app extra=3\n", 1)), o)
		if err != nil {
			t.Fatalf("%v\n%s", err, text)
		}
		vm := assembled(t, a)
		for name, runs := range all {
			for k, want := range runs {
				logs, ok := vm.call(selectorOf("m"+name[1:]+"(uint64,uint64)void"), bigEndian(uint64(k/4)), bigEndian(uint64(k%4)))
				got := "fail"
				if ok {
					var hexes []string
					for _, log := range logs {
						hexes = append(hexes, hex.EncodeToString([]byte(log)))
					}
					got = strings.Join(hexes, ",")
				}
				if got != want {
					t.Errorf("%s(%d, %d), %+v:\n got %s\n  Go %s", name, k/4, k%4, o, got, want)
				}
			}
		}
	}
}

// Each planted error in a copy of the front end is noticed.
func TestSeededSwitch(t *testing.T) {
	const tests = "SwitchPairs|RejectSwitch|SwitchAsInGo"
	for _, c := range []struct{ name, file, old, new string }{
		{"variable that a case changes is not copied", "sugar.go", "if slices.ContainsFunc(c.List, b.changes) {", "if slices.ContainsFunc(c.List, b.changes) && false {"},
		{"each variable is copied", "sugar.go", "own != nil {", "false && own != nil {"},
		{"list as a subject", "body.go", "if of := b.growing(subject.Type); of == subject.Type {", "if of := b.growing(subject.Type); false {"},
		{"record with a list as a subject", "body.go", "} else if of != \"\" {\n\t\t\tb.fail(e.Pos(), \"E_TYPE\", \"switch", "} else if false {\n\t\t\tb.fail(e.Pos(), \"E_TYPE\", \"switch"},
	} {
		t.Run(c.name, func(t *testing.T) { planted(t, c.file, c.old, c.new, tests) })
	}
}
