package compiler

import (
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"math/rand"
	"strconv"
	"strings"
	"testing"
)

// The length of an array can be an expression over constants, and a function can
// declare constants. The program is that of the numbers themselves.
func TestConstantPairs(t *testing.T) {
	const names = "const size = 4\nconst wide uint8 = size*2 + 1\nconst high = size - 1\nconst deep = 8\nconst (\nzero = iota\none\n)\n"
	comparePairs(t, []pair{
		{"length", names + "type Row struct { A [size]uint64; B [wide]byte; C [size - 1][one + 1]bool }", "r := Row{A: [size]uint64{x, 1: y}}\nr.B[deep] = 7\nr.C[0][one] = on\nLog(Encode(r))",
			"type Row struct { A [4]uint64; B [9]byte; C [3][2]bool }", "r := Row{A: [4]uint64{x, 1: y}}\nr.B[8] = 7\nr.C[0][1] = on\nLog(Encode(r))"},
		{"map", names + "var grid = BoxMap[uint64, [size]uint64](\"r\")\nfunc last(xs [size]uint64) uint64 { return xs[high] }", "grid[x] = [size]uint64{y}\nLog(Itob(last(grid[y])))",
			"var grid = BoxMap[uint64, [4]uint64](\"r\")\nfunc last(xs [4]uint64) uint64 { return xs[3] }", "grid[x] = [4]uint64{y}\nLog(Itob(last(grid[y])))"},
		{"generic", names + "func last[T any](xs [size]T) T { return xs[high] }", "Log(Itob(last([...]uint64{x, y, 3, 4})))",
			"func last[T any](xs [4]T) T { return xs[3] }", "Log(Itob(last([4]uint64{x, y, 3, 4})))"},
		{"named", names + "type Hash [1 << 5]byte", "h := Hash{1}\nh[31] = 2\nLog(Encode(h))", "type Hash [32]byte", "h := Hash{1}\nh[31] = 2\nLog(Encode(h))"},
		{"other forms", "", "a := [0x10]uint64{x}\nb := ['a']byte{1}\nLog(Encode(a) + Encode(b))", "", "a := [16]uint64{x}\nb := [97]byte{1}\nLog(Encode(a) + Encode(b))"},
		{"in a function", "", "const (\nfirst = 1 << iota\nsecond\nthird uint8 = 9\n)\nconst note, big = \"abc\", second * 2\nxs := [big]uint64{second: x}\nLog(note + Itob(first + x + uint64(third)))\nLog(Encode(xs))",
			"", "xs := [4]uint64{2: x}\nLog(\"abc\" + Itob(1 + x + uint64(uint8(9))))\nLog(Encode(xs))"},
		{"in blocks", "", "if on { const k = 3\nx += k } else { const k = 5\nx -= k }\nconst k = 7\nfor i := range k { const k2 = k * 2\ny += i * k2 }\nswitch x {\ncase k: const m = 1\nLog(Itob(m))\ncase k + 1: const m = 2\nLog(Itob(m))\n}\nLog(Itob(x + y))",
			"", "if on { x += 3 } else { x -= 5 }\nfor i := range 7 { y += i * 14 }\nswitch x {\ncase 7: Log(Itob(1))\ncase 8: Log(Itob(2))\n}\nLog(Itob(x + y))"},
		{"typed", "type Phase uint8\n", "const open, closed Phase = 1, 2\nph := open\nif on { ph = closed }\nLog(Encode(ph))", "type Phase uint8\nconst open Phase = 1\nconst closed Phase = 2\n", "ph := open\nif on { ph = closed }\nLog(Encode(ph))"},
	})
}

// A constant of a generic function is that of the types of each call.
func TestConstantOfTypes(t *testing.T) {
	call := runs(t, "func space[T any](n uint64) uint64 { const size = SizeOf[T]() * 2\nvar xs [size]byte\nreturn size + len(xs)*n }\n", "n uint64",
		"Log(Itob(space[uint8](n)))\nLog(Itob(space[uint64](n)))\nLog(Itob(space[[3]uint16](n)))\nLog(Itob(space[uint8](n)))", "run(uint64)void")
	logs, ok := call(bigEndian(10))
	logged(t, "sizes", []string{bigEndian(22), bigEndian(176), bigEndian(132), bigEndian(22)}, logs, ok)
}

