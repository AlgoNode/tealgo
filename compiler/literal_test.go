package compiler

import (
	"encoding/binary"
	"strings"
	"testing"
)

// A short literal and a named array give the program of the long form.
func TestLiteralPairs(t *testing.T) {
	const types = "type Pair struct { N, M uint64 }\ntype Note struct { S string; P [2]Pair }\n"
	comparePairs(t, []pair{
		{"records", types, "a := []Pair{{x, 2}, {M: y}, Pair{3, x}, {}}\nLog(Encode(a))", types, "a := []Pair{Pair{x, 2}, Pair{M: y}, Pair{3, x}, Pair{}}\nLog(Encode(a))"},
		{"arrays", types, "a := [2][3]uint64{{x, y, 1}, {y}}\nLog(Encode(a))", types, "a := [2][3]uint64{[3]uint64{x, y, 1}, [3]uint64{y}}\nLog(Encode(a))"},
		{"three levels", types, "a := [][2][]uint8{{{1}, {}}, {{2, 3}}}\nLog(Encode(a))", types, "a := [][2][]uint8{[2][]uint8{[]uint8{1}, []uint8{}}, [2][]uint8{[]uint8{2, 3}, []uint8{}}}\nLog(Encode(a))"},
		{"in a record", types, "a := []Note{{\"a\", [2]Pair{{x, y}, {1, 2}}}}\nLog(Encode(a))", types, "a := []Note{Note{\"a\", [2]Pair{Pair{x, y}, Pair{1, 2}}}}\nLog(Encode(a))"},
		{"counted", types, "a := [...]Pair{{x, 2}, {y, 3}}\nLog(Encode(a))", types, "a := [2]Pair{Pair{x, 2}, Pair{y, 3}}\nLog(Encode(a))"},
		{"index of texts", "const at = 2\n" + types, "a := []string{at: \"a\", \"b\"}\nLog(Encode(a))", types, "a := []string{\"\", \"\", \"a\", \"b\"}\nLog(Encode(a))"},
		{"index of bools", types, "a := [...]bool{on, 9: on}\nLog(Encode(a))", types, "a := [10]bool{on, false, false, false, false, false, false, false, false, on}\nLog(Encode(a))"},
		{"named array", "type Digest [32]byte\ntype Other Digest\nvar seen = BoxMap[uint64, Digest](\"d\")\nfunc (d Digest) at(i uint64) byte { return d[i] }\nfunc last(d Digest) Digest { d[31]++; return d }",
			"d := last(Digest{1, 2})\nseen[x] = d\nd = seen[y]\nLog(Encode(d.at(x)) + Encode(d) + d[1:3])\nvar o Other\no = Other(d)\nLog(Encode(o == Other{}))\nLog(Encode([32]byte(o)))\nd = Decode[Digest](Itob(x))\nseen.Part(x)[3] = d[4]",
			"var seen = BoxMap[uint64, [32]byte](\"d\")\nfunc at(d [32]byte, i uint64) byte { return d[i] }\nfunc last(d [32]byte) [32]byte { d[31]++; return d }",
			"d := last([32]byte{1, 2})\nseen[x] = d\nd = seen[y]\nLog(Encode(at(d, x)) + Encode(d) + d[1:3])\nvar o [32]byte\no = d\nLog(Encode(o == [32]byte{}))\nLog(Encode(o))\nd = Decode[[32]byte](Itob(x))\nseen.Part(x)[3] = d[4]"},
		{"named list", "type Pairs []Pair\ntype Flags []bool\ntype Bag struct { P Pairs; F Flags }\n" + types,
			"a := Pairs{{x, y}}\na = append(a, Pair{1, 2})\na = append(a, a...)\na = a[1:]\nb := Bag{a, Flags{on}}\nb.F = append(b.F, false)\nb.F = append(b.F, b.F...)\nfor _, one := range b.P { Log(Encode(one)) }\nLog(Encode(b) + Itob(len(a)))",
			"type Bag struct { P []Pair; F []bool }\n" + types,
			"a := []Pair{Pair{x, y}}\na = append(a, Pair{1, 2})\na = append(a, a...)\na = a[1:]\nb := Bag{a, []bool{on}}\nb.F = append(b.F, false)\nb.F = append(b.F, b.F...)\nfor _, one := range b.P { Log(Encode(one)) }\nLog(Encode(b) + Itob(len(a)))"},
	})
}

