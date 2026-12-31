package compiler

import (
	"strings"
	"testing"
)

const (
	choose     = "func choose[T uint64 | bool | address | Position](c bool, a, b T) T { if c { return a }\nreturn b }\n"
	chooseLong = "func chooseN(c bool, a, b uint64) uint64 { if c { return a }\nreturn b }\n"
	chooseP    = "func chooseP(c bool, a, b Position) Position { if c { return a }\nreturn b }\n"
	chooseB    = "func chooseB(c bool, a, b bool) bool { if c { return a }\nreturn b }\n"
	higher     = "func higher[T uint64 | State | Small](a, b T) T { if a > b { return a }\nreturn b }\n"
	higherN    = "func higherN(a, b uint64) uint64 { if a > b { return a }\nreturn b }\n"
	higherS    = "func higherS(a, b State) State { if a > b { return a }\nreturn b }\n"
	higherT    = "func higherT(a, b Small) Small { if a > b { return a }\nreturn b }\n"
)

// A generic function is one written out function for each set of types.
func TestGenericsEqualFunctions(t *testing.T) {
	comparePairs(t, []pair{
		{"inferred", choose, "x = choose(on, x, y)", chooseLong, "x = chooseN(on, x, y)"},
		{"several types", choose, "x = choose(on, x, y)\np = choose(on, p, rows[1])\non = choose(on, on, x > y)\nx = choose(on, y, x)",
			chooseLong + chooseP + chooseB, "x = chooseN(on, x, y)\np = chooseP(on, p, rows[1])\non = chooseB(on, on, x > y)\nx = chooseN(on, y, x)"},
		{"explicit", choose, "x = choose[uint64](on, x, 3)\non = choose[bool](on, true, on)", chooseLong + chooseB, "x = chooseN(on, x, 3)\non = chooseB(on, true, on)"},
		{"numbers", higher, "x = higher(x, 3) + higher(3, x)", higherN, "x = higherN(x, 3) + higherN(3, x)"},
		{"two numbers", higher, "x = higher(3, 4)", higherN, "x = higherN(3, 4)"},
		{"named numbers", higher, "s = higher(s, 3)\ns = higher(2, s)\ns = higher(Open, s)", higherS, "s = higherS(s, 3)\ns = higherS(2, s)\ns = higherS(Open, s)"},
		{"small numbers", higher, "x = Btoi(Encode(higher(Narrow[Small](x), 200)))", higherT, "x = Btoi(Encode(higherT(Narrow[Small](x), 200)))"},
		{"scratch slots", "func put[T uint64 | bytes](v T) T { ScratchPut(4, v)\nreturn ScratchGet[T](4) }", "x = put(x)\nx += len(put(Itob(y)))",
			"func putN(v uint64) uint64 { ScratchPut(4, v)\nreturn ScratchGet[uint64](4) }\nfunc putB(v bytes) bytes { ScratchPut(4, v)\nreturn ScratchGet[bytes](4) }", "x = putN(x)\nx += len(putB(Itob(y)))"},
		{"explicit number type", higher, "s = higher[State](2, 3)", higherS, "s = higherS(2, 3)"},
		{"arguments once and in order", higher, "x = higher(next(x), next(y))", higherN, "x = higherN(next(x), next(y))"},
		{"two parameters", "func swap[A, B any](a A, b B) (B, A) { return b, a }", "x, on = swap(on, x)\ns, p = swap(p, s)",
			"func swapA(a bool, b uint64) (uint64, bool) { return b, a }\nfunc swapB(a Position, b State) (State, Position) { return b, a }", "x, on = swapA(on, x)\ns, p = swapB(p, s)"},
		{"part of the types", "func to[B uint64 | bytes, A any](a A) B { return Decode[B](Encode(a)) }", "x = to[uint64](s)", "func to(a State) uint64 { return Decode[uint64](Encode(a)) }", "x = to(s)"},
		{"fixed array", "func at[T any](list [2]T, i uint64) T { return list[i] }", "p = at(rows, x)", "func at(list [2]Position, i uint64) Position { return list[i] }", "p = at(rows, x)"},
		{"dynamic array", "func last[T any](list []T) T { return list[len(list)-1] }", "p = last(list)", "func last(list []Position) Position { return list[len(list)-1] }", "p = last(list)"},
		{"range", "func count[T comparable](list []T, v T) (n uint64) { for _, e := range list { if e == v { n++ } }\nreturn }\n",
			"x = count(append([]uint64{x}, y), 3)", "func count(list []uint64, v uint64) (n uint64) { for _, e := range list { if e == v { n++ } }\nreturn }", "x = count(append([]uint64{x}, y), 3)"},
		{"locals", "func pass[T any](v T) T { var zero T\nw := zero\nw = v\nl := [2]T{w, zero}\nreturn l[0] }", "p = pass(p)\nx = pass(x)",
			"func passP(v Position) Position { var zero Position\nw := zero\nw = v\nl := [2]Position{w, zero}\nreturn l[0] }\nfunc passN(v uint64) uint64 { var zero uint64\nw := zero\nw = v\nl := [2]uint64{w, zero}\nreturn l[0] }", "p = passP(p)\nx = passN(x)"},
		{"encode and decode", "func copied[T any](v T) T { return Decode[T](Encode(v)) }", "p = copied(p)\non = copied(on)",
			"func copiedP(v Position) Position { return Decode[Position](Encode(v)) }\nfunc copiedB(v bool) bool { return Decode[bool](Encode(v)) }", "p = copiedP(p)\non = copiedB(on)"},
		{"comparable records", "func alike[T comparable](a, b T) bool { return a == b }", "on = alike(p, p) != alike(rows, rows)", "func alike1(a, b Position) bool { return a == b }\nfunc alike2(a, b [2]Position) bool { return a == b }", "on = alike1(p, p) != alike2(rows, rows)"},
		{"comparable", "func index[T comparable](a, b, c T) uint64 { if a == b { return 0 }\nif a != c { return 2 }\nreturn 1 }", "x = index(s, 1, Open)\nx += index(who, who, who)",
			"func indexS(a, b, c State) uint64 { if a == b { return 0 }\nif a != c { return 2 }\nreturn 1 }\nfunc indexA(a, b, c address) uint64 { if a == b { return 0 }\nif a != c { return 2 }\nreturn 1 }", "x = indexS(s, 1, Open)\nx += indexA(who, who, who)"},
		{"generic in generic", higher + "func highest[T uint64 | State](a, b, c T) T { return higher(higher(a, b), c) }", "x = highest(x, y, 3)\ns = highest(s, 1, 2)",
			higherN + higherS + "func highestN(a, b, c uint64) uint64 { return higherN(higherN(a, b), c) }\nfunc highestS(a, b, c State) State { return higherS(higherS(a, b), c) }", "x = highestN(x, y, 3)\ns = highestS(s, 1, 2)"},
		{"same name inside", "func first[T any](v T) T { return v }\nfunc other[T any](v T) uint64 { b := first(v)\na := first(uint64(1))\nvar c T\nc = b\n_ = c\nreturn a }", "x = other(p)",
			"func firstN(v uint64) uint64 { return v }\nfunc firstP(v Position) Position { return v }\nfunc other(v Position) uint64 { b := firstP(v)\na := firstN(uint64(1))\nvar c Position\nc = b\n_ = c\nreturn a }", "x = other(p)"},
		{"called by a function", higher + "func f(n uint64) uint64 { return higher(n, 7) }", "x = f(x)", higherN + "func f(n uint64) uint64 { return higherN(n, 7) }", "x = f(x)"},
		{"conversion", "func up[T uint64 | State](v T, n uint64) T { v += T(n)\nv++\nreturn v * 2 }", "s = up(s, x)\nx = up(x, y)",
			"func upS(v State, n uint64) State { v += State(n)\nv++\nreturn v * 2 }\nfunc upN(v uint64, n uint64) uint64 { v += uint64(n)\nv++\nreturn v * 2 }", "s = upS(s, x)\nx = upN(x, y)"},
		{"declared constraint", "type Number interface { uint64 | State }\ntype Any interface { Number | bool }\nfunc sum[T Number](a, b T) T { return a + b }\nfunc id[T Any](v T) T { return v }", "x = sum(x, y)\ns = sum(s, 1)\non = id(on)",
			"func sumN(a, b uint64) uint64 { return a + b }\nfunc sumS(a, b State) State { return a + b }\nfunc id(v bool) bool { return v }", "x = sumN(x, y)\ns = sumS(s, 1)\non = id(on)"},
		{"all types over a number type", "type Share uint64\nfunc up[T ~uint64](v T, n uint64) T { v += T(n)\nv++\nreturn v * 2 }", "s = up(s, x)\nx = up(x, y)\nx += uint64(up[Share](3, 4)) + up(5, 6)",
			"type Share uint64\nfunc upS(v State, n uint64) State { v += State(n)\nv++\nreturn v * 2 }\nfunc upN(v uint64, n uint64) uint64 { v += uint64(n)\nv++\nreturn v * 2 }\nfunc upH(v Share, n uint64) Share { v += Share(n)\nv++\nreturn v * 2 }",
			"s = upS(s, x)\nx = upN(x, y)\nx += uint64(upH(3, 4)) + upN(5, 6)"},
		{"types over several number types", "type Number interface { ~uint64 | ~uint8 }\ntype One interface { ~uint8 }\ntype Any interface { Number | bool }\nfunc top[T Number](a, b T) T { return max(a, b) }\nfunc id[T Any](v T) T { return v }\nfunc more[T One](v T) T { return top(id(v), 9) }",
			"s = top(s, 1)\nx = top(x, uint64(s))\non = id(on)\nx += Btoi(Encode(more(Narrow[Small](x)))) + Btoi(Encode(more(Narrow[uint8](y))))",
			"func topS(a, b State) State { return max(a, b) }\nfunc topN(a, b uint64) uint64 { return max(a, b) }\nfunc id(v bool) bool { return v }\nfunc moreT(v Small) Small { return topT(idT(v), 9) }\nfunc topT(a, b Small) Small { return max(a, b) }\nfunc idT(v Small) Small { return v }\nfunc moreB(v uint8) uint8 { return topB(idB(v), 9) }\nfunc topB(a, b uint8) uint8 { return max(a, b) }\nfunc idB(v uint8) uint8 { return v }",
			"s = topS(s, 1)\nx = topN(x, uint64(s))\non = id(on)\nx += Btoi(Encode(moreT(Narrow[Small](x)))) + Btoi(Encode(moreB(Narrow[uint8](y))))"},
		{"type over a declared type", "type Vote State\nfunc id[T ~uint64 | bool](v T) T { return v }", "x = uint64(id(Vote(x)))", "type Vote State\nfunc id(v Vote) Vote { return v }", "x = uint64(id(Vote(x)))"},
		{"storage", "func stored[T any](who address, v T) T { _ = positions.Delete(who)\nreturn v }", "x = stored(who, x)", "func stored(who address, v uint64) uint64 { _ = positions.Delete(who)\nreturn v }", "x = stored(who, x)"},
		{"conversions both ways", "type Row [2]uint64\nfunc swap[T Position | Row, B bool, S string](v T, on B, s S) T { if bool(on) && len(string(s)) > 1 { var zero T\nreturn zero }\nreturn T(v) }\nfunc first[T Position](v T) uint64 { return Position(v).A + Position(T{A: 2}).A }", "p = swap[Position, bool, string](p, on, \"ab\")\nx = first(p)",
			"func swap(v Position, on bool, s string) Position { if on && len(s) > 1 { var zero Position\nreturn zero }\nreturn v }\nfunc first(v Position) uint64 { return v.A + Position{A: 2}.A }", "p = swap(p, on, \"ab\")\nx = first(p)"},
		{"append of another name", "type Ones []uint64\ntype Twos []uint64\nfunc all[T Ones](v T, w Ones) T { return append(v, w...) }", "a, b := Ones{x}, Twos{y, x}\na = append(all(a, a), b...)\nx = a[3]",
			"func all(v, w []uint64) []uint64 { return append(v, w...) }", "a, b := []uint64{x}, []uint64{y, x}\na = append(all(a, a), b...)\nx = a[3]"},
		{"no parameter of the type", "func blank[T any]() T { var v T\nreturn v }", "s = blank[State]()\np = blank[Position]()", "func blankS() State { var v State\nreturn v }\nfunc blankP() Position { var v Position\nreturn v }", "s = blankS()\np = blankP()"},
		{"method of a field", choose + take, "q := choose(on, p, rows[0])\nx = q.Take()", chooseP + takeLong, "q := chooseP(on, p, rows[0])\nx, q = take(q)"},
	})
}