func TestConstantsAsInGo(t *testing.T) {
	const size = 3
	const twice = size * 2
	call := runs(t, "const size = 3\nconst twice = size * 2\n", "x uint64", `var xs [twice]uint64
const (
	_ = 10 * iota
	ten
	twenty
	small uint8 = iota << 3
)
for i := range xs { const step = ten + 1; xs[i] = i*step + x }
{ const ten2 = ten * ten; xs[size] += ten2 }
xs[twice-1] = twenty + uint64(small)
for _, v := range xs { Log(Itob(v)) }`, "run(uint64)void")
	for _, x := range []uint64{0, 5, 1 << 40} {
		var xs [twice]uint64
		const (
			_ = 10 * iota
			ten
			twenty
			small uint8 = iota << 3
		)
		for i := range xs {
			const step = ten + 1
			xs[i] = uint64(i)*step + x
		}
		{
			const ten2 = ten * ten
			xs[size] += ten2
		}
		xs[twice-1] = twenty + uint64(small)
		var want []string
		for _, v := range xs {
			want = append(want, bigEndian(v))
		}
		logs, ok := call(bigEndian(x))
		logged(t, "constants", want, logs, ok)
	}
}

// The type checker of Go evaluates random expressions over numbers with and
// without a type. One that it takes has the same value here, wherever it
// stands, and one that it refuses does not build.
func TestNumbersAsInGo(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	var number func(depth int, of string) string
	number = func(depth int, of string) string {
		if depth == 0 {
			n := fmt.Sprint([]uint64{0, 1, 2, 5, 9, 63, 64, 255, 1<<64 - 1}[r.Intn(9)])
			if of != "" && r.Intn(2) == 0 {
				n = of + "(" + n + ")"
			}
			return n
		}
		if r.Intn(3) == 0 {
			return "^" + number(depth-1, of)
		}
		op := []string{"+", "-", "*", "/", "%", "&", "|", "^", "&^", "<<", ">>"}[r.Intn(11)]
		if op == "<<" || op == ">>" {
			return "(" + number(depth-1, of) + op + fmt.Sprint(r.Intn(70)) + ")"
		}
		return "(" + number(depth-1, of) + op + number(depth-1, of) + ")"
	}
	places := []string{ // E is the expression and N its value
		"x = E", "var y uint64 = E; x = y", "const y uint64 = E; x = y", "x = x*3 + E", "x = min(^uint64(0) - x, E)",
		"var y uint64 = N; switch y { case E: x = y; default: x = N ^ 1 }", "x = uint64(E)",
	}
	taken, refused, exact := 0, 0, 0
	var body strings.Builder
	var want []string
	run := func() {
		logs, ok := runs(t, "", "n uint64", body.String(), "run(uint64)void")(bigEndian(0))
		logged(t, body.String(), want, logs, ok)
		body.Reset()
		want = nil
	}
	for i := range 2100 {
		e, place := number(1+r.Intn(3), []string{"", "", "uint64", "uint8"}[r.Intn(4)]), places[i%len(places)]
		inGo := "[1]uint64{" + e + "}"
		if strings.Contains(place, "uint64(E)") {
			inGo = "uint64(" + e + ")"
		}
		_, no := types.Eval(token.NewFileSet(), nil, token.NoPos, inGo)
		n := "0"
		if no == nil {
			value, _ := types.Eval(token.NewFileSet(), nil, token.NoPos, "uint64("+e+")")
			n = constant.ToInt(value.Value).ExactString()
		}
		code := "{\nx := n\n" + strings.NewReplacer("E", e, "N", n).Replace(place) + "\nLog(Itob(x))\n}\n"
		_, err := Build("p.go", []byte(head+"//tealgo:method\nfunc Run(n uint64) {\n"+code+"}\n"+tail))
		if (no == nil) != (err == nil) {
			t.Errorf("%s\nin Go: %v, here: %v", code, no, err)
			continue
		}
		if no != nil {
			refused++
			continue
		}
		if taken++; strings.Contains(e, "^") {
			exact++
		}
		number, _ := strconv.ParseUint(n, 10, 64)
		body.WriteString(code)
		if want = append(want, bigEndian(number)); len(want) == 20 {
			run()
		}
	}
	run()
	if t.Logf("%d taken, %d refused, %d with a complement", taken, refused, exact); min(taken, refused, exact) < 200 {
		t.Error("too few of one kind")
	}
}