type (
	fixedFour [4]uint64
	growing64 []uint64
)

func (p *fixedFour) turn(i, j uint64) uint64 {
	p[i], p[j] = p[j]+1, (*p)[i]
	(*p)[0] += p[3]
	return p[i]
}

func (p *growing64) push(n uint64) {
	*p = append(*p, n)
	(*p)[0], (*p)[len(*p)-1] = n, (*p)[0]
	(*p)[len(*p)/2]++
}

// As in Go a pointer to a named array stands for the array in front of an
// index, and one to a named list needs its star.
func TestNamedArrayPointersAsInGo(t *testing.T) {
	const top = `type Four [4]uint64
type Rows []uint64
func (p *Four) turn(i, j uint64) uint64 { p[i], p[j] = p[j] + 1, (*p)[i]; (*p)[0] += p[3]; return p[i] }
func (p *Rows) push(n uint64) { *p = append(*p, n); (*p)[0], (*p)[len(*p)-1] = n, (*p)[0]; (*p)[len(*p)/2]++ }
`
	call := runs(t, top, "i, j uint64", `f := Four{1, 20, 300, 4000}
Log(Itob(f.turn(i, j) + f.turn(j, 1)))
for _, v := range f { Log(Itob(v)) }
var r Rows
for k := range 3 { r.push(i + k) }
r.push(j)
for _, v := range r { Log(Itob(v)) }`, "run(uint64,uint64)void")
	for i := range uint64(5) {
		for j := range uint64(5) {
			var want []string
			func() {
				defer func() {
					if recover() != nil {
						want = nil
					}
				}()
				f := fixedFour{1, 20, 300, 4000}
				a := f.turn(i, j)
				want = append(want, bigEndian(a+f.turn(j, 1)))
				for _, v := range f {
					want = append(want, bigEndian(v))
				}
				var r growing64
				for k := range uint64(3) {
					r.push(i + k)
				}
				r.push(j)
				for _, v := range r {
					want = append(want, bigEndian(v))
				}
			}()
			logs, ok := call(bigEndian(i), bigEndian(j))
			logged(t, "pointers", want, logs, ok)
		}
	}
}

// The interface of a contract has the array and not its name.
func TestNamedArrayInterface(t *testing.T) {
	build := func(types, digest, pairs string) string {
		a, err := BuildWith("p.go", []byte(head+types+"type Pair struct { N, M uint64 }\n//tealgo:method\nfunc Run(d "+digest+", p "+pairs+") "+digest+" { Assert(len(p) > 0); return d }\n"+tail), Options{})
		if err != nil {
			t.Fatal(err)
		}
		return string(a.Files["approval.bin"]) + string(a.Files["contract.arc56.json"])
	}
	named := build("type Digest [32]byte\ntype Pairs []Pair\n", "Digest", "Pairs")
	if plain := build("", "[32]byte", "[]Pair"); named != plain || !strings.Contains(named, "byte[32]") {
		t.Fatalf("%q\n%q", named, plain)
	}
}