// refusals has the ID of an error, the text it stands at, a part of its text,
// declarations and a body.
func TestRejectGenerics(t *testing.T) {
	for _, c := range [][5]string{
		// The declaration has to be right for every type, called or not.
		{"E_TYPE", "v) }", "holds uint64 or bytes, not T, when T is bool", "func f[T uint64 | bool](v T) { ScratchPut(4, v) }", ""},
		{"E_TYPE", "v) }", "holds uint64 or bytes, not T", "func f[T ~uint64](v T) { ScratchPut(4, v) }", ""},
		{"E_TYPE", "T](4)", "holds uint64 or bytes, not T", "func f[T State]() T { return ScratchGet[T](4) }", ""},
		{"E_TYPE", "> b", "when T is bool", "func f[T uint64 | bool](a, b T) bool { return a > b }", ""},
		{"E_TYPE", "+ b }", "when T is Position", "func f[T uint64 | Position](a, b T) T { return a + b }", ""},
		{"E_TYPE", "A }", "T has no field A, when T is uint64", "func f[T uint64 | Position](a T) uint64 { return a.A }", ""},
		{"E_TYPE", "A }", "T has no field A", "func f[T Position](a T) uint64 { return a.A }", ""},
		{"E_TYPE", "+ a", "operator + is not defined on T", "func f[T any](a T) T { return a + a }", ""},
		{"E_TYPE", "== a", "operator == is not defined on T", "func f[T any](a T) bool { return a == a }", ""},
		{"E_TYPE", "< a", "operator < is not defined on T", "func f[T comparable](a T) bool { return a < a }", ""},
		{"E_TYPE", "return a }", "result 1: want uint64, got T", "func f[T uint64 | State](a T) uint64 { return a }", ""},
		{"E_TYPE", "return a }", "want B, got A", "func f[A, B uint64 | State](a A) B { return a }", ""},
		{"E_TYPE", "return x }", "want T, got uint64", "func f[T uint64](a T, x uint64) T { return x }", ""},
		{"E_TYPE", "g(a)", "T of g cannot be T, only uint64, when T is bool", "func g[T uint64](a T) T { return a }\nfunc f[T uint64 | bool](a T) T { return g(a) }", ""},
		{"E_TYPE", "g(a)", "has to be comparable", "func g[T comparable](a T) T { return a }\nfunc f[T any](a T) T { return g(a) }", ""},
		{"E_NAME", "nope", "nope", "func f[T any](a T) T { return nope }", ""},
		{"E_FLOW", "}\n//", "missing return", "func f[T any](a T) T { }\n//", ""},
		{"E_CYCLE", "f[T any]", "f calls itself", "func f[T any](a T) T { return f(a) }", "x = f(x)"},
		{"E_CYCLE", "f[T any]", "f calls itself", "func f[T any](a T) uint64 { return g([2]T{a, a}) }\nfunc g[T any](a T) uint64 { return f(a) }", "x = f(x)"},
		// Calls.
		{"E_TYPE", "choose(on, p.Data, p.Data)", "T of choose cannot be bytes, only uint64 | bool | address | Position", choose, "_ = choose(on, p.Data, p.Data)"},
		{"E_TYPE", "bytes]", "T of choose cannot be bytes", choose, "_ = choose[bytes](on, p.Data, p.Data)"},
		{"E_TYPE", "on)", "want uint64, got bool", choose, "x = choose(on, x, on)"},
		{"E_TYPE", "5)", "want bool", choose, "on = choose(on, on, 5)"},
		{"E_TYPE", "s)", "want uint64, got State", higher, "x = higher(x, s)"},
		{"E_TYPE", "300)", "literal does not fit Small", higher, "_ = higher(Narrow[Small](x), 300)"},
		{"E_TYPE", "higher(x)", "takes 2 arguments, got 1", higher, "x = higher(x)"},
		{"E_TYPE", "bool]", "has 1 type parameters, got 2 types", higher, "x = higher[uint64, bool](x, x)"},
		{"E_TYPE", "blank()", "the arguments do not tell T, write blank[...](...)", "func blank[T any]() T { var v T\nreturn v }", "x = blank()"},
		{"E_TYPE", "x)", "does not match", "func at[T any](l []T) T { return l[0] }", "x = at(x)"},
		{"E_TYPE", "rows)", "does not match", "func at[T any](l [3]T) T { return l[0] }", "p = at(rows)"},
		{"E_TYPE", "eq(list, list)", "has to be comparable with ==, []Position is not", "func eq[T comparable](a, b T) bool { return a == b }", "on = eq(list, list)"},
		{"E_TYPE", "== b", "operator == is not defined on [2]T, as in Go, because it contains T", "func f[T any](a, b [2]T) bool { return a == b }", ""},
		{"E_NAME", "Nope]", "unknown type Nope", higher, "x = higher[Nope](1, 2)"},
		{"E_TYPE", "uint64](x)", "next takes no type arguments", "", "x = next[uint64](x)"},
		{"E_TYPE", "higher\n", "higher", higher, "f := higher\n"},
		{"E_TYPE", "higher[uint64]\n", "higher", higher, "f := higher[uint64]\n"},
		// A type parameter is no other type, not even the one that its constraint lists.
		{"E_TYPE", "return a }", "result 1: want bool, got T, convert it with bool(...)", "func f[T bool](a T) bool { return a }", ""},
		{"E_TYPE", "return x }", "want T, got bytes, convert it with T(...)", "func f[T bytes](a T, x bytes) T { return x }", ""},
		{"E_TYPE", "a\n_", "x is string, not T, convert it with string(...)", "func f[T string](a T) { var x string = a\n_ = x }", ""},
		{"E_TYPE", "a)", "want address, got T, convert it with address(...)", "func g(a address) {}\nfunc f[T address](a T) { g(a) }", ""},
		{"E_TYPE", "return a }", "want biguint, got T, convert it with biguint(...)", "func f[T biguint](a T) biguint { return a }", ""},
		{"E_TYPE", "return a }", "want Position, got T, convert it with Position(...)", "func f[T Position](a T) Position { return a }", ""},
		{"E_TYPE", "return a }", "want Row, got T, convert it with Row(...)", "type Row [2]uint64\nfunc f[T Row](a T) Row { return a }", ""},
		{"E_TYPE", "A }", "T has no field A, convert it with Position(...)", "func f[T Position](a T) uint64 { return a.A }", ""},
		{"E_TYPE", "== x", "operator == on T and bool, convert the bool with T(...)", "func f[T bool](a T, x bool) bool { return a == x }", ""},
		{"E_TYPE", "a:", "want bool, got T, convert it with bool(...)", "func f[T bool](a T) { switch { case a: } }", ""},
		{"E_TYPE", "a:", "want bool, got T, convert it with bool(...)", "func f[T bool](a T, on bool) { switch { case on, a: } }", ""},
		{"E_TYPE", "T = 1", "a constant cannot have the type T, as in Go", "func f[T uint64](a T) { const c T = 1 }", ""},
		{"E_TYPE", "T(1)", "T(...) is no constant, as in Go", "func f[T uint64](a T) { const c = T(1) }", ""},
		{"E_TYPE", "a[1:]", "T has no slices: the types of its constraint are over different types", "func f[T []uint64 | [3]uint64](a T) []uint64 { return a[1:] }", ""},
		{"E_TYPE", "T{", "T has no literal: the types of its constraint have different forms", "func f[T []uint64 | [3]uint64]() T { return T{1, 2, 3} }", ""},
		// Declarations.
		{"E_TYPE", "~biguint", "~ stands before a number type, bool, string, bytes or address, not before biguint", "func f[T ~biguint](a T) {}", ""},
		{"E_TYPE", "~Position", "not before Position", "func f[T uint64 | ~Position](a T) {}", ""},
		{"E_TYPE", "~State", "State is a type over uint64 itself, write ~uint64", "func f[T ~State](a T) {}", ""},
		{"E_NAME", "nope](", "unknown type nope", "func f[T ~nope](a T) {}", ""},
		{"E_TYPE", "State](", "the constraint lists State twice, ~uint64 has it too", "func f[T ~uint64 | State](a T) {}", ""},
		{"E_TYPE", "~uint64](", "the constraint lists uint64 twice, ~uint64 has it too", "func f[T uint64 | ~uint64](a T) {}", ""},
		{"E_TYPE", "~uint8](", "the constraint lists ~uint8 twice", "func f[T ~uint8 | ~uint8](a T) {}", ""},
		{"E_PARSE", "~uint64)", "", "func f(a ~uint64) {}", ""},
		// The body has to be right for a type that nobody has declared yet.
		{"E_TYPE", "return a }", "result 1: want uint64, got T", "func f[T ~uint64](a T) uint64 { return a }", ""},
		{"E_TYPE", "> b", "when T is bool", "func f[T ~uint64 | bool](a, b T) bool { return a > b }", ""},
		{"E_TYPE", "300 }", "literal does not fit T, when T is ~uint8", "func f[T ~uint64 | ~uint8](a T) T { return a + 300 }", ""},
		{"E_TYPE", "g(a)", "T of g cannot be T, only uint64 | State", "func g[T uint64 | State](a T) T { return a }\nfunc f[T ~uint64](a T) T { return g(a) }", ""},
		{"E_TYPE", "f(p.Data)", "T of f cannot be bytes, only ~uint64 | ~uint8", "func f[T ~uint64 | ~uint8](a T) T { return a }", "_ = f(p.Data)"},
		{"E_TYPE", "f(Narrow", "T of f cannot be Small, only ~uint64", "func f[T ~uint64](a T) T { return a }", "_ = f(Narrow[Small](x))"},
		{"E_TYPE", "s)", "want uint64, got State", "func f[T ~uint64](a, b T) T { return a + b }", "x = f(x, s)"},
		{"E_SYNTAX", "interface", "a constraint is any, comparable or types with | between them", "func f[T interface{ uint64 | bool }](a T) {}", ""},
		{"E_TYPE", "any | uint64", "stand alone", "func f[T any | uint64](a T) {}", ""},
		{"E_TYPE", "uint64](", "twice", "func f[T uint64 | bool | uint64](a T) {}", ""},
		{"E_NAME", "uint64 any", "conflicts", "func f[uint64 any](a uint64) {}", ""},
		{"E_NAME", "next any", "conflicts", "func f[next any](a next) {}", ""},
		{"E_NAME", "_ any", "conflicts", "func f[_ any](a uint64) {}", ""},
		{"E_NAME", "T bool", "conflicts", "func f[T any, T bool](a T) {}", ""},
		{"E_NAME", "T := 1", "conflicts", "func f[T any](a T) { T := 1\n_ = T }", ""},
		{"E_NAME", "nope]", "unknown type nope", "func f[T nope](a T) {}", ""},
		{"E_SYNTAX", "Pair[T any]", "", "type Pair[T any] struct { A T }", ""},
		{"E_SYNTAX", "T any", "a method has no type parameters", "func (p Position) F[T any](a T) {}", ""},
		{"E_CYCLE", "A | bool", "", "type A interface { A | bool }\nfunc f[T A](a T) {}", ""},
		{"E_TYPE", "N) {", "N is a constraint for type parameters", "type N interface { uint64 | bool }\nfunc f(a N) {}", ""},
		{"E_DIRECTIVE", "//tealgo:method\nfunc F[", "an entry point has no type parameters", "//tealgo:method\nfunc F[T any](a T) {}", ""},
	} {
		src := methodic(c[3], c[4])
		want(t, c[0], c[1], src, strings.Index(src, "return n % 2 }\n")+15)
		says(t, src, c[2])
	}
}