// Clients see the number, also if the constant is one of a package.
func TestLengthInterface(t *testing.T) {
	const plain = head + "type Row struct { A [6]uint64; B [32]byte }\n//tealgo:method\nfunc Run(r Row, h [32]byte) [6]uint64 { return r.A }\n" + tail
	const contract = head + "import \"example.com/m/sizes\"\ntype Row struct { A [sizes.Rows * 2]uint64; B sizes.Hash }\n//tealgo:method\nfunc Run(r Row, h [sizes.Bytes]byte) [2 * sizes.Rows]uint64 { return r.A }\n" + tail
	const library = "//tealgo:package\npackage sizes\n\nconst Rows = 3\nconst Bytes = SizeOf[Hash]()\n\ntype Hash [width]byte\n\nconst width = 1 << 5\n"
	a := mustBuild(t, plain)
	b, err := BuildWith("p.go", []byte(contract), Options{Module: module("sizes/sizes.go", library)})
	if err != nil {
		t.Fatal(err)
	}
	if string(a.Files["approval.bin"]) != string(b.Files["approval.bin"]) || !strings.Contains(string(b.Files["contract.arc56.json"]), "((uint64[6],byte[32]),byte[32])") && !strings.Contains(string(b.Files["contract.arc56.json"]), `"byte[32]"`) {
		t.Errorf("%s", b.Files["contract.arc56.json"])
	}
}

