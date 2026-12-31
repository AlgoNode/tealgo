package compiler

import (
	"go/token"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The examples of the sections that the last forms added.
func init() {
	snippets["docs/TealGo.md#Assigning to several elements"] = []snippet{{text: head + "@" + anything}}
	snippets["docs/TealGo.md#Short literals and named arrays"] = []snippet{{text: head + "@" + anything}}
	snippets["docs/TealGo.md#Loops over bytes"] = []snippet{{text: head + "@" + anything}}
	snippets["docs/TealGo.md#Comparing records, arrays and text"] = []snippet{{text: head + "@" + anything}}
	snippets["docs/TealGo.md#Arithmetic on every width"] = []snippet{{text: head + "@" + anything}}
	snippets["docs/TealGo.md#Unused variables"] = []snippet{{text: body("func two() (uint64, uint64) { return 1, 2 }", "", "Log(Itob(n))"), fill: []string{"kept, _", "n := 1\nkept, _"}}}
}

// Each planted error in a copy of the front end is noticed by the tests that
// compare with Go.
func TestSeededEveryday(t *testing.T) {
	for _, c := range []struct{ name, file, old, new string }{
		{"assignment that counts as use", "unused.go", "!alone || s.Tok != token.ASSIGN && s.Tok != token.DEFINE", "!alone || s.Tok != token.DEFINE"},
		{"field that counts as use", "unused.go", "\t\tcase *ast.SelectorExpr:\n\t\t\tw.read(n.X)\n\t\t\treturn false\n", ""},
		{"sum without a test", "arith.go", "most = new(big.Int).Add(b.top(x), b.top(y))", "most = b.top(x)"},
		{"product with the test of a sum", "arith.go", "most = new(big.Int).Mul(b.top(x), b.top(y))", "most = b.top(x)"},
		{"limit of a uint32", "arith.go", `b.assert(b.one("<=", ir.Bool, v, b.num(ones(bits).Uint64())), "")`, `b.assert(b.one("<=", ir.Bool, v, b.num(ones(max(bits, 40)).Uint64())), "")`},
		{"wide sum of one byte more", "arith.go", `b.one("len", ir.Uint, v), b.num(bits/8)), "")`, `b.one("len", ir.Uint, v), b.num(bits/8+1)), "")`},
		{"wide difference that is turned around", "arith.go", "v := b.one(largeOps[op], ir.Big, x, y)", "v := b.one(largeOps[op], ir.Big, y, x)"},
		{"remainder that is one larger", "arith.go", "return least(by.Sub(by, big.NewInt(1)))", "return least(by.Sub(by, big.NewInt(2)))"},
		{"shift that keeps what leaves", "arith.go", `return b.one("&", x.Type, v, b.num(ones(bits).Uint64()))`, "return b.one(ir.OpView, x.Type, v)"},
		{"equal without the last byte", "equal.go", "return b.one(e.Op.String(), ir.Bool, x, y)", `cut := func(v *ir.Value) *ir.Value {
	return b.one("extract3", ir.Bytes, v, b.num(0), b.one("-", ir.Uint, b.one("len", ir.Uint, v), b.num(1)))
}
return b.one(e.Op.String(), ir.Bool, cut(x), cut(y))`},
		{"short shift by the width", "arith.go", "inside := bits >= 64 || count >= 0", "inside := true"},
		{"shift that never needs a test", "arith.go", "most.Cmp(new(big.Int).SetUint64(bits)) < 0", "most.Cmp(new(big.Int).SetUint64(bits)) <= 0"},
		{"short integers", "number.go", "return ok && bits > 64", "return ok && bits > 48"},
		{"element without its type that is the zero value", "body.go", "return b.valued(lit, t)", "return b.none(t)"},
		{"index that counts from one", "literal.go", "\t\t\tn = c.Word\n", "\t\t\tn = c.Word + 1\n"},
		{"names that mix", "literal.go", "\tt := recordType(symbol)\n\tu.layouts[t] = &l\n", "\tt := of\n\tu.layouts[t] = &l\n"},
		{"loop over bytes that ends one early", "loop.go", `count, turns = b.one("len", ir.Uint, xs), avm.MaxValue`, `count, turns = b.one("-", ir.Uint, b.one("len", ir.Uint, xs), b.one("!=", ir.Uint, b.one("len", ir.Uint, xs), b.num(0))), avm.MaxValue`},
		{"swap that reads after the first write", "places.go", "b.update(parts[i], values[i])", "b.update(parts[i], s.Rhs[min(i, len(s.Rhs)-1)])"},
		{"writes from right to left", "places.go", "\tfor i, p := range to {\n\t\tswitch {\n\t\tcase p != nil:\n", "\tfor i, p := range slices.Backward(to) {\n\t\tswitch {\n\t\tcase p != nil:\n"},
		{"length that is one more", "constants.go", "n = v.Uint64()", "n = v.Uint64() + 1"},
		{"local constant that keeps the first type", "constants.go", "delete(b.consts, symbol)\n\t\t\t\tdelete(b.untyped, symbol)", "if b.taken[symbol] {\nreturn\n}"},
		{"local constant behind its block", "constants.go", "known, here := maps.Clone(known), map[string]bool{}", "here := map[string]bool{}\n\t\t_ = maps.Clone(known)"},
		{"template as a length", "constants.go", "if isTemplate(c.value) {\n\t\t\tname = id.Name", "if false {\n\t\t\tname = id.Name"},
		{"names of texts that mix", "defined.go", "ir.Bytes && text(t) && b.spelled(e)", "ir.Bytes && text(t)"},
		{"truths that mix", "defined.go", "x != y {", "x != y && false {"},
		{"truth without a type that has one", "defined.go", "return e.Op == token.NOT && b.unfixed(e.X)", "return false"},
		{"records that differ in their names", "defined.go", "slices.EqualFunc(x.names, y.names, func(a, b string) bool { return strings.TrimSpace(a) == strings.TrimSpace(b) }) && ", ""},
		{"quoted text that tells the type", "generics.go", "v.Type == ir.Bytes && b.spelled(a) || ", ""},
		{"byte apart from uint8", "defined.go", `"uint8$1"`, `"byte$1"`},
		{"two names that mix", "defined.go", `(b.layouts[t].symbol == "" || b.layouts[v.Type].symbol == "")`, "true"},
		{"case that byte does not meet", "decls.go", "} else if meant(got) == meant(t) {", "} else if false {"},
		{"second name that stays", "alias.go", "\ta.done = true\n\treturn a.Type", "\treturn a.Type"},
		{"second name of another package", "alias.go", "u.symbols[id] = symbol", "_ = symbol"},
		{"index with the new value", "places.go", "parts[i] = b.partOnce(parts[i], b.keeps(changed, calls))", "_ = calls"},
	} {
		t.Run(c.name, func(t *testing.T) {
			planted(t, c.file, c.old, c.new, "UnusedAsInGo|RejectUnused|ArithmeticAsInGo|ShiftsAsInGo|ShiftWithoutTest|EqualAsInGo|TextAsInGo|SwitchOnWidths|RejectEqual|LiteralPairs|LiteralsAsInGo|RejectLiterals|RangeBytesAsInGo|SwapAsInGo|RejectSwap|ConstantPairs|ConstantOfTypes|ConstantsAsInGo|RejectConstants|DefinedPairs|DefinedAsInGo|DefinedInterface|AliasPairs|RejectDefined|BytePairs|ByteAsInGo|ByteInterface|RejectByte")
		})
	}
}

// frozen lists the everyday forms of Go, each as declarations and the body of
// a function with the parameters n, s, b and who. It has no error if the form
// builds, else the reason why it does not. A form that builds has to build in
// every later version. One that does not can come in later.
var frozen = []struct{ name, top, body, reason string }{
	{"for _ := range n", "", "x := uint64(0)\nfor _ := range 5 {\nx++\n}\nreturn x", "E_SYNTAX: := declares nothing here: write for range x"},
	{"for _ = range n", "", "x := uint64(0)\nfor _ = range 5 {\nx++\n}\nreturn x", ""},
	{"for range n", "", "x := uint64(0)\nfor range 5 {\nx++\n}\nreturn x", ""},
	{"swap locals", "", "a, c := n, uint64(2)\na, c = c, a\nreturn a-c", ""},
	{"swap elements", "", "xs := [3]uint64{1,2,3}\nxs[0], xs[1] = xs[1], xs[0]\nreturn xs[0]", ""},
	{"text for a string variable", "", "var t string = \"abc\"\nLog(bytes(t))\nreturn 1", ""},
	{"string == text", "", "if s == \"abc\" {\nreturn 1\n}\nreturn 0", ""},
	{"string + text", "", "t := s + \"x\"\nreturn Len(t)", ""},
	{"field of a box part +=", "type P struct { A uint64; B uint64 }\nvar ps = BoxMap[uint64, [4]P](\"p\")", "ps.Part(n)[1].A += 1\nreturn 1", ""},
	{"field of a map entry +=", "type P struct { A uint64; B uint64 }\nvar ps = BoxMap[uint64, P](\"p\")", "ps[n].A += 1\nreturn 1", "E_TYPE: ps[k] gives a copy of what is stored: read it into a variable, change that and write it back, or name the part with Part"},
	{"array of bytes ==", "", "var x, y [32]byte\nif x == y {\nreturn 1\n}\nreturn 0", ""},
	{"record ==", "type P struct { A uint64; B uint64 }", "p, q := P{1,2}, P{1,2}\nif p == q {\nreturn 1\n}\nreturn 0", ""},
	{"record with some fields", "type P struct { A uint64; B uint64 }", "p := P{A: 1}\nreturn p.B", ""},
	{"method", "type P struct { A uint64; B uint64 }\nfunc (p P) sum() uint64 { return p.A + p.B }", "return P{1,2}.sum()", ""},
	{"pointer receiver", "type P struct { A uint64; B uint64 }\nfunc (p *P) inc() { p.A++ }", "p := P{1,2}\np.inc()\nreturn p.A", ""},
	{"pointer receiver of an array type", "type P [2]uint64\nfunc (p *P) turn() { p[0], p[1] = p[1], (*p)[0] }", "p := P{1,2}\np.turn()\nreturn p[0]", ""},
	{"pointer receiver of a slice type", "type P []uint64\nfunc (p *P) push(x uint64) { *p = append(*p, x); (*p)[0]++ }", "var p P\np.push(n)\nreturn p[0]", ""},
	{"index of a pointer to a slice", "type P []uint64\nfunc (p *P) f() { p[0] = 1 }", "return 1", "E_TYPE: p is a pointer, write (*p)[i] for an element"},
	{"switch without a subject", "", "switch {\ncase n > 5:\nreturn 1\ndefault:\nreturn 0\n}", ""},
	{"switch init", "", "switch x := n*2; x {\ncase 1, 2:\nreturn 1\n}\nreturn 0", ""},
	{"fallthrough", "", "switch n {\ncase 1:\nfallthrough\ncase 2:\nreturn 2\n}\nreturn 0", "E_SYNTAX: fallthrough is not supported, list the values in one case or call a function from both"},
	{"if init", "", "if x := n*2; x > 4 {\nreturn x\n}\nreturn 0", ""},
	{"iota const", "type Kind uint8\nconst (\nOne Kind = iota\nTwo\n)", "if Kind(1) == Two {\nreturn 1\n}\nreturn 0", ""},
	{"group of constants", "const (\nA uint64 = 1\nB = 2\n)", "return A + B", ""},
	{"len builtin", "", "return len(b)", ""},
	{"len of array", "", "xs := [3]uint64{}\nreturn len(xs)", ""},
	{"append", "", "xs := []uint64{1}\nxs = append(xs, n)\nreturn xs[1]", ""},
	{"make", "", "xs := make([]uint64, 3)\nreturn xs[0]", "E_SYNTAX: unsupported expression: this is a type and no value, []T{} is an empty array"},
	{"copy", "", "xs := []uint64{1}\nys := []uint64{2}\ncopy(xs, ys)\nreturn xs[0]", "E_NAME: copy is not declared: an assignment copies the whole value, and Replace(b, i, part) changes a part of bytes"},
	{"min max", "", "return min(n, 5) + max(n, 3)", ""},
	{"range over a slice", "", "t := uint64(0)\nfor i, x := range []uint64{1,2} {\nt += i*x\n}\nreturn t", ""},
	{"range over bytes", "", "t := uint64(0)\nfor _, c := range b {\nt += uint64(c)\n}\nreturn t", ""},
	{"three clause loop", "", "t := uint64(0)\nfor i := uint64(0); i < 5; i++ {\nt += i\n}\nreturn t", ""},
	{"loop from 0", "", "t := uint64(0)\nfor i := 0; i < 5; i++ {\nt += i\n}\nreturn t", ""},
	{"labelled break", "", "outer:\nfor i := range 3 {\nfor j := range 3 {\nif i*j > 2 {\nbreak outer\n}\n}\n}\nreturn 1", ""},
	{"defer", "", "defer Log(\"x\")\nreturn 1", "E_SYNTAX: unsupported statement: there is no defer, call the function before each return. A failure undoes everything by itself"},
	{"closure", "", "f := func(x uint64) uint64 { return x + 1 }\nreturn f(n)", "E_SYNTAX: unsupported expression: there are no function values, declare the function outside of this one"},
	{"goto", "", "goto end\nend:\nreturn 1", "E_SYNTAX: goto is not supported, use a loop with break or continue"},
	{"var block", "", "var (\na uint64 = 1\nc uint64\n)\nreturn a + c", ""},
	{"multi assign call", "func two() (uint64, uint64) { return 1, 2 }", "a, _ := two()\nreturn a", ""},
	{"named result", "func two() (a, c uint64) {\na = 1\nreturn\n}", "a, c := two()\nreturn a + c", ""},
	{"bit ops", "", "return n&^3 | 1<<4 ^ n>>2", ""},
	{"compound ops", "", "n &^= 1\nn <<= 2\nn %= 7\nreturn n", ""},
	{"int literal forms", "", "return 0x10 + 0b11 + 1_000 + 0o7", ""},
	{"const expr", "const Day = 24 * 60 * 60", "return n * Day", ""},
	{"char literal", "", "if b[0] == 'a' {\nreturn 1\n}\nreturn 0", ""},
	{"index byte string", "", "return uint64(b[0])", ""},
	{"slice expr", "", "return Len(b[1:3])", ""},
	{"slice string", "", "return Len(s[1:3])", "E_TYPE: a slice could cut a character in two: slice StringBytes of the string"},
	{"generic func", "func big[T uint64 | uint8](a, b T) T {\nif a > b {\nreturn a\n}\nreturn b\n}", "return big(n, 3)", ""},
	{"anonymous struct", "", "p := struct{A uint64}{1}\nreturn p.A", "E_SYNTAX: unsupported type"},
	{"type alias", "type Id = uint64\ntype Hash = [32]byte", "var x Id = n\nvar h Hash = [32]byte{1}\nreturn x + uint64(h[0])", ""},
	{"alias of a record", "type P struct { A uint64 }\ntype Q = P\nfunc (q Q) get() uint64 { return q.A }", "p := P{1}\np = Q{A: 2}\nreturn p.get()", ""},
	{"alias of a record without a name", "type Q = struct { A uint64 }", "return 1", "E_SYNTAX: a second name is for a type that has one, or for an array: write type Q without the ="},
	{"alias in a circle", "type A = B\ntype B = A", "return 1", "E_CYCLE: type A is defined by itself"},
	{"map literal lookup", "", "m := map[uint64]uint64{1: 2}\nreturn m[1]", "E_SYNTAX: unsupported type: maps are in storage only, as in var funds = BoxMap[address, uint64](\"f\")"},
	{"array of arrays without their type", "", "g := [2][2]uint64{{1,2},{3,4}}\nreturn g[1][0]", ""},
	{"[...]T", "", "g := [...]uint64{1,2,3}\nreturn g[2]", ""},
	{"delete box", "var ps = BoxMap[uint64, uint64](\"p\")", "delete(ps, n)\nreturn 1", ""},
	{"comma ok", "var ps = BoxMap[uint64, uint64](\"p\")", "if v, ok := ps[n]; ok {\nreturn v\n}\nreturn 0", ""},
	{"panic with a text", "", "if n == 0 {\npanic(\"zero\")\n}\nreturn n", ""},
	{"text in backquotes", "", "Log(`abc`)\nreturn 1", ""},
	{"else if", "", "if n == 1 {\nreturn 1\n} else if n == 2 {\nreturn 2\n}\nreturn 0", ""},
	{"uint8 overflow", "", "x := uint8(200)\nx += uint8(100)\nreturn uint64(x)", ""},
	{"conversion narrowing", "", "x := uint8(n)\nreturn uint64(x)", "E_TYPE: uint8(x) does not change the width of a uint64, write Narrow[uint8](x), which fails if the value does not fit"},
	{"string of number", "", "Log(string(n))\nreturn 1", "E_TYPE: string(x) of a uint64 would be the character with that number and not its digits: write string(Encode(Narrow[uint8](x))) for one byte and a loop with x % 10 for digits"},
	{"bytes to string conv", "", "t := string(b)\nreturn Len(t)", ""},
	{"storage var init", "var total = Global[uint64](\"t\")", "total += n\nreturn total", ""},
	{"method of a stored value", "type K uint64\nfunc (k K) Size() uint64 { return 8 }\nvar ks = Global[K](\"k\")", "ks = K(n)\nreturn ks.Size()", ""},
	{"method with the name of storage", "type K uint64\nfunc (k K) Get() uint64 { return 8 }\nvar ks = Global[K](\"k\")", "v, ok := ks.Get()\nreturn uint64(v) + pick(ok)", ""},
	{"storage address var", "var owner = Global[address](\"o\")", "owner = who\nif owner == Zero() {\nreturn 1\n}\nreturn 0", ""},
	{"record in a record", "type A struct { X uint64 }\ntype B struct { A A; Y uint64 }", "q := B{A: A{X: 1}, Y: 2}\nreturn q.A.X", ""},
	{"embedded record", "type A struct { X uint64 }\ntype B struct { A; Y uint64 }", "q := B{A: A{X: 1}, Y: 2}\nreturn q.X", "E_SYNTAX: records need named fields without tags"},
	{"fields of one type in a group", "type A struct { X, Y uint64 }", "q := A{1, 2}\nreturn q.X", ""},
	{"&& || !", "", "ok := n > 1 && !(n == 3)\nif ok {\nreturn 1\n}\nreturn 0", ""},
	{"const string", "const name = \"abc\"", "Log(name)\nreturn 1", ""},
	{"variadic call", "func f(xs ...uint64) uint64 { return xs[0] }", "return f(1, 2)", "E_SYNTAX: unsupported type"},
	{"range over a uint64", "", "t := uint64(0)\nfor i := range n {\nt += i\n}\nreturn t", ""},
	{"while loop", "", "for n > 1 {\nn /= 2\n}\nreturn n", ""},
	{"loop without an end", "", "for {\nbreak\n}\nreturn 1", ""},
	{"shadow in block", "", "x := n\n{\nx := n + 1\n_ = x\n}\nreturn x", "E_NAME: x shadows an enclosing variable: take another name, or assign to that one with ="},
	{"assign blank", "", "_ = n\nreturn 1", ""},
	{"++ and --", "", "n++\nn--\nreturn n", ""},
	{"unused variable", "", "x := n\nreturn 1", "E_FLOW: x is declared and not used: remove it, or write _ = x to run what is on the right alone"},
	{"conversion to a wider type", "", "x := uint128(n)\nx *= 3\nreturn uint64(x)", "E_TYPE: uint128(x) does not change the width of a uint64, write Narrow[uint128](x), which adds the zeros in front"},
	{"len of an array in a box", "var ps = Box[[]uint64](\"p\")", "return len(ps)", ""},
	{"append to an array in a box", "var ps = Box[[]uint64](\"p\")", "ps = append(ps, n)\nreturn 1", ""},
	{"text in a variable", "", "var ErrX = \"x\"\n_ = ErrX\nreturn 1", ""},
	{"constant of type address", "const treasury = address(\"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ\")", "if who == treasury {\nreturn 1\n}\nreturn 0", "E_TYPE: cannot convert bytes to address, write Address(\"...\") for the text of an address"},
	{"call as a condition", "func fine() bool { return true }", "if fine() {\nreturn 1\n}\nreturn 0", ""},
	{"min of three", "", "return min(n, 5, 7)", ""},
	{"unary minus", "", "return -n", "E_SYNTAX: unary - is not supported: numbers have no sign, write y - x"},
	{"type int", "", "var i int = 1\nreturn uint64(i)", "E_NAME: unknown type int: numbers have no sign, use uint64"},
	{"type byte", "", "var c byte = 1\nreturn uint64(c)", ""},
	{"type any", "", "var x any\nreturn 1", "E_NAME: unknown type any: values have one type, which a generic function takes as in func f[T any](x T)"},
	{"range over a text", "", "for _, r := range \"abc\" {\n_ = r\n}\nreturn 1", "E_TYPE: cannot range over a text: its characters are not its bytes, write range bytes(x) for the bytes"},
	{"switch on string", "", "switch s {\ncase \"a\":\nreturn 1\n}\nreturn 0", ""},
	{"range over a short literal", "type P struct { A uint64 }", "t := uint64(0)\nfor _, p := range []P{{1},{2}} {\nt += p.A\n}\nreturn t", ""},
	{"literal without the type of its elements", "type P struct { A uint64 }", "ps := []P{{1},{2}}\nreturn ps[0].A", ""},
	{"call over several lines", "", "return min(\nn,\n5,\n)", ""},
	{"unused result", "func f() uint64 { return 1 }", "f()\nreturn 1", "E_TYPE: result is not used; assign it to _"},
	{"unused private function", "func f() uint64 { return 1 }", "return 1", ""},
	{"infer text", "", "x := \"abc\"\nreturn Len(x)", ""},
	{"infer text into bytes", "", "x := \"abc\"\nLog(x)\nreturn 1", ""},
	{"infer text into string", "", "x := string(\"abc\")\nif x == s {\nreturn 1\n}\nreturn 0", ""},
	{"len and a number", "", "if len(b) > 3 {\nreturn 1\n}\nreturn 0", ""},
	{"shift of 1", "", "return 1 << n", ""},
	{"uint128 +", "", "a := Narrow[uint128](n)\nb2 := a + a\nif b2 > a {\nreturn 1\n}\nreturn 0", ""},
	{"missing return", "", "if n == 1 {\nreturn 1\n}", "E_FLOW: missing return"},
	{"function with a capital letter", "func Helper() uint64 { return 1 }", "return Helper()", "E_NAME: Helper has a capital letter, but clients cannot call it: name it helper, or put //tealgo:method in front of it"},
	{"only assigned", "", "x := n\nx = 2\nreturn 1", "E_FLOW: x is declared and not used: remove it, or write _ = x to run what is on the right alone"},
	{"use by blank", "", "x := n\n_ = x\nreturn 1", ""},
	{"unused parameter", "func f(a uint64) uint64 { return 1 }", "return f(n)", ""},
	{"unused constant", "const spare = 5", "return 1", ""},
	{"elided literal with names", "type P struct { A, B uint64 }", "ps := []P{{A: 1}, {B: 2}}\nreturn ps[0].A", ""},
	{"elided literal in a record", "type A struct { X uint64 }\ntype B struct { A A }", "q := B{A: {1}}\nreturn q.A.X", "E_SYNTAX: only the elements of an array literal can leave out their type, as in []T{{...}}, write it here"},
	{"array literal with an index", "", "xs := [5]uint64{1: 7, 3: n}\nreturn xs[3]", ""},
	{"array literal with an index that goes back", "", "xs := [5]uint64{3: 7, 1: n}\nreturn xs[3]", ""},
	{"array length from a constant", "const size = 3\ntype Row struct { A [size]uint64; B [size * 2]byte }", "var xs [size + 1]uint64\nr := Row{}\nreturn xs[0] + len(r.B)", ""},
	{"array length from a variable", "", "var xs [n]uint64\nreturn xs[0]", "E_TYPE: n is a variable, and only constants can stand here"},
	{"array length of a type", "type Row struct { A uint64 }", "var xs [SizeOf[Row]()]byte\nreturn len(xs)", ""},
	{"named integer", "type ID uint64", "x := ID(n) + 1\nreturn uint64(x)", ""},
	{"named integers mixed", "type ID uint64", "x := ID(n)\nreturn x + n", "E_TYPE: operator + on ID and uint64, convert the uint64 with ID(...)"},
	{"named array", "type Digest [32]byte", "d := Digest{1}\nreturn uint64(d[0])", ""},
	{"named slice", "type List []uint64", "xs := List{1}\nxs = append(xs, n)\nreturn len(xs)", ""},
	{"named slice for a list of T", "type List []uint64\nfunc size[T any](a, b []T) uint64 { return len(a) + len(b) }", "return size(List{1}, []uint64{n}) + size([]uint64{n}, List{1})", ""},
	{"list of named slices for a list of lists", "type List []uint64\nfunc size[T any](a [][]T) uint64 { return len(a) }", "return size([]List{{1}})", "E_TYPE: want [][]uint64, got []List"},
	{"named string", "type Name string", "x := Name(s)\nx += \"!\"\nif x == \"a!\" {\nreturn 1\n}\nreturn len(x) + Len(string(x))", ""},
	{"named string mixed", "type Name string", "var x Name = s\nreturn len(x)", "E_TYPE: x is Name, not string, convert it with Name(...)"},
	{"named string for a string", "type Name string\nfunc f(s string) uint64 { return len(s) }", "return f(Name(s))", "E_TYPE: want string, got Name, convert it with string(...)"},
	{"constant of a named string", "type Name string\nconst first Name = \"a\"", "if Name(s) == first {\nreturn 1\n}\nreturn 0", ""},
	{"named bytes", "type Data bytes", "d := Data(b)\nd = d[1:2] + \"a\"\nreturn uint64(d[0]) + Len(bytes(d))", ""},
	{"named address", "type Owner address\nvar own = Global[Owner](\"o\")", "own = Owner(who)\nreturn Balance(address(own))", ""},
	{"named record", "type P struct { A uint64 }\ntype Q P", "q := Q(P{n})\nreturn P(q).A + q.A", ""},
	{"named record mixed", "type P struct { A uint64 }\ntype Q P", "var q Q = P{n}\nreturn q.A", "E_TYPE: q is Q, not P, convert it with Q(...)"},
	{"method of the type below", "type P struct { A uint64 }\ntype Q P\nfunc (p P) get() uint64 { return p.A }", "q := Q{n}\nreturn q.get()", "E_TYPE: Q has no method get: it has A"},
	{"named biguint", "type Wide biguint", "return 1", "E_TYPE: a declared type stands for a number, bool, string, bytes, address, an array or a record, not for biguint"},
	{"named bool", "type Flag bool", "var f Flag = n > 1\nif f && n < 5 || !f {\nreturn 1\n}\nreturn 0", ""},
	{"named bool mixed", "type Flag bool\nfunc f() bool { return true }", "if f() && Flag(true) {\nreturn 1\n}\nreturn 0", "E_TYPE: operator && on bool and Flag, convert the Flag with bool(...)"},
	{"array for a named array", "type Digest [32]byte", "var d Digest = [32]byte{}\nvar a [32]byte = d\nreturn uint64(d[0]) + pick(a == d)", ""},
	{"array conversion", "type Digest [32]byte", "d := Digest([32]byte{1})\nreturn uint64([32]byte(d)[0])", ""},
	{"array ==", "", "return pick([2]uint8{1, 2} == [2]uint8{1, 3})", ""},
	{"slice ==", "", "xs := []uint64{1}\nreturn pick(xs == xs)", "E_TYPE: operator == is not defined on []uint64, as in Go: compare the bytes, as in Encode(x) == Encode(y)"},
	{"record with a slice ==", "type P struct { Xs []uint64 }", "p := P{}\nreturn pick(p == p)", "E_TYPE: operator == is not defined on P, as in Go, because it contains []uint64: compare the bytes, as in Encode(x) == Encode(y)"},
	{"record ==, != in if", "type P struct { A uint64; S string }", "if (P{n, \"a\"}) != (P{1, s}) {\nreturn 1\n}\nreturn 0", ""},
	{"bytes ==", "", "return pick(b == bytes(s))", ""},
	{"string <", "", "return pick(s < \"a\")", "E_TYPE: operator < is not defined on string"},
	{"string !=", "", "return pick(s != \"\")", ""},
	{"string argument", "func f(s string) string { return s }", "return len(f(\"abc\"))", ""},
	{"string result", "func f() string { return \"abc\" }", "return len(f())", ""},
	{"string and bytes", "", "return len(s + b)", "E_TYPE: operator + on string and bytes, convert the bytes with string(...)"},
	{"string +=", "", "s += \"x\"\nreturn len(s)", ""},
	{"text as bytes to string", "", "x := \"abc\"\ns = x\nreturn len(s)", "E_TYPE: s is string, not bytes, convert it with string(...)"},
	{"switch on uint8", "", "switch Narrow[uint8](n % 256) {\ncase 1, 'a':\nreturn 1\n}\nreturn 0", ""},
	{"switch on bytes", "", "switch b {\ncase \"a\":\nreturn 1\n}\nreturn 0", ""},
	{"switch on a record", "type P struct { A uint64 }", "switch (P{n}) {\ncase P{1}:\nreturn 1\n}\nreturn 0", ""},
	{"switch on a list", "", "xs := []uint64{n}\nswitch xs {\ncase xs:\nreturn 1\n}\nreturn 0", "E_TYPE: switch needs a value that == compares, and []uint64 has no ==, as in Go: compare the bytes, as in switch Encode(x)"},
	{"switch with a repeated case", "", "switch s {\ncase \"a\", \"a\":\nreturn 1\n}\nreturn 0", "E_TYPE: case is repeated"},
	{"swap fields", "type P struct { A, B uint64 }", "p := P{1, n}\np.A, p.B = p.B, p.A\nreturn p.A", ""},
	{"swap by index", "", "xs := []uint64{1, 2, 3}\ni, j := n%3, 0\nxs[i], xs[j] = xs[j], xs[i]\nreturn xs[0]", ""},
	{"assign a value and a part of it", "type P struct { A, B uint64 }", "p := P{}\np, p.A = P{1, 2}, 3\nreturn p.A", "E_TYPE: one target can be a part of another one: write two statements"},
	{"swap in storage", "var ps = BoxMap[uint64, uint64](\"p\")", "ps[1], ps[n] = ps[n], ps[1]\nreturn 1", ""},
	{"assign one value twice", "", "a := n\na, a = 1, 2\nreturn a", "E_NAME: a is assigned twice"},
	{"range bytes with an index", "", "t := 0\nfor i, c := range b {\nt += i * uint64(c)\n}\nreturn t", ""},
	{"range bytes by index", "", "t := 0\nfor i := range b {\nt += i\n}\nreturn t", ""},
	{"range string", "", "t := 0\nfor i, c := range s {\nt += i * uint64(c)\n}\nreturn t", "E_TYPE: cannot range over string: its characters are not its bytes, write range bytes(x) for the bytes"},
	{"range bytes of a string", "", "t := 0\nfor _, c := range bytes(s) {\nt += uint64(c)\n}\nreturn t", ""},
	{"range map", "var ps = BoxMap[uint64, uint64](\"p\")", "for k, v := range ps {\n_, _ = k, v\n}\nreturn 1", "E_TYPE: ps is a map in storage, a program cannot list its entries: keep the keys in an array"},
	{"range function", "func each(yield bool) {}", "for range each {\n}\nreturn 1", "E_TYPE: each is not a value, call it as in each(...)"},
	{"range small integer", "", "for i := range uint8(5) {\n_ = i\n}\nreturn 1", ""},
	{"range with outer variables", "", "var i uint64\nfor i = range n {\n}\nreturn i", "E_SYNTAX: range must introduce its bindings"},
	{"assign a loop variable", "", "for i := range n {\ni++\n}\nreturn 1", "E_TYPE: loop binding i cannot be assigned"},
	{"loop down", "", "for i := n; i > 0; i-- {\n}\nreturn 1", "E_SYNTAX: a loop with an index counts up: to go down from n-1 to 0 write for j := range n and use n - 1 - j"},
	{"loop with <=", "", "for i := 0; i <= n; i++ {\n}\nreturn 1", "E_SYNTAX: a loop with an index tests i < bound: for i <= n write i < n + 1"},
	{"loop by steps", "", "t := 0\nfor i := 0; i < n; i += 3 {\nt++\n}\nreturn t", ""},
	{"loop with two variables", "", "for i, j := 0, n; i < j; i, j = i+1, j-1 {\n}\nreturn 1", "E_SYNTAX: a loop with an index has the form for i := start; i < bound; i += step"},
	{"labelled continue", "", "outer:\nfor i := range 3 {\nfor range 3 {\nif i > 1 {\ncontinue outer\n}\n}\n}\nreturn 1", ""},
	{"uint8 +", "", "x := Narrow[uint8](n % 100)\nreturn uint64(x + x)", ""},
	{"uint8 ++", "", "x := Narrow[uint8](n % 100)\nx++\nreturn uint64(x)", ""},
	{"uint24 * / %", "", "x := Narrow[uint24](n)\nreturn uint64(x * 3 / 2 % 7)", ""},
	{"uint512 -", "", "x := Narrow[uint512](n)\nreturn pick(x - 1 < x)", ""},
	{"uint8 bits", "", "x := Narrow[uint8](n % 256)\nreturn uint64(^x &^ 3 | x<<2 ^ x>>1)", ""},
	{"uint8 and uint64", "", "return Narrow[uint8](n%256) + n", "E_TYPE: operator + on uint8 and uint64, convert the uint8 with uint64(...)"},
	{"uint8 and a constant that does not fit", "", "return uint64(Narrow[uint8](n%256) + 256)", "E_TYPE: literal does not fit uint8"},
	{"constant that does not fit", "", "x := uint8(256)\nreturn uint64(x)", "E_TYPE: the constant does not fit uint8"},
	{"constant below zero", "", "return n + (1 - 2)", "E_TYPE: the constant does not fit uint64"},
	{"large constant on the way", "", "return n + (1<<70)>>68", ""},
	{"division by zero", "", "return n / 0", "E_TYPE: division by zero"},
	{"shift by the width", "", "return n << 64", "E_TYPE: uint64 has 64 bits, so nothing is left after this shift"},
	{"shift by the width from a sum", "", "return n << (32 + 32)", "E_TYPE: uint64 has 64 bits, so nothing is left after this shift"},
	{"shift by the width with a constant", "const c = 4", "x := Narrow[uint8](n)\nx = x >> (c * 2)\nreturn uint64(x)", "E_TYPE: uint8 has 8 bits, so nothing is left after this shift"},
	{"complement of a number", "", "return ^0", "E_TYPE: ^0 is negative, as in Go: write ^uint64(0)"},
	{"complement of a number as an operand", "", "return n & ^1", "E_TYPE: ^1 is negative, as in Go: write ^uint64(1)"},
	{"complement of a number for a small type", "", "x := Narrow[uint8](n)\nreturn uint64(x & ^1)", "E_TYPE: ^1 is negative, as in Go: write ^uint8(1)"},
	{"complement of a number as a constant", "const all = ^0", "return all", "E_TYPE: ^0 is negative, as in Go: write ^uint64(0)"},
	{"complement of a number as a count", "", "return n >> (^2 % 64)", "E_TYPE: ^2 is negative, as in Go: write ^uint64(2)"},
	{"complement of a number in an exact calculation", "", "return n + (^0 % 9 + 8)", ""},
	{"complement of a number with a type", "const c uint8 = 1", "return n & ^uint64(1) & uint64(^c)", ""},
	{"shift by the width in place", "", "n <<= 32 + 32\nreturn n", "E_TYPE: uint64 has 64 bits, so nothing is left after this shift"},
	{"longest shift from a sum", "", "return n << (32 + 31)", ""},
	{"shift of a constant", "", "return n + 1<<10", ""},
	{"float", "", "return 1.5", "E_TYPE: a decimal literal needs a place of a fixed-point type"},
	{"complex", "", "return 2i", "E_SYNTAX: only integer and string literals are supported"},
	{"byte and uint8", "", "var x uint8 = b[0]\nx += b[0]\nreturn uint64(x)", ""},
	{"byte and uint8 in arrays", "", "xs := [2]byte{1, 2}\nvar ys [2]uint8 = xs\nreturn pick(xs == ys)", ""},
	{"two arrays with names", "type A [2]byte\ntype B [2]byte", "var x A = B{}\nreturn uint64(x[0])", "E_TYPE: x is A, not B, convert it with A(...)"},
	{"constraint with byte and uint8", "func f[T byte | uint8](a T) T { return a }", "return uint64(f(b[0]))", "E_TYPE: the constraint lists uint8 twice, byte and uint8 are one type"},
	{"character of a string", "", "return uint64(s[0])", "E_TYPE: string has no elements"},
	{"change a byte", "", "b[0] = 1\nreturn 1", "E_TYPE: bytes cannot be changed in place: use SetByte or Replace"},
	{"cap", "", "return cap([]uint64{1})", "E_NAME: cap is not declared: an array has no capacity, write len(xs) for its length"},
	{"new", "", "p := new(uint64)\nreturn *p", "E_NAME: new is not declared: there are no pointers, declare a variable as in var x T"},
	{"address of", "type P struct { A uint64 }", "p := &P{1}\nreturn p.A", "E_SYNTAX: there are no pointers besides the receiver of a method, which a call takes without &"},
	{"pointer parameter", "type P struct { A uint64 }\nfunc f(p *P) uint64 { return p.A }", "return 1", "E_SYNTAX: only the receiver of a method can be a pointer"},
	{"print", "", "println(n)\nreturn 1", "E_NAME: println is not declared: the only output is Log(b) with bytes, or Emit(e) with a record"},
	{"recover", "", "recover()\nreturn 1", "E_NAME: recover is not declared: a failure undoes the whole transaction group and nothing can stop it"},
	{"goroutine", "", "go Log(\"x\")\nreturn 1", "E_SYNTAX: unsupported statement: a program has one thread, there are no goroutines and channels"},
	{"channel", "", "c := make(chan uint64)\nc <- 1\nreturn 1", "E_SYNTAX: unsupported expression"},
	{"select", "", "select {}\nreturn 1", "E_SYNTAX: unsupported statement: a program has one thread, there are no goroutines and channels"},
	{"type assertion", "", "return n.(uint64)", "E_SYNTAX: unsupported expression: every value has one known type"},
	{"type switch", "", "switch n.(type) {\n}\nreturn 1", "E_SYNTAX: unsupported statement: every value has one known type"},
	{"nil", "", "var xs []uint64\nreturn pick(xs == nil)", "E_TYPE: nil is not a value: there are no pointers and no errors to compare. Empty values are \"\", Zero() and arrays with len(xs) == 0"},
	{"error", "func f() error { return nil }", "return 1", "E_NAME: unknown type error: a failure undoes the whole transaction group, so no error can be returned or stored"},
	{"function value", "func f() uint64 { return 1 }", "g := f\nreturn g()", "E_TYPE: f is not a value, call it as in f(...)"},
	{"method value", "type P struct { A uint64 }\nfunc (p P) sum() uint64 { return p.A }", "f := P{1}.sum\nreturn f()", "E_TYPE: sum is a method of P and can only be called, there are no method values"},
	{"recursion", "func f(n uint64) uint64 { if n == 0 { return 0 }; return f(n-1) }", "return f(n)", "E_CYCLE: f calls itself"},
	{"local constant", "", "const x = 1\nreturn x", ""},
	{"local group of constants", "", "const (\na = iota\nc\nd uint8 = 1 << iota\n)\nvar xs [c]uint64\nreturn xs[a] + uint64(d)", ""},
	{"unused local constant", "", "const x = 1\nreturn n", ""},
	{"local constant that hides another", "const x = 1", "const x = 2\nreturn x", "E_NAME: x conflicts with another name: it is a constant, declared on line 3"},
	{"local constant in two blocks", "", "if n > 1 {\nconst x = 1\nreturn x\n}\nconst x = 2\nreturn x", ""},
	{"local type", "", "type P struct { A uint64 }\nreturn 1", "E_SYNTAX: a function declares only variables and constants, declare types outside of it"},
	{"package variable", "var count uint64 = 1", "return count", "E_SYNTAX: package variables can only declare storage descriptors, as in var total = Global[uint64](\"total\") or var funds = BoxMap[address, uint64](\"f\")"},
	{"init function", "func init() {}", "return 1", "E_NAME: init cannot be declared"},
	{"struct tag", "type P struct { A uint64 `json:\"a\"` }", "return 1", "E_SYNTAX: records need named fields without tags"},
	{"blank field", "type P struct { _ uint64; A uint64 }", "return 1", "E_NAME: field _ is blank or repeated"},
	{"generic, quoted text in front", "func same[T ~string | ~bool | bytes](a, b T) bool { return a == b }", "return pick(same(\"a\", s) || same(\"a\", \"b\") || same(true, n > 1))", ""},
	{"generic, quoted text and a number", "func same[T ~string | ~uint64](a, b T) bool { return a == b }", "return pick(same(\"a\", n))", "E_TYPE: want uint64, got bytes, convert it with Btoi(...)"},
	{"group of types", "type (\nA uint64\nB = A\n)", "return uint64(B(n))", ""},
	{"constant by a conversion", "type Role string\nconst a = Role(\"x\")", "var r Role = a\nreturn len(r)", ""},
	{"generic record", "type P[T any] struct { A T }", "return 1", "E_SYNTAX: only records, arrays, interfaces and types that have a name, without type parameters, can be declared as types"},
	{"generic constraint comparable", "func same[T comparable](a, b T) bool { return a == b }", "return pick(same(n, 1) && same(s, \"a\"))", ""},
	{"range over a generic list", "func last[T any](xs []T) T { return xs[len(xs)-1] }", "return last([]uint64{1, n})", ""},
	{"if with a bool constant", "", "if true {\nreturn 1\n}\nreturn 0", ""},
	{"assignment in a condition", "", "if n = 1; n > 0 {\nreturn n\n}\nreturn 0", ""},
	{"operator precedence", "", "return n + 2*3 - n&1<<2", ""},
	{"increment as a value", "", "return n++", "E_PARSE: expected ';', found '++'"},
	{"ternary by if", "", "x := 1\nif n > 1 {\nx = 2\n}\nreturn x", ""},
	{"code behind return", "", "return 1\nn++\nreturn n", "E_FLOW: unreachable statement"},
	{"code behind a break of a switch", "", "switch n {\ncase 3:\n\tif n > 2 {\n\t\tbreak\n\t} else {\n\t\tbreak\n\t}\n\tn++\n}\nreturn n", "E_FLOW: unreachable statement"},
	{"code behind a switch that a break leaves", "", "switch n {\ncase 3:\n\tif n > 2 {\n\t\tbreak\n\t}\n\treturn 7\ndefault:\n\treturn 5\n}\nreturn n", ""},
	{"empty statement", "", ";\nreturn 1", "E_SYNTAX: empty statement"},
	{"semicolons", "", "x := 1; x++; return x", ""},
	{"nested function call", "func f(a, b uint64) uint64 { return a + b }\nfunc two() (uint64, uint64) { return 1, 2 }", "return f(two())", ""},
	{"import of the library of Go", "import \"fmt\"", "return 1", "E_INPUT: cannot import fmt: no directory above has a go.mod with a module path"},
	{"slice from a slice", "", "xs := []uint64{1, 2, 3}\nreturn len(xs[1:])", ""},
	{"slice of three", "", "xs := []uint64{1, 2, 3}\nreturn len(xs[0:1:2])", "E_SYNTAX: a slice has two bounds"},
	{"append a slice", "", "xs := []uint64{1}\nxs = append(xs, xs...)\nreturn len(xs)", ""},
	{"append to bytes", "", "b = append(b, 1)\nreturn len(b)", "E_TYPE: append needs a dynamic array, got bytes: join bytes with +, or use []uint8, which is a list that grows"},
	{"delete from a slice", "", "xs := []uint64{1, 2, 3}\nxs = append(xs[:1], xs[2:]...)\nreturn len(xs)", ""},
	{"group of imports", "import (\n\"tealgo/arcs\"\nnum \"tealgo/math\"\n)", "return num.Average(n, 3) + arcs.CirculatingSupply(n, n)", ""},
	// These stand for the productions of the grammar of Go that the list above does not have.
	{"hex float, exponent", "", "return 1e3", "E_SYNTAX: write a decimal literal as digits, a point and digits"},
	{"exp const", "const k = 1e3", "return k", "E_SYNTAX: write a decimal literal as digits, a point and digits"},
	{"point first", "", "return .5", "E_SYNTAX: write a decimal literal as digits, a point and digits"},
	{"old octal", "", "return 017", "E_SYNTAX: write octal literals with the prefix 0o"},
	{"0X", "", "return 0XFF + 0B1 + 0O7", ""},
	{"escapes in chars", "", "return pick(b[0] == '\\n') + pick(b[1] == '\\x41')", ""},
	{"wide char", "", "return n + 'é'", ""},
	{"escapes in text", "", "Log(\"\\u00e9\\t\\x00\\101\")\nreturn 1", ""},
	{"non ascii name", "", "é := n\nreturn é", ""},
	{"several constants", "const a, c = 1, 2", "return a + c", ""},
	{"const typed several", "const a, c uint8 = 1, 2", "return uint64(a + c)", ""},
	{"text sum const", "const a = \"x\" + \"y\"", "Log(a)\nreturn 1", ""},
	{"text sum const named", "const a = \"x\"\nconst c = a + \"y\"", "Log(c)\nreturn 1", ""},
	{"len const", "const a = len(\"abc\")", "return a", ""},
	{"len const of a name", "const a = \"abc\"\nconst c = len(a + \"d\") * 2", "var xs [len(a)]uint64\nreturn xs[0] + c", ""},
	{"case of a length", "const a = \"abc\"", "switch n {\ncase len(a):\nreturn 1\n}\nreturn 0", ""},
	{"key from constants", "const a = \"abc\"\nvar ps = BoxMap[uint64, uint64](a + \"d\")", "return ps[n]", ""},
	{"transaction for a function", "func paid(t txn) uint64 { return t.Amount }", "return paid(Group(n))", ""},
	{"transaction as a result", "func first() pay { return Group(0) }", "return 1", "E_ABI: pay is only the type of a parameter: a transaction is no value that can be stored, returned or be a part of one"},
	{"len const array", "", "var xs [3]uint64\nconst k = len(xs)\nreturn k", "E_TYPE: xs is a variable, and only constants can stand here"},
	{"bool const expr", "const a = 1 > 2", "return pick(a)", ""},
	{"bool const not", "const a = !true", "return pick(a)", ""},
	{"bool const and", "const y = true\nconst a = y && true", "return pick(a)", ""},
	{"unary plus", "", "return +n", "E_SYNTAX: unary + is not supported: leave it out"},
	{"const max", "const a = max(1, 2)", "return a", "E_SYNTAX: a constant is a literal or an expression over other constants"},
	{"minus const", "const a = -1", "return 1", "E_SYNTAX: unary - is not supported: numbers have no sign, write y - x"},
	{"minus in expr", "", "return n + (-1 + 2)", "E_SYNTAX: unary - is not supported: numbers have no sign, write y - x"},
	{"paren type", "", "var x (uint64) = n\nreturn x", "E_SYNTAX: unsupported type"},
	{"paren conv", "", "return (uint64)(n)", "E_TYPE: expression is not a function"},
	{"paren txn", "", "return (txn).Fee", "E_TYPE: txn is not a value: it goes right before a field, without parentheses, as in txn.Sender"},
	{"paren txn list", "", "return Btoi((txn).ApplicationArgs[0])", "E_TYPE: txn is not a value: it goes right before a field, without parentheses, as in txn.Sender"},
	{"paren global", "", "return (global).Round", "E_TYPE: global is not a value: it goes right before a field, without parentheses, as in global.Round"},
	{"paren field", "", "return (txn.Fee)", ""},
	{"[]byte conv", "", "return len([]byte(s))", ""},
	{"array from slice", "", "xs := []uint64{1,2}\nys := [2]uint64(xs)\nreturn ys[0]", "E_TYPE: cannot convert []uint64 to [2]uint64"},
	{"array from bytes", "", "ys := [2]byte(b)\nreturn uint64(ys[0])", "E_TYPE: cannot convert bytes to [2]byte, write Decode[[2]byte](x), which fails if they do not encode one"},
	{"empty struct", "type E struct{}", "return 1", "E_ABI: a record needs a field"},
	{"func type", "type F func(uint64) uint64", "return 1", "E_SYNTAX: only records, arrays, interfaces and types that have a name, without type parameters, can be declared as types"},
	{"map type", "type M map[uint64]uint64", "return 1", "E_SYNTAX: only records, arrays, interfaces and types that have a name, without type parameters, can be declared as types"},
	{"chan type", "type C chan uint64", "return 1", "E_SYNTAX: only records, arrays, interfaces and types that have a name, without type parameters, can be declared as types"},
	{"pointer type", "type P struct{A uint64}\ntype Q *P", "return 1", "E_SYNTAX: only records, arrays, interfaces and types that have a name, without type parameters, can be declared as types"},
	{"interface embed", "type A interface { ~uint64 }\ntype B interface { A | ~uint8 }\nfunc f[T B](x T) T { return x }", "return f(n)", ""},
	{"inline constraint", "func f[T interface{ ~uint64 }](x T) T { return x }", "return f(n)", "E_SYNTAX: a constraint is any, comparable or types with | between them"},
	{"interface{}", "func f[T interface{}](x T) T { return x }", "return f(n)", "E_SYNTAX: a constraint is any, comparable or types with | between them"},
	{"blank param", "func f(_ uint64) uint64 { return 1 }", "return f(n)", ""},
	{"unnamed param", "func f(uint64) uint64 { return 1 }", "return f(n)", "E_SYNTAX: parameters need names"},
	{"no body", "func f() uint64", "return f()", "E_SYNTAX: expected a plain function with a body"},
	{"blank parameter of a method", "//tealgo:method\nfunc F(_ uint64) {}", "return 1", "E_NAME: clients see the names of these parameters, so each needs one"},
	{"blank func", "func _() {}", "return 1", "E_NAME: _ cannot be declared"},
	{"blank result", "func f() (_ uint64, c uint64) { c = 1; return }", "_, x := f()\nreturn x", "E_NAME: result _ conflicts with another name"},
	{"parens result", "func f() (uint64) { return 1 }", "return f()", ""},
	{"generic 2", "func f[A, B any](x A, y B) B { return y }", "return f(b, n)", ""},
	{"explicit types", "func f[T any](x T) T { return x }", "return f[uint64](n)", ""},
	{"explicit part", "func f[A, B any](x A, y B) B { return y }", "return f[bytes](b, n)", ""},
	{"generic value", "func f[T any](x T) T { return x }", "g := f[uint64]\nreturn g(n)", "E_TYPE: f is not a value, call it as in f(...)"},
	{"type from result only", "func f[T any]() uint64 { return SizeOf[T]() }", "return f[uint64]()", ""},
	{"var several", "", "var x, y uint64 = 1, 2\nreturn x + y", ""},
	{"var from call", "func two() (uint64, uint64) { return 1, 2 }", "var x, y = two()\nreturn x + y", ""},
	{"var several names", "", "var x, y uint64\nx = 1\ny = 2\nreturn x + y", ""},
	{"var group empty", "", "var ()\nreturn 1", ""},
	{"const group empty", "const ()", "return 1", "E_SYNTAX: a group needs a constant"},
	{"redeclare", "func two() (uint64, uint64) { return 1, 2 }", "x := n\nx, y := two()\nreturn x + y", ""},
	{"redeclare one new", "", "x, y := n, n\nz, x := y, n\nreturn x + z", ""},
	{"unnamed receiver", "type P struct{A uint64}\nfunc (P) f() uint64 { return 1 }", "return P{}.f()", ""},
	{"blank receiver", "type P struct{A uint64}\nfunc (_ P) f() uint64 { return 1 }", "return P{}.f()", ""},
	{"method expression", "type P struct{A uint64}\nfunc (p P) f() uint64 { return p.A }", "return P.f(P{n})", "E_TYPE: P is a type, call f on a value of it"},
	{"star receiver call", "type P struct{A uint64}\nfunc (p *P) f() { (*p).A = 1 }", "p := P{}\np.f()\nreturn p.A", ""},
	{"generic receiver", "type P struct{A uint64}\nfunc (p P[T]) f() {}", "return 1", "E_SYNTAX: a receiver has a type that this package declares"},
	{"method generic", "type P struct{A uint64}\nfunc (p P) f[T any](x T) {}", "return 1", "E_SYNTAX: a method has no type parameters, write a function"},
	{"method on number", "type K uint64\nfunc (k K) odd() bool { return k%2 == 1 }", "return pick(K(n).odd())", ""},
	{"method on text", "type K string\nfunc (k K) size() uint64 { return len(k) }", "return K(s).size()", ""},
	{"slice all", "", "return len(b[:])", ""},
	{"slice from", "", "return len(b[1:])", ""},
	{"slice to", "", "return len(b[:1])", ""},
	{"slice of an array", "", "xs := [3]uint64{}\nreturn len(xs[1:])", ""},
	{"slice of byte array", "", "xs := [3]byte{}\nreturn len(xs[1:])", ""},
	{"slice with index", "", "xs := []uint64{2: 5}\nreturn len(xs)", ""},
	{"const index", "const k = 1", "xs := [3]uint64{k: 5}\nreturn xs[k]", ""},
	{"index mixed", "", "xs := [...]uint64{5, 2: 7, 8}\nreturn len(xs)", ""},
	{"byte array from text", "", "var h [3]byte = \"abc\"\nreturn uint64(h[0])", "E_TYPE: h is [3]byte, not bytes"},
	{"byte array conversion of text", "", "h := [3]byte(\"abc\")\nreturn uint64(h[0])", "E_TYPE: cannot convert bytes to [3]byte, write Decode[[3]byte](x), which fails if they do not encode one"},
	{"call paren", "func f() uint64 { return 1 }", "return (f)()", "E_TYPE: expression is not a function"},
	{"func literal call", "", "return func() uint64 { return 1 }()", "E_SYNTAX: unsupported expression: there are no function values, declare the function outside of this one"},
	{"xor bool", "", "return pick(true != (n > 1))", ""},
	{"min text", "", "return len(min(s, \"a\"))", "E_TYPE: min is not defined on string"},
	{"bytes compare", "", "return pick(b < bytes(s))", "E_TYPE: operator < is not defined on bytes"},
	{"array ==literal", "", "xs := [2]uint64{1, n}\nreturn pick(xs == [2]uint64{1, 2})", ""},
	{"array of slices ==", "", "xs := [1][]uint64{}\nreturn pick(xs == xs)", "E_TYPE: operator == is not defined on [1][]uint64, as in Go, because it contains []uint64: compare the bytes, as in Encode(x) == Encode(y)"},
	{"addr <", "", "return pick(who < who)", "E_TYPE: operator < is not defined on address"},
	{"shift assign", "", "n >>= 1\nn |= 1\nn ^= 3\nn &= 7\nn -= 1\nn *= 2\nn /= 1\nreturn n", ""},
	{"op with 2", "", "n, m += 1, 2\nreturn n", "E_SYNTAX: += takes one variable and one value"},
	{"label block", "", "l:\n{\nn++\nbreak l\n}\nreturn n", "E_SYNTAX: a label belongs to a loop or a switch"},
	{"label if", "", "l:\nif n > 1 { n++ }\nreturn n", "E_SYNTAX: a label belongs to a loop or a switch"},
	{"unused label", "", "l:\nfor range 3 {}\nreturn n", "E_NAME: label l is not used"},
	{"break label switch", "", "l:\nswitch n {\ncase 1:\nfor { break l }\n}\nreturn n", ""},
	{"switch init no tag", "", "switch x := n; {\ncase x > 1:\nreturn 1\n}\nreturn 0", ""},
	{"default in the middle", "", "switch n {\ndefault:\nreturn 0\ncase 1:\nreturn 1\n}", ""},
	{"switch true", "", "switch true {\ncase n > 1:\nreturn 1\n}\nreturn 0", ""},
	{"switch empty", "", "switch n {\n}\nreturn 0", ""},
	{"switch non const case", "", "m := n\nswitch n {\ncase m + 1:\nreturn 1\n}\nreturn 0", ""},
	{"switch bool", "", "switch n > 1 {\ncase true:\nreturn 1\n}\nreturn 0", ""},
	{"break in switch", "", "switch n {\ncase 1:\nif n > 0 { break }\nn = 3\n}\nreturn n", ""},
	{"switch address", "", "switch who {\ncase Zero():\nreturn 1\n}\nreturn 0", ""},
	{"switch on a named text", "type Role string\nconst admin = Role(\"a\")", "switch Role(s) {\ncase admin, \"b\":\nreturn 1\n}\nreturn 0", ""},
	{"switch on a converted text", "type Role string", "switch Role(s) {\ncase Role(\"a\"):\nreturn 1\n}\nreturn 0", ""},
	{"switch assign init", "", "switch n = 1; n {\ncase 1:\nreturn 1\n}\nreturn 0", ""},
	{"switch call init", "func f() {}", "switch f(); n {\ncase 1:\nreturn 1\n}\nreturn 0", ""},
	{"if call init", "func f() {}", "if f(); n > 1 { return 1 }\nreturn 0", ""},
	{"if two init", "func two() (uint64, uint64) { return 1, 2 }", "if x, y := two(); x < y { return x }\nreturn 0", ""},
	{"for semicolons", "", "for ; n < 5; {\nn++\n}\nreturn n", ""},
	{"for post only", "", "for ; n < 5; n++ {\n}\nreturn n", "E_SYNTAX: a loop with an index has the form for i := start; i < bound; i += step"},
	{"for ;;", "", "for ;; {\nbreak\n}\nreturn n", ""},
	{"for without cond", "", "for i := 0; ; i++ {\nif i > n { break }\n}\nreturn n", "E_SYNTAX: a loop with an index has the form for i := start; i < bound; i += step"},
	{"for assign", "", "var i uint64\nfor i = 0; i < n; i++ {\n}\nreturn i", ""},
	{"for !=", "", "for i := 0; i != n; i++ {\n}\nreturn n", "E_SYNTAX: a loop with an index has the form for i := start; i < bound; i += step"},
	{"for from n", "", "t := 0\nfor i := n; i < 10; i++ {\nt += i\n}\nreturn t", ""},
	{"for typed", "", "t := 0\nfor i := uint8(0); i < 10; i++ {\nt += uint64(i)\n}\nreturn t", "E_TYPE: a loop counts in uint64 or a type over it, not in uint8"},
	{"range array", "", "t := 0\nfor i, x := range [2]uint64{1, 2} {\nt += i * x\n}\nreturn t", ""},
	{"range only value", "", "t := 0\nfor _, x := range [2]uint64{1, 2} {\nt += x\n}\nreturn t", ""},
	{"range const", "const k = 3", "t := 0\nfor i := range k {\nt += i\n}\nreturn t", ""},
	{"range assign elem", "", "xs := []uint64{1, 2}\nfor i := range xs {\nxs[i] = 0\n}\nreturn xs[0]", ""},
	{"range box", "var ps = Box[[]uint64](\"p\")", "t := 0\nfor _, x := range ps {\nt += x\n}\nreturn t", ""},
	{"clear", "", "xs := []uint64{1}\nclear(xs)\nreturn 1", "E_NAME: clear is not declared: write xs = []T{} for an empty array, or delete(m, k) for one entry of a map in storage"},
	{"close", "", "close(n)\nreturn 1", "E_NAME: close is not declared"},
	{"real", "", "return real(n)", "E_NAME: real is not declared"},
	{"make sized", "", "xs := make([]uint64, 0, n)\nreturn 1", "E_SYNTAX: unsupported expression: this is a type and no value, []T{} is an empty array"},
	{"print without a line", "", "print(n)\nreturn 1", "E_NAME: print is not declared: the only output is Log(b) with bytes, or Emit(e) with a record"},
	{"panic var", "", "if n > 1 { panic(s) }\nreturn 1", "E_TYPE: the message must be a UTF-8 string literal or constant"},
	{"panic number", "", "if n > 1 { panic(5) }\nreturn 1", "E_TYPE: the message must be a UTF-8 string literal or constant"},
	{"panic err", "var ErrX = errors.New(\"x\")", "if n > 1 { panic(ErrX) }\nreturn 1", ""},
	{"rune", "", "var r rune = 'a'\nreturn 1", "E_NAME: unknown type rune: a character is a number, use uint64"},
	{"uint", "", "var r uint = 1\nreturn 1", "E_NAME: unknown type uint: numbers have no sign, use uint64"},
	{"int64", "", "var r int64 = 1\nreturn 1", "E_NAME: unknown type int64: numbers have no sign, use uint64"},
	{"float64", "", "var r float64 = 1\nreturn 1", "E_NAME: unknown type float64: use a fixed-point type such as ufixed64x2, or whole numbers of a small unit"},
	{"uintptr", "", "var r uintptr = 1\nreturn 1", "E_NAME: unknown type uintptr"},
	{"complex128", "", "var r complex128 = 1\nreturn 1", "E_NAME: unknown type complex128"},
	{"uint32", "", "var r uint32 = 1\nreturn uint64(r)", ""},
	{"uint256", "", "var r uint256 = 1\nreturn 1 + pick(r == 1)", ""},
	{"var x = nil", "", "x := nil\nreturn 1", "E_TYPE: nil is not a value: there are no pointers and no errors to compare. Empty values are \"\", Zero() and arrays with len(xs) == 0"},
	{"assign to call", "func f() uint64 { return 1 }", "f() = 1\nreturn 1", "E_TYPE: expected a name"},
	{"assign to param", "", "s = \"a\"\nreturn len(s)", ""},
	{"assign field of elem", "type P struct { A uint64 }", "ps := []P{{1}}\nps[0].A = 5\nreturn ps[0].A", ""},
	{"assign nested", "", "g := [2][2]uint64{}\ng[1][0] = n\nreturn g[1][0]", ""},
	{"inc elem", "", "g := [2]uint64{}\ng[1]++\nreturn g[1]", ""},
	{"compare chain", "", "return pick(n > 1 == true)", ""},
	{"recursive type", "type P struct { Next []P }", "return 1", "E_CYCLE: record P contains itself"},
	{"nested struct type", "type P struct { A struct { X uint64 } }", "return 1", "E_SYNTAX: unsupported type"},
	{"slice of slices", "", "g := [][]uint64{{1}, {2, 3}}\nreturn g[1][1]", ""},
	{"slice of records", "type P struct { A uint64; S string }", "g := []P{{1, \"a\"}}\ng = append(g, P{2, s})\nreturn g[1].A", ""},
	{"append none", "", "xs := []uint64{1}\nxs = append(xs)\nreturn len(xs)", "E_TYPE: append takes an array and new elements, or two arrays and ..."},
	{"append several", "", "xs := []uint64{1}\nxs = append(xs, 2, 3)\nreturn len(xs)", ""},
	{"append elsewhere", "", "xs := []uint64{1}\nys := append(xs, 2)\nreturn len(ys)", ""},
	{"append without use", "", "xs := []uint64{1}\nappend(xs, 2)\nreturn len(xs)", "E_TYPE: result is not used; assign it to _, or keep the longer array with xs = append(xs, v)"},
	{"append elided", "type P struct { A uint64 }", "g := []P{}\ng = append(g, P{2})\nreturn len(g)", ""},
	{"return several", "func two() (uint64, uint64) { return 1, 2 }\nfunc pass() (uint64, uint64) { return two() }", "x, y := pass()\nreturn x + y", ""},
	{"arg call multi append", "", "return len(b[n:][:1])", ""},
	{"index of call", "func f() [2]uint64 { return [2]uint64{1, 2} }", "return f()[1]", ""},
	{"field of call", "type P struct { A uint64 }\nfunc f() P { return P{1} }", "return f().A", ""},
	{"index of literal", "", "return [3]uint64{1, 2, 3}[n]", ""},
	{"text index", "", "return uint64(\"abc\"[n])", ""},
	{"paren assign", "", "(n) = 1\nreturn n", "E_TYPE: expected a name"},
	{"comment", "", "/* c */ return n // d", ""},
	{"goto label inside", "", "for {\ngoto x\n}\nx:\nreturn 1", "E_SYNTAX: goto is not supported, use a loop with break or continue"},
	{"type param with core slice", "func f[T ~[]uint64](x T) uint64 { return len(x) }", "return f([]uint64{1})", "E_TYPE: ~ stands before a number type, bool, string, bytes or address, not before []uint64"},
	{"numbers constraint +", "func f[T ~uint64 | ~uint8](x T) T { return x + 1 }", "return f(n)", ""},
	{"zero T", "func f[T any](x T) T { var y T\n_ = x\nreturn y }", "return f(n)", ""},
	{"func without result as value", "func f() {}", "x := f()\nreturn 1", "E_TYPE: 1 names for 0 values"},
	{"unused results", "func two() (uint64, uint64) { return 1, 2 }", "two()\nreturn 1", "E_TYPE: result is not used; assign it to _"},
	{"discard", "func f() uint64 { return 1 }", "_ = f()\nreturn 1", ""},
	{"discard two", "func two() (uint64, uint64) { return 1, 2 }", "_, _ = two()\nreturn 1", ""},
	{"slice of a generic result with the spelling byte", "func id[T any](x T) T { return x }", "Log(id([4]byte{1, 2, 3, 4})[:])\nreturn 1", ""},
	{"slice of a generic result with the spelling uint8", "func id[T any](x T) T { return x }", "Log(id([4]uint8{1, 2, 3, 4})[:])\nreturn 1", "E_TYPE: want bytes, got []uint8"},
	{"list of T for byte", "func list[T any](x T) []T { return []T{x} }", "return uint64(list(b[0])[0])", ""},
	{"list of T for uint8", "func list[T any](x T) []T { return []T{x} }", "return uint64(list(uint8(b[0]))[0])", ""},
	{"constant in front of a small number", "", "x := uint8(7)\nreturn uint64(min(1+2, x))", ""},
	{"constant in front of a wide number", "", "x := uint128(7)\nreturn pick(max(1<<100, x) > x)", ""},
	{"constant in front that does not fit", "", "x := uint8(7)\nreturn uint64(min(200+100, x))", "E_TYPE: the constant does not fit uint8"},
	{"constant in front in a generic call", "func big[T uint64 | uint8](a, b T) T { if a > b { return a }; return b }", "x := uint8(7)\nreturn uint64(big(1+2, x))", ""},
	{"asset of zero", "", "itxn.Submit(itxn.AssetConfig{Asset: 0, Fee: 0})\nreturn 1", "E_INNER: Asset is zero, which would create an asset. Leave the field out to create one"},
	{"application of zero", "", "itxn.Submit(itxn.ApplicationCall{ApplicationID: 0, OnCompletion: 4, ApprovalProgram: b, ClearStateProgram: b, Fee: 0})\nreturn 1", "E_INNER: ApplicationID is zero, which would create an application. Leave the field out to create one"},
	{"application that can be zero", "", "itxn.Submit(itxn.ApplicationCall{ApplicationID: n, OnCompletion: 4, ApprovalProgram: b, ClearStateProgram: b, Fee: 0})\nreturn 1", ""},
	{"call of the application zero without programs", "", "itxn.Submit(itxn.ApplicationCall{ApplicationID: 0, Fee: 0})\nreturn 1", ""},
	{"programs without the action of an update", "", "itxn.Submit(itxn.ApplicationCall{ApplicationID: n, ApprovalProgram: b, ClearStateProgram: b, Fee: 0})\nreturn 1", "E_INNER: ApprovalProgram for an existing application is an update, which needs OnCompletion: 4"},
	{"asset that can be zero", "", "itxn.Submit(itxn.AssetConfig{Asset: n, Fee: 0})\nreturn 1", ""},
	{"range over a hexadecimal number", "", "x := uint64(0)\nfor range 0x10 {\nx++\n}\nreturn x", ""},
	{"counted loop to a hexadecimal number", "", "x := uint64(0)\nfor i := 0; i < 0x10; i++ {\nx += i\n}\nreturn x", ""},
	{"loop from one to a hexadecimal number", "", "x := uint64(0)\nfor i := 1; i < 0x10; i++ {\nx += i\n}\nreturn x", ""},
	{"range over a number in parentheses", "", "x := uint64(0)\nfor range (2) {\nx++\n}\nreturn x", ""},
	{"box with a key of a map over lists", "var many = BoxMap[[]uint64, uint64](\"p\")\nvar one = Box[uint64](\"pabc\")", "return 1", "E_SCHEMA: the key of one of many and one can be an entry of the other"},
	{"box with a short key next to a map over lists", "var many = BoxMap[[]uint64, uint64](\"p\")\nvar one = Box[uint64](\"pa\")", "return 1", ""},
	{"event with an underscore", "type _Swapped struct { A uint64 }", "Emit(_Swapped{1})\nreturn 1", ""},
	{"event without a letter", "type _1 struct { A uint64 }", "Emit(_1{1})\nreturn 1", "E_ABI: _1 is not a valid event name"},
	{"Template of a parameter", "func f(Template uint64) {}", "return 1", "E_NAME: parameter Template conflicts with another name: Template is a built-in function"},
	{"Template in a function", "", "return Template(\"A\")", "E_SYNTAX: Template belongs to package declarations, as in const fee = Template[uint64](\"FEE\")"},
}

// The names that a source cannot declare are a closed list. Every other
// built-in name gives way, also one that comes later.
func TestNamesThatGiveWay(t *testing.T) {
	const closed = "Assert Reject Trap Template global app avm itxn Global Local BoxMap " +
		"bool byte uint8 uint16 uint32 uint64 uint128 uint256 uint512 bytes string address biguint legacyuint cell Raw " +
		"txn pay keyreg acfg axfer afrz appl account application asset"
	page, err := os.ReadFile("../docs/TealGo.md")
	if err != nil {
		t.Fatal(err)
	}
	_, line, _ := strings.Cut(string(page), "- These names cannot be declared: ")
	line, _, _ = strings.Cut(line, ". A field of a record")
	var listed []string
	for i, part := range strings.Split(line, "`") {
		if i%2 == 1 {
			listed = append(listed, strings.Fields(part)...)
		}
	}
	if got := strings.Join(listed, " "); got != "true false nil iota "+closed {
		t.Errorf("the page lists %s", got)
	}
	index, err := os.ReadFile("../docs/INTRINSICS.md")
	if err != nil {
		t.Fatal(err)
	}
	_, table, _ := strings.Cut(string(index), "\n## Signatures\n")
	body, seen := "", map[string]bool{}
	for _, name := range strings.Fields(closed + " true false nil iota") {
		seen[name] = true
		refused := regexp.MustCompile("E_NAME: (|parameter |result |type parameter )" + name + " (cannot be declared|conflicts with another name)")
		for _, where := range []string{"const @ = 1", "const @ uint64 = 1", "type @ struct { A uint64 }", "type @ uint64", "func @() {}", "var @ = Box[uint64](\"b\")",
			"func f(@ uint64) {}", "func f() (@ uint64) { return 1 }", "func f[@ any](x uint64) {}", "type R uint64\nfunc (@ R) f() {}", "func f() { @ := 1; _ = @ }",
			"func f() { var @ uint64; _ = @ }", "func f() { const @ = 1 }", "func f() { for @ := range 3 { _ = @ } }", "func f() { for _, @ := range [2]uint64{} { _ = @ } }",
			"func f() { for @ := 0; @ < 3; @++ {} }", "import @ \"tealgo/math\""} {
			src := strings.ReplaceAll(where, "@", name)
			for _, kind := range []string{"app", "package"} {
				with := module("lib/lib.go", "//tealgo:package\npackage lib\n"+src+"\nfunc F() {}\n")
				main := "//tealgo:app\npackage p\n" + src + "\n" + tail
				if kind == "package" {
					main = "//tealgo:app\npackage p\nimport \"" + with.Path + "/lib\"\nfunc g() { lib.F() }\n" + tail
				}
				if _, err := BuildWith("p.go", []byte(main), Options{Module: with}); err == nil || !refused.MatchString(err.Error()) {
					t.Errorf("%s in %s: %v", src, kind, err)
				}
			}
		}
	}
	for _, row := range strings.Split(table, "\n") {
		if !strings.HasPrefix(row, "| `") {
			continue
		}
		for _, name := range regexp.MustCompile("[A-Za-z][A-Za-z0-9_]*").FindAllString(strings.Split(row, "|")[1], -1) {
			if !seen[name] && !token.IsKeyword(name) {
				seen[name] = true
				body += name + " := n\n_ = " + name + "\n"
			}
		}
	}
	if len(seen) < 200 {
		t.Errorf("only %d names", len(seen))
	}
	if _, err := Build("p.go", []byte("//tealgo:app\npackage p\n//tealgo:method\nfunc Run(n uint64) uint64 {\n"+body+"return n\n}\n//tealgo:bare create NoOp\nfunc Create() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n")); err != nil {
		t.Error(err)
	}
}

func TestFrozenForms(t *testing.T) {
	names := map[string]bool{}
	for _, c := range frozen {
		if names[c.name] {
			t.Errorf("%s stands twice", c.name)
		}
		names[c.name] = true
		src := []byte("//tealgo:app global=2,2 extra=3\npackage p\n" + c.top + "\nfunc pick(ok bool) uint64 { if ok { return 1 }; return 0 }\n//tealgo:method\nfunc Run(n uint64, s string, b bytes, who address) uint64 {\n" + c.body + "\n}\n//tealgo:clear\nfunc Gone() bool { return true }\n")
		_, err := Build("p.go", src)
		if c.reason == "" {
			accepted(t, c.name, src)
		}
		got := ""
		if err != nil {
			line, _, _ := strings.Cut(err.Error(), "\n")
			_, got, _ = strings.Cut(line, ": ")
		}
		if got != c.reason {
			t.Errorf("%s\n got %q\nwant %q", c.name, got, c.reason)
		}
	}
}