// A package can export a generic function and a constraint. Its own check covers
// both without a contract.
func TestSharedGenerics(t *testing.T) {
	const own = lib + "own\ntype Row struct { A uint64 }\ntype Kind uint64\nconst Good Kind = 3\ntype Number interface { uint64 | Kind }\n" +
		"func Max[T Number](a, b T) T { return pick(a > b, a, b) }\nfunc pick[T any](c bool, a, b T) T { if c { return a }\nreturn b }\nfunc Same[T any](v T) T { return v }\n"
	files := module("own/a.go", own)
	build := func(top, body string) (*Artifact, error) {
		return BuildWith("c.go", []byte(head+"import \"example.com/m/own\"\n"+top+"\n//tealgo:method\nfunc Run(r own.Row, k own.Kind, x uint64) uint64 {\n"+body+"\n}\n"+tail), Options{Module: files, Plain: true})
	}
	short, err := build("type Row struct { B uint64 }\nfunc low[T own.Number](a T) T { return own.Max(a, 3) - 1 }",
		"return low(x) + uint64(low(own.Good)) + own.Same(r).A + own.Same(Row{B: 1}).B + own.Max[uint64](x, 5)")
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"low[uint64]", "low[own.Kind]", "own.Max[uint64]", "own.pick[own.Kind]", "own.Same[Row]", "own.Same[own.Row]"} {
		if strings.Count(string(short.Files["approval.teal"]), "\nf_"+label+":\n") != 1 {
			t.Errorf("no label %s:\n%s", label, short.Files["approval.teal"])
		}
	}
	long, err := BuildWith("c.go", []byte(head+"type Row struct { A uint64 }\ntype Mine struct { B uint64 }\nfunc lowN(a uint64) uint64 { return maxN(a, 3) - 1 }\nfunc lowK(a uint64) uint64 { return maxK(a, 3) - 1 }\n"+
		"func maxN(a, b uint64) uint64 { return pickN(a > b, a, b) }\nfunc maxK(a, b uint64) uint64 { return pickK(a > b, a, b) }\n"+
		"func pickN(c bool, a, b uint64) uint64 { if c { return a }\nreturn b }\nfunc pickK(c bool, a, b uint64) uint64 { if c { return a }\nreturn b }\nfunc sameR(v Row) Row { return v }\nfunc sameM(v Mine) Mine { return v }\n"+
		"//tealgo:method\nfunc Run(r Row, k uint64, x uint64) uint64 {\nreturn lowN(x) + lowK(3) + sameR(r).A + sameM(Mine{B: 1}).B + maxN(x, 5)\n}\n"+tail), Options{Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(short.Files["approval.bin"]) != string(long.Files["approval.bin"]) {
		t.Error("other bytes")
	}
	for _, c := range [][3]string{
		{"", "return own.pick(true, x, x)", "E_NAME: pick is not exported by package example.com/m/own"},
		{"", "return own.Max(true, false)", "E_TYPE: T of own.Max cannot be bool, only uint64 | own.Kind"},
		{"func f(x own.Number) {}", "return 1", "E_TYPE: own.Number is a constraint for type parameters"},
		{"type N interface { uint64 | Nope }", "return 1", "E_NAME: unknown type Nope"},
		{"type N interface { uint64 | bool | uint64 }", "return 1", "E_TYPE: the constraint lists uint64 twice"},
	} {
		if _, err := build(c[0], c[1]); err == nil || !strings.Contains(err.Error(), c[2]) {
			t.Errorf("got %v, want %s", err, c[2])
		}
	}
	const bad = lib + "own\nfunc Sum[T uint64 | bool](a, b T) T { return a + b }\n"
	if err := Check("example.com/m/bad", Options{Module: module("bad/a.go", bad)}); err == nil || !strings.Contains(err.Error(), "when T is bool") {
		t.Errorf("got %v", err)
	}
}

// A constraint of a package accepts number types that only the contract knows.
func TestSharedOwnNumbers(t *testing.T) {
	const own = lib + "own\ntype Number interface { ~uint64 | ~uint256 }\nfunc Most[T Number](a T) T { return least(max(a, 4)) }\nfunc least[T Number](a T) T { return min(a, 200) }\n"
	const top = "type Shares uint64\ntype Money uint256\ntype Odd uint8\n"
	build := func(imports, body string) (*Artifact, error) {
		return BuildWith("c.go", []byte(head+imports+top+"\n//tealgo:method\nfunc Run(s Shares, m Money, o Odd, x uint64) (Shares, Money, uint64) {\n"+body+"\n}\n"+tail), Options{Module: module("own/a.go", own), Plain: true})
	}
	short, err := build("import \"example.com/m/own\"\nfunc low[T own.Number](a T) T { return max(own.Most(a), 5) }\n", "return low(s), low(m), own.Most(x)")
	if err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"low[Shares]", "own.Most[Money]", "own.least[Shares]", "own.least[uint64]"} {
		if strings.Count(string(short.Files["approval.teal"]), "\nf_"+label+":\n") != 1 {
			t.Errorf("no label %s:\n%s", label, short.Files["approval.teal"])
		}
	}
	long, err := build("func lowS(a Shares) Shares { return max(mostS(a), 5) }\nfunc lowM(a Money) Money { return max(mostM(a), 5) }\n"+
		"func mostS(a Shares) Shares { return leastS(max(a, 4)) }\nfunc leastS(a Shares) Shares { return min(a, 200) }\nfunc mostM(a Money) Money { return leastM(max(a, 4)) }\nfunc leastM(a Money) Money { return min(a, 200) }\n"+
		"func mostN(a uint64) uint64 { return leastN(max(a, 4)) }\nfunc leastN(a uint64) uint64 { return min(a, 200) }\n", "return lowS(s), lowM(m), mostN(x)")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"approval.bin", "contract.arc56.json"} {
		if string(short.Files[file]) != string(long.Files[file]) {
			t.Errorf("other %s", file)
		}
	}
	if _, err := build("import \"example.com/m/own\"\n", "_ = own.Most(o)\nreturn s, m, x"); err == nil || !strings.Contains(err.Error(), "E_TYPE: T of own.Most cannot be Odd, only ~uint64 | ~uint256") {
		t.Error(err)
	}
}