func TestRejectConstants(t *testing.T) {
	const template = "G has a value only when somebody builds, but the length of an array is part of its type and of what clients see: write the length into the source"
	const top = "const G = Template[uint64](\"G\")\nconst more = G + 1\nconst size = 4\n"
	source := func(body string) string {
		return head + top + "//tealgo:method\nfunc Run(n uint64, b bytes) {\n" + body + "\n}\n" + tail
	}
	for _, c := range []struct{ at, body, reason string }{
		{"n]", "var xs [n]uint64; _ = xs", "E_TYPE: n is a variable, and only constants can stand here"},
		{"nope]", "var xs [nope]uint64; _ = xs", "E_NAME: nope is not declared"},
		{"G]", "var xs [G]uint64; _ = xs", "E_TYPE: " + template},
		{"more*2", "var xs [more*2]uint64; _ = xs", "E_TYPE: " + template},
		{"G]", "_ = [G]uint64{}", "E_TYPE: " + template},
		{"size - 4", "var xs [size - 4]uint64; _ = xs", "E_ABI: an array holds 1 to 65535 elements"},
		{"size - 5", "var xs [size - 5]uint64; _ = xs", "E_ABI: an array holds 1 to 65535 elements"},
		{"1 << 80", "var xs [1 << 80]byte; _ = xs", "E_ABI: an array holds 1 to 65535 elements"},
		{"65536", "var xs [65536]byte; _ = xs", "E_ABI: an array holds 1 to 65535 elements"},
		{"b)", "var xs [len(b)]byte; _ = xs", "E_TYPE: b is a variable, and only constants can stand here"},
		{`"a"`, `var xs ["a"]byte; _ = xs`, "E_TYPE: the length of an array is an integer constant"},
		{"k := 2", "const k = 1\nk := 2; _ = k", "E_NAME: k conflicts with another name: it is a constant, declared on line 8"},
		{"k = 2", "const k = 1\nk = 2", "E_TYPE: k is not a variable"},
		{"k = 2", "const k = 1\nconst k = 2", "E_NAME: k is already declared"},
		{"k = 2", "const k = 1\n{ const k = 2 }", "E_NAME: k is already the name of a constant around this block, take another one"},
		{"k = 2", "k := 1; _ = k\nconst k = 2", "E_NAME: k is already the name of a variable, take another one"},
		{"n = 1", "const n = 1", "E_NAME: n is already the name of a variable, take another one"},
		{"size = 1", "const size = 1", "E_NAME: size conflicts with another name: it is a constant, declared on line 5"},
		{"k)", "Log(Itob(k))\nconst k = 1", "E_NAME: k is not declared"},
		{"k)", "{ const k = 1 }\nLog(Itob(k))", "E_NAME: k is not declared"},
		{"k", "const k = k", "E_NAME: k is not declared"},
		{"n + 1", "const k = n + 1", "E_TYPE: n is a variable, and only constants can stand here"},
		{"Template", "const k = Template[uint64](\"K\")", "E_SYNTAX: declare the constant of a template outside of functions, where a reader looks for what a build sets"},
		{"256", "const k uint8 = 256", "E_TYPE: the constant does not fit uint8"},
		{"type T", "type T struct { A uint64 }", "E_SYNTAX: a function declares only variables and constants, declare types outside of it"},
	} {
		src := source(c.body)
		at := strings.Index(c.body, c.at)
		if c.body == "const k = k" {
			at = len(c.body) - 1
		}
		at += strings.Index(src, c.body)
		_, err := BuildWith("p.go", []byte(src), Options{Templates: map[string]string{"G": "5"}})
		if want := "p.go:" + lineOf(src, at) + ": " + c.reason; err == nil || err.Error() != want {
			t.Errorf("%s\n got %v\nwant %s", c.body, err, want)
		}
	}
	// A failed constant hides no other error and causes none.
	if _, err := Build("p.go", []byte(strings.ReplaceAll(source("const k = 1 / 0\nLog(Itob(k + 1))\nvar xs [k]uint64\n_ = xs"), "Template[uint64](\"G\")", "5"))); err == nil || strings.Contains(err.Error(), "\n") {
		t.Error(err)
	}
}

// lineOf gives the line and the column of an offset.
func lineOf(src string, at int) string {
	return strconv.Itoa(strings.Count(src[:at], "\n")+1) + ":" + strconv.Itoa(at-strings.LastIndex(src[:at], "\n"))
}