// The elements of literals stand where Go puts them.
func TestLiteralsAsInGo(t *testing.T) {
	type pair struct{ N, M uint64 }
	call := runs(t, "type Pair struct { N, M uint64 }\nfunc next(n uint64) uint64 { Log(Itob(n)); return n + 1 }\nconst at = 3\n", "x uint64", `a := [...]uint64{next(x), at: next(x + 5), next(x + 9), 7: 1}
for _, v := range a { Log(Itob(v)) }
b := [][2]Pair{{{x, 1}, {M: 2}}, {1: {N: 3}}}
for _, c := range b { for _, p := range c { Log(Itob(p.N)); Log(Itob(p.M)) } }
c := []uint64{1: x, x, 4: 9}
for _, v := range c { Log(Itob(v)) }`, "run(uint64)void")
	for _, x := range []uint64{0, 1, 1 << 40} {
		var want []string
		log := func(n uint64) { want = append(want, string(binary.BigEndian.AppendUint64(nil, n))) }
		next := func(n uint64) uint64 { log(n); return n + 1 }
		const at = 3
		a := [...]uint64{next(x), at: next(x + 5), next(x + 9), 7: 1}
		for _, v := range a {
			log(v)
		}
		b := [][2]pair{{{x, 1}, {M: 2}}, {1: {N: 3}}}
		for _, c := range b {
			for _, p := range c {
				log(p.N)
				log(p.M)
			}
		}
		c := []uint64{1: x, x, 4: 9}
		for _, v := range c {
			log(v)
		}
		logs, ok := call(bigEndian(x))
		logged(t, "literals", want, logs, ok)
	}
}

func TestRejectLiterals(t *testing.T) {
	const bare = "only the elements of an array literal can leave out their type, as in []T{{...}}, write it here"
	refusals(t, []struct{ at, body, reason string }{
		{"{1, 2", "row = Row{P: {1, 2, on}}", "E_SYNTAX: " + bare},
		{"{1, 2, on", "rows := [][]Row{{{who, 1, 2, {1, 2, on}}}}; _ = rows", "E_SYNTAX: " + bare},
		{"{1}", "a := []uint64{{1}}; _ = a", "E_TYPE: uint64 has no literal of this form"},
		{"...]", "var a [...]uint64; _ = a", "E_SYNTAX: only a literal such as [...]T{...} counts its elements, write the length here"},
		{"...]", "a := [...]uint64{}; _ = a", "E_ABI: an array holds 1 to 65535 elements"},
		{"x: 1", "a := [3]uint64{x: 1}; _ = a", "E_TYPE: the index of a value in an array literal is a constant number"},
		{"1: 2", "a := [3]uint64{1: 1, 1: 2}; _ = a", "E_TYPE: index 1 has two values"},
		{"3: 2", "a := [3]uint64{1: 1, 3: 2}; _ = a", "E_TYPE: [3]uint64 literal holds 4 values, the last index is 2"},
		{"70000", "a := []uint64{70000: 2}; _ = a", "E_TYPE: an array holds at most 65535 elements"},
		{"data)", "a := [4]byte(data); _ = a", "E_TYPE: cannot convert bytes to [4]byte, write Decode[[4]byte](x), which fails if they do not encode one"},
	}, func(body string) string { return strings.Replace(hinted, "%s", body, 1) })
	refusals(t, []struct{ at, body, reason string }{
		{"return", "type Tag [4]byte\ntype Sum [4]byte\nfunc f() Tag { return Sum{} }", "E_TYPE: result 1: want Tag, got Sum, convert it with Tag(...)"},
		{"== b", "type Tag [4]byte\ntype Sum [4]byte\nfunc f(a Tag, b Sum) bool { return a == b }", "E_TYPE: operator == on Tag and Sum, convert the Sum with Tag(...)"},
		{"Tag\n", "type Tag [2]Tag\n", "E_CYCLE: type Tag contains itself"},
		{"p[0]", "type Rows []uint64\nfunc (p *Rows) f() { p[0] = 1 }", "E_TYPE: p is a pointer, write (*p)[i] for an element"},
		{"p[0]", "type Rows []uint64\nfunc (p *Rows) f() uint64 { return p[0] }", "E_TYPE: p is a pointer, write (*p)[i] for an element"},
		{"p[0]", "type Rows []uint64\nfunc (p *Rows) f() { p[0]++ }", "E_TYPE: p is a pointer, write (*p)[i] for an element"},
		{"p {", "type Two [2]uint64\nfunc (p *Two) f() { for i := range p { p[i] = 1 } }", "E_TYPE: p is a pointer, write *p for a copy of the whole value"},
	}, func(top string) string { return head + top + "\n//tealgo:method\nfunc Run() {}\n" + tail })
}