// Signature programs have generic functions too.
func TestGenericSignature(t *testing.T) {
	const run = "//tealgo:sign any" + allowed + "\nfunc Approve(x uint64, who address) bool { return "
	short, err := Build("s.go", []byte(sigHead+"func pick[T any](c bool, a, b T) T { if c { return a }\nreturn b }\n"+run+"pick(x > 1, x, 2) > 1 && pick(x > 2, who, Zero()) == who }\n"))
	if err != nil {
		t.Fatal(err)
	}
	long, err := Build("s.go", []byte(sigHead+"func pickN(c bool, a, b uint64) uint64 { if c { return a }\nreturn b }\nfunc pickA(c bool, a, b address) address { if c { return a }\nreturn b }\n"+run+"pickN(x > 1, x, 2) > 1 && pickA(x > 2, who, Zero()) == who }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(short.Files["program.bin"]) != string(long.Files["program.bin"]) {
		t.Error("other bytes")
	}
}

// Names that a contract declares go before any and comparable.
func TestGenericNames(t *testing.T) {
	same(t, "declared any", methodic("type any interface { uint64 | bool }\nfunc f[T any](a, b T) bool { return a == b }", "on = f(x, y)"),
		methodic("func f(a, b uint64) bool { return a == b }", "on = f(x, y)"))
	mustBuild(t, methodic("func comparable(n uint64) uint64 { return n }\nfunc any(n uint64) uint64 { return n }", "x = any(comparable(x))"))
}

// The check of the declaration leaves nothing in the interface.
func TestGenericInterface(t *testing.T) {
	const kinds = "type Paid struct { Who address; Amount uint64 }\nvar total = Global[uint64](\"t\")\nvar rows = BoxMap[uint64, Paid](\"r\")\n"
	const body = "Emit(Paid{Who: txn.Sender, Amount: n})\ntotal.Set(n)\nrows.Set(n, Paid{Who: Zero(), Amount: n})\nInnerBegin(pay)\nInnerFee(0)\nInnerSet(Receiver, txn.Sender)\nInnerSubmit()\nreturn v\n}\n"
	build := func(function, call string) *Artifact {
		return mustBuild(t, head+kinds+function+body+"//tealgo:method\nfunc Run(x, n uint64) uint64 { return "+call+" }\n"+tail)
	}
	short, long := build("func keep[T uint64 | bool | Paid](v T, n uint64) T {\n", "keep(x, n)"), build("func keep(v, n uint64) uint64 {\n", "keep(x, n)")
	for _, file := range []string{"approval.bin", "contract.arc56.json"} {
		if string(short.Files[file]) != string(long.Files[file]) {
			t.Errorf("%s\n%s\n%s", file, short.Files[file], long.Files[file])
		}
	}
	unused := mustBuild(t, head+kinds+"func keep[T any](v T, n uint64) T {\n"+body+"//tealgo:method\nfunc Run() {}\n"+tail)
	plain := mustBuild(t, head+kinds+"func keep(v, n uint64) uint64 {\n"+body+"//tealgo:method\nfunc Run() {}\n"+tail)
	for _, file := range []string{"approval.bin", "contract.arc56.json"} {
		if string(unused.Files[file]) != string(plain.Files[file]) {
			t.Errorf("unused, %s\n%s\n%s", file, unused.Files[file], plain.Files[file])
		}
	}
}