// A constant takes the type of a conversion, and a group declares several types.
func TestConversionsAndGroups(t *testing.T) {
	comparePairs(t, []pair{
		{"text", "type Role string\nconst admin, other = Role(\"admin\"), Role(plain)\nconst plain = \"x\"\n", "r := admin\nif on { r = other }\nLog(bytes(r))",
			"type Role string\nconst admin Role = \"admin\"\nconst other Role = \"x\"\n", "r := admin\nif on { r = other }\nLog(bytes(r))"},
		{"flags", "type Flag bool\nconst set = Flag(true)\nconst also = (Flag(yes))\nconst yes = true\n", "f := set\nif on { f = also }\nLog(Encode(f))",
			"type Flag bool\nconst set Flag = true\n", "f := set\nif on { f = set }\nLog(Encode(f))"},
		{"sums", "type Role string\nconst a = \"x\" + \"y\"\nconst b, c = a + \"z\", Role(\"m\") + a\nconst d string = a + b\nconst e = \"k\" + d\nvar held = Global[uint64](b)\n", "held = x\nLog(b + bytes(c) + bytes(d) + bytes(e))",
			"type Role string\nvar held = Global[uint64](\"xyz\")\n", "held = x\nLog(\"xyz\" + bytes(Role(\"mxy\")) + bytes(string(\"xyxyz\")) + bytes(string(\"kxyxyz\")))"},
		{"blank parameters", "func f(a, _ uint64, _ bytes, b uint64) uint64 { return a + b }\nfunc g[T any](_ T, n uint64) uint64 { return n }\nfunc (p Position) h(_ uint64, n uint64) uint64 { return n + p.A }\n", "Log(Itob(f(x, y, \"\", 3) + g(on, y) + p.h(1, 2)))",
			"func f(a, i uint64, j bytes, b uint64) uint64 { return a + b }\nfunc g[T any](i T, n uint64) uint64 { return n }\nfunc (p Position) h(i uint64, n uint64) uint64 { return n + p.A }\n", "Log(Itob(f(x, y, \"\", 3) + g(on, y) + p.h(1, 2)))"},
		{"built in", "", "const a, b = string(\"ab\"), bytes(\"cd\")\nconst c = bytes(a)\nLog(bytes(a) + b + c)",
			"", "const a string = \"ab\"\nconst b bytes = \"cd\"\nconst c bytes = \"ab\"\nLog(bytes(a) + b + c)"},
		{"fixed point", "type Price ufixed64x2\nconst low = Price(1.25)\n", "Log(Encode(low))", "type Price ufixed64x2\nconst low Price = 1.25\n", "Log(Encode(low))"},
		{"group", "type (\n// Part is one.\nPart struct { N Amount; Of Role }\nAmount uint64\nRole = string\nHash [4]byte\nNumber interface { ~uint64 }\n)\nfunc add[T Number](a, b T) T { return a + b }\n",
			"l := Part{add(Amount(x), 2), \"r\"}\nLog(Encode(l) + Encode(Hash{1}))",
			"type Part struct { N Amount; Of string }\ntype Amount uint64\ntype Hash [4]byte\ntype Number interface { ~uint64 }\nfunc add[T Number](a, b T) T { return a + b }\n",
			"l := Part{add(Amount(x), 2), \"r\"}\nLog(Encode(l) + Encode(Hash{1}))"},
	})
	event := func(types string) string {
		return head + types + "//tealgo:method\nfunc Run(n uint64) { Emit(Leg{N: n}); Emit(Other{n}) }\n" + tail
	}
	group := mustBuild(t, event("type (\n// Leg is one of two.\nLeg struct { N uint64 }\n// Other is the second.\nOther struct { N uint64 }\n)\n"))
	single := mustBuild(t, event("// Leg is one of two.\ntype Leg struct { N uint64 }\n// Other is the second.\ntype Other struct { N uint64 }\n"))
	if a, b := string(group.Files["contract.arc56.json"]), string(single.Files["contract.arc56.json"]); a != b || !strings.Contains(a, "Other is the second.") {
		t.Errorf("%s\n%s", a, b)
	}
	refusals(t, []struct{ at, body, reason string }{
		{"b = a", "const a = string(\"x\")\nb = a", "E_TYPE: b is bytes, not string, convert it with bytes(...)"},
		{"a\n", "const a = bool(true)\nvar f Flag = a\n_ = f", "E_TYPE: f is Flag, not bool, convert it with Flag(...)"},
		{"on)", "const on2 = Flag(on)", "E_NAME: on is not declared"},
		{"n)", "const k = bytes(n)", "E_TYPE: n is a variable, and only constants can stand here"},
		{"true", "const k = string(true)", "E_TYPE: cannot convert bool to string"},
		{"+", "const k = \"a\" + 5", "E_TYPE: operator + on bytes and uint64 in a constant"},
		{"+", "const k = string(\"a\") + bytes(\"b\")", "E_TYPE: operator + on string and bytes in a constant"},
		{"nope", "const k = \"a\" + nope", "E_NAME: nope is not declared"},
		{"\"" + strings.Repeat("a", 4000), "const k = \"" + strings.Repeat("a", 4000) + "\" + \"" + strings.Repeat("a", 97) + "\"", "E_TYPE: a constant holds at most 4096 bytes"},
		{"5", "const k = string(5)", "E_TYPE: cannot convert uint64 to string"},
	}, func(body string) string {
		return head + "type Flag bool\n//tealgo:method\nfunc Run(n uint64, b bytes) {\n" + body + "\n}\n" + tail
	})
}
