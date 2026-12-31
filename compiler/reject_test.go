package compiler

import (
	"crypto/sha512"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

const head = "//tealgo:app\npackage p\n"
const tail = "\n//tealgo:clear\nfunc Clear() bool { return true }\n"
const route = "\n//tealgo:method\nfunc Run() {}\n"

// want compiles src and requires one diagnostic identifier at the given text.
// The marker is the first match at or after from.
func want(t *testing.T, id, at, src string, from int) {
	t.Helper()
	wantWith(t, id, at, src, from, nil)
}

func wantWith(t *testing.T, id, at, src string, from int, values map[string]string) {
	t.Helper()
	a, err := BuildWith("x/contract.go", []byte(src), Options{Templates: values})
	var list front.Errors
	if !errors.As(err, &list) || a != nil {
		t.Errorf("accepted, want %s:\n%s", id, src)
		return
	}
	d := list[0]
	if d.ID != id || d.File != "contract.go" {
		t.Errorf("got %v, want %s:\n%s", err, id, src)
		return
	}
	if at == "" {
		return
	}
	offset := strings.Index(src[from:], at)
	if offset < 0 {
		t.Fatalf("bad test marker %q", at)
	}
	offset += from
	before := src[:offset]
	line := strings.Count(before, "\n") + 1
	col := offset - strings.LastIndex(before, "\n")
	if d.Offset != offset || d.Line != line || d.Col != col {
		t.Errorf("got %v, want %d:%d %q", d, line, col, at)
	}
}

// inBody places statements in a method with typed inputs.
func inBody(body string) string {
	return head + "var price = Global[uint64](\"p\")\nvar name = Global[bytes](\"n\")\nvar seen = Local[address](\"s\")\n" +
		"const top uint64 = 9\nconst tag bytes = \"t\"\n" +
		"func helper(n uint64) uint64 { return n }\nfunc void(n uint64) {}\nfunc two() (uint64, bytes) { return 1, \"\" }\n" +
		"//tealgo:method\nfunc Run(x uint64, on bool, who address, data bytes, text string) {\n" + body + "\n}\n" + tail
}

// manyArgs declares n parameters of one byte.
func manyArgs(n int) (s string) {
	for i := range n {
		s += fmt.Sprintf("b%d uint8, ", i)
	}
	return s
}

func TestAcceptedBase(t *testing.T) {
	for _, src := range []string{head + route + tail, inBody(""), inBody("x = helper(top)\nvoid(x)\n_, b := two()\n_ = b + tag + data")} {
		if _, err := Build("ok.go", []byte(src)); err != nil {
			t.Errorf("%v\n%s", err, src)
		}
	}
}

// A name that means nothing is E_NAME wherever a constant is needed, before any
// error about routes. A constant that failed is reported once.
func TestMissingConstant(t *testing.T) {
	for _, src := range []string{
		"var g = Global[uint64](missing)\n", "var g = Local[uint64](missing)\n", "var g = BoxMap[uint64, uint64](missing)\n",
		"//tealgo:method\nfunc F(x bytes) {\nswitch x {\ncase missing:\ndefault:\n}\n}\n", "//tealgo:method\nfunc F(x bytes) {\nswitch x {\ncase (missing):\ndefault:\n}\n}\n",
		"//tealgo:method\nfunc F(x bytes) {\nswitch x {\ncase Selector(missing):\ndefault:\n}\n}\n", "//tealgo:method\nfunc F() bytes { return Selector(missing) }\n",
		"//tealgo:method\nfunc F() { ScratchPut(missing, 1) }\n", "//tealgo:method\nfunc F() uint64 { return ScratchGet[uint64](missing) }\n",
		"//tealgo:method\nfunc F() { _ = ScratchRaw(missing) }\n", "//tealgo:method\nfunc F() uint64 { return GroupScratch[uint64](0, missing) }\n",
		"//tealgo:method\nfunc F() { _ = GroupScratchRaw(0, missing) }\n", "//tealgo:method\nfunc F() { _ = InnerField(missing, CreatedAssetID) }\n",
		"//tealgo:method\nfunc F() { _ = InnerElement(missing, Logs, 0) }\n", "//tealgo:method\nfunc F() { _ = InnerElement(0, Logs, missing) }\n",
		"//tealgo:method\nfunc F() bytes { return txn.ApplicationArgs[missing] }\n", "//tealgo:method\nfunc F() { InnerSet(Receiver, missing) }\n",
		"//tealgo:method\nfunc F(x bytes) bool { return VerifyRSA2048(sha256, x, x, missing) }\n", "//tealgo:method\nfunc F() {\nfor i := range missing {\nLog(Itob(i))\n}\n}\n",
		"type v interface { F() }\n//tealgo:method\nfunc F() { v{ApplicationID: 1, Fee: 0, Program: missing}.F() }\n",
	} {
		src := head + src // without a clear program, which is E_ROUTE
		want(t, "E_NAME", "missing", src, 0)
		_, err := Build("contract.go", []byte("//tealgo:app\npackage p\nconst missing bytes = 1\n"+strings.TrimPrefix(src, head)+"//tealgo:method\nfunc Other() {}\n"+tail))
		var list front.Errors
		if !errors.As(err, &list) || len(list) != 1 || list[0].Line != 3 {
			t.Errorf("got %v\n%s", err, src)
		}
	}
	// Other names are no constants.
	for _, name := range []string{"F", "Sqrt", "uint64"} { // a parameter is a value, see later_test.go
		want(t, "E_TYPE", name+":", head+"//tealgo:method\nfunc F(x bytes) {\nswitch x {\ncase "+name+":\ndefault:\n}\n}\n"+tail, len(head)+40)
	}
	// So does the name of a parameter hide the built-in, also in a raw return.
	raw := func(result string) string {
		return head + "//tealgo:method\nfunc F(RawResult bytes) Raw[uint64] { return " + result + "[uint64](RawResult) }\n" + tail
	}
	want(t, "E_TYPE", "RawResult[", raw("RawResult"), 0)
	mustBuild(t, raw("avm.RawResult"))
}

// A name that is declared later and is no constant fails like one that is
// declared before, whether anything uses the result or not.
func TestLaterName(t *testing.T) {
	const later = "\nvar b = Global[uint64](\"k\")\n"
	for _, first := range []string{"var a = Global[uint64](b)", "var a = BoxMap[uint64, uint64](b)"} {
		src := "//tealgo:app global=4,4\npackage p\n" + first + later
		want(t, "E_TYPE", "a =", src+"//tealgo:method\nfunc Run() { a.Delete() }\n"+tail, 0)
		want(t, "E_TYPE", "a =", src+route+tail, 0)
	}
	for _, first := range []string{"const a uint64 = b", "const a = b", "const a = 1 + b", "const (\na uint64 = 2 * (b - 1)\n)"} {
		src := "//tealgo:app global=4,4\npackage p\n" + first + later
		want(t, "E_TYPE", "a", src+"//tealgo:method\nfunc Run() { GPut(\"z\", a) }\n"+tail, strings.Index(src, first))
	}
}

func TestRejectUnit(t *testing.T) {
	method := func(d, f string) string { return head + d + "\n" + f + tail }
	for _, tc := range []struct{ id, at, src string }{
		{"E_INPUT", "", head + "// \xff" + route + tail},
		{"E_PARSE", "", head + "func ("},
		{"E_PARSE", "{\n//tealgo:clear", head + "//line other.go:1000\nfunc f( {" + tail},
		{"E_DIRECTIVE", "//tealgo:app", "/* x */ //tealgo:app\npackage p\n" + route + tail},
		{"E_DIRECTIVE", "//tealgo:method", method("/* x */ //tealgo:method", "func F() {}")},
		{"E_DIRECTIVE", "package", "package p\n" + route + tail},
		{"E_DIRECTIVE", "//tealgo:app", "//tealgo:app local=1,1 global=1,1\npackage p\n" + route + tail},
		{"E_DIRECTIVE", "//tealgo:app", "//tealgo:app  extra=1\npackage p\n" + route + tail},
		{"E_DIRECTIVE", "//tealgo:app", "//tealgo:app extra=-1\npackage p\n" + route + tail},
		{"E_DIRECTIVE", "//tealgo:app", "//tealgo:app miss=ignore\npackage p\n" + route + tail},
		{"E_DIRECTIVE", "//tealgo:method\n\n", method("//tealgo:method\n", "func F() {}") + route},
		{"E_DIRECTIVE", "//tealgo:method", method("//tealgo:method", "const c uint64 = 1") + route},
		{"E_DIRECTIVE", "//tealgo:mehtod", method("//tealgo:mehtod", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method call ClearState", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method create CloseOut", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method create UpdateApplication", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method call NoOp,NoOp", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method call NoOp, OptIn", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method call NoOp trailing=ignore name=x", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method call OptIn readonly", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method ", method("//tealgo:method create NoOp readonly", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:bare c", method("//tealgo:bare call NoOp name=x", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:wire", method("//tealgo:wire call NoOp f()void", "func F() bool { return true }")},
		{"E_DIRECTIVE", "//tealgo:bare", method("//tealgo:method\n//tealgo:bare call OptIn", "func F() {}")},
		{"E_DIRECTIVE", "//tealgo:method call OptIn", method("//tealgo:method\n//tealgo:method call OptIn name=g", "func F() {}")},
		{"E_INPUT", "\"fmt", head + "import \"fmt\"\n" + route + tail},
		{"E_SYNTAX", "x uint64", head + "var x uint64 = 1\n" + route + tail},
		{"E_TYPE", "address) f", head + "func (a address) f() {}\n" + route + tail},
		{"E_SYNTAX", "//go:build", "//go:build linux\n\n" + head + route + tail},
		{"E_SYNTAX", "//+build", "//+build linux\n\n" + head + route + tail},
		{"E_SYNTAX", "//  +build", "//  +build linux\n\n" + head + route + tail},
		{"E_SYNTAX", "017", head + "const c uint64 = 017\n" + route + tail},
		{"E_SYNTAX", "0_1", head + "const c uint64 = 0_1\n" + route + tail},
		{"E_NAME", "main", head + "func main() {}\n" + route + tail},
		{"E_NAME", "Trap", head + "func Trap() {}\n" + route + tail},
		{"E_NAME", "global", head + "func global() {}\n" + route + tail},
		{"E_NAME", "asset uint64", head + "func f(asset uint64) {}\n" + route + tail},
		{"E_NAME", "missing", head + "func f(a missing) {}\n" + route + tail},
		{"E_ROUTE", "//tealgo:app", head + "func a() {}\nfunc b() {}\n" + tail}, // two unannotated helpers
		{"E_ROUTE", "//tealgo:app", head + route},
		{"E_ROUTE", "//tealgo:clear\nfunc Other", head + route + tail + "//tealgo:clear\nfunc Other() bool { return true }"},
		{"E_ROUTE", "func Clear()", head + route + "//tealgo:clear\nfunc Clear() {}"},
		{"E_ROUTE", "func Clear()", head + route + "//tealgo:clear version-only\nfunc Clear() bool { return true }"},
		{"E_ROUTE", "func Empty()", head + route + "//tealgo:clear version-only\nfunc Empty() {}"},
		{"E_ROUTE", "//tealgo:method call NoOp\n", method("//tealgo:method\n//tealgo:method call NoOp", "func F() {}")},
		{"E_ROUTE", "//tealgo:method\nfunc Run", method("//tealgo:method call NoOp name=run", "func F(a uint64) {}") + route},
		{"E_ROUTE", "//tealgo:bare call NoOp", method("//tealgo:bare call OptIn,NoOp", "func F() {}") + "//tealgo:bare call NoOp\nfunc G() {}"},
		{"E_ROUTE", "func F(", method("//tealgo:bare call NoOp", "func F(a uint64) {}")},
		{"E_ROUTE", "func F(", method("//tealgo:router", "func F() {}")},
		{"E_ROUTE", "//tealgo:method", method("//tealgo:router", "func F() bool { return true }") + route},
		{"E_ROUTE", "//tealgo:app", "//tealgo:app miss=reject\npackage p\n//tealgo:router\nfunc F() bool { return true }" + tail},
		{"E_ABI", "//tealgo:wire", method("//tealgo:router\n//tealgo:wire call NoOp f(uint65)void", "func F() bool { return true }")},
		{"E_ABI", "//tealgo:wire", method("//tealgo:router\n//tealgo:wire call NoOp f()", "func F() bool { return true }")},
		{"E_ABI", "//tealgo:wire", method("//tealgo:router\n//tealgo:wire call NoOp f(uint512[65535])void", "func F() bool { return true }")},
		{"E_ROUTE", "//tealgo:wire call NoOp,OptIn", method("//tealgo:router\n//tealgo:wire call NoOp f()void\n//tealgo:wire call NoOp,OptIn f()void", "func F() bool { return true }")},
		{"E_ROUTE", "//tealgo:wire call OptIn", method("//tealgo:router\n//tealgo:wire call NoOp f()void\n//tealgo:wire call OptIn f(uint64)void", "func F() bool { return true }")},
		{"E_SCHEMA", "\"\\x6b\"", head + "var a = Global[uint64](\"k\")\nvar b = Global[bytes](\"\\x6b\")\n" + route + tail},
		{"E_SCHEMA", "//tealgo:app", "//tealgo:app global=0,1\npackage p\nvar a = Global[uint64](\"k\")\n" + route + tail},
		{"E_SCHEMA", "//tealgo:app", "//tealgo:app local=10,7\npackage p\n" + route + tail},
		{"E_SCHEMA", "//tealgo:app", "//tealgo:app extra=8\npackage p\n" + route + tail},
		{"E_SCHEMA", "avm.GPut", head + "func f() { avm.GPut(\"k\", 1) }\n" + route + tail}, // even in an unused helper
		{"E_SCHEMA", "LDelete", "//tealgo:app global=1,1\npackage p\nfunc f(a address) { LDelete(a, \"k\") }\n" + route + tail},
		{"E_SCHEMA", "\"" + strings.Repeat("k", 65), head + "var a = Global[uint64](\"" + strings.Repeat("k", 65) + "\")\n" + route + tail},
		{"E_TYPE", "bool]", head + "var a = Global[bool](\"k\")\n" + route + tail},
		{"E_TYPE", "0]", head + "var a = Global[0](\"k\")\n" + route + tail},
		{"E_TYPE", "1)\n", head + "var a = Global[uint64](1)\n" + route + tail},
		{"E_TYPE", "\"x\"\n", head + "const c uint64 = \"x\"\n" + route + tail},
		{"E_TYPE", "18446744073709551616", head + "const c uint64 = 18446744073709551616\n" + route + tail},
		{"E_TYPE", "256", head + "const c uint8 = 256\n" + route + tail},
		{"E_TYPE", "uint32]", head + "var a = Global[uint32](\"k\")\n" + route + tail},
		{"E_ABI", "biguint", method("//tealgo:method", "func F(a biguint) {}")},
		{"E_ABI", "legacyuint", method("//tealgo:method", "func F() legacyuint { return Legacy(1) }")},
		{"E_CYCLE", "A }", head + "type A struct { X []B }\ntype B struct { Y A }\n" + route + tail},
		{"E_ABI", "Raw[uint64]", head + "func f(a Raw[uint64]) {}\n" + route + tail},
		{"E_ABI", "Raw[uint64]", method("//tealgo:method", "func F(a [2]Raw[uint64]) {}")},
		{"E_ABI", "Raw[bool]", method("//tealgo:method", "func F(a Raw[Raw[bool]]) {}")},
		{"E_ABI", "pay]", method("//tealgo:method", "func F(a Raw[pay]) {}")},
		{"E_ABI", "account]", method("//tealgo:method", "func F() Raw[account] { return RawResult[account](\"\") }")},
		{"E_ABI", "Raw[bool]", method("//tealgo:method", "func F() (Raw[bool], bool) { return true, true }")},
		{"E_ABI", "RawResult", method("//tealgo:method", "func F() { _ = RawResult[bool](\"\") }")},
		{"E_TYPE", "return x", method("//tealgo:method", "func F() Raw[bytes] { x := \"\"\nreturn x }")},
		{"E_TYPE", "string]", method("//tealgo:method", "func F() Raw[bytes] { return RawResult[string](\"\") }")},
		{"E_TYPE", "a}", method("//tealgo:method", "func F(a Raw[bool]) { _ = [1]bool{a} }")},
		{"E_TYPE", "a = true", method("//tealgo:method", "func F(a Raw[bool]) { a = true }")},
		{"E_ABI", "(a uint64", method("//tealgo:method", "func F(a uint64, b uint64, c uint64, d uint64, e uint64, f1 uint64, g uint64, h uint64, i uint64, j uint64, k uint64, l uint64, m uint64, n uint64, o Raw[bool], q bool) {}")},
		{"E_NAME", "X uint64 }", head + "type A struct { X bool; X uint64 }\n" + route + tail},
		{"E_NAME", "_ uint64", head + "type A struct { _ uint64 }\n" + route + tail},
		{"E_NAME", "none }", head + "type A struct { X none }\n" + route + tail},
		{"E_ABI", "A struct", head + "type A struct {}\n" + route + tail},
		{"E_ABI", "A struct", head + "type A struct { X [4000]byte; Y [97]byte }\n" + route + tail},
		{"E_ABI", "biguint }", head + "type A struct { X biguint }\n" + route + tail},
		{"E_CYCLE", "a() {", head + "func a() { b() }\nfunc b() { a() }\n" + route + tail},
		{"E_CYCLE", "a() {", head + "func a() { a() }\n" + route + tail},
		{"E_READONLY", "seen.Set(who, who)", head + "var seen = Local[address](\"s\")\n//tealgo:readonly\nfunc F(who address) { seen.Set(who, who) }" + tail},
		{"E_READONLY", "inner()\n}", head + "var seen = Global[uint64](\"s\")\nfunc deep() { seen.Delete() }\nfunc inner() { if false { deep() } }\n//tealgo:readonly\nfunc F() {\ninner()\n}" + tail},
		// A cell is a local value, and a bare Raw announces nothing.
		{"E_ABI", "cell)", head + "func f(a cell) {}\n" + route + tail},
		{"E_ABI", "cell {", head + "func f() cell { return Raw }\n" + route + tail},
		{"E_ABI", "cell]", head + "var a = Global[cell](\"k\")\n" + route + tail},
		{"E_ABI", "cell, uint64]", head + "var a = BoxMap[cell, uint64](\"k\")\n" + route + tail},
		{"E_ABI", "cell }", head + "type A struct { X cell }\n" + route + tail},
		{"E_ABI", "cell)", method("//tealgo:method", "func F(a cell) {}")},
		{"E_ABI", "Raw)", method("//tealgo:method", "func F(a Raw) {}")},
		{"E_SYNTAX", "-1", head + "const c uint64 = -1\n" + route + tail},
		{"E_TYPE", "(1))", head + "var a = Global[uint64]((1))\n" + route + tail},
		{"E_SYNTAX", "...uint64", head + "func f(a ...uint64) {}\n" + route + tail},
		{"E_SYNTAX", "X }", head + "type A struct { X }\n" + route + tail},
		{"E_SYNTAX", "X uint64 `", head + "type A struct { X uint64 `json:\"x\"` }\n" + route + tail},
		{"E_SYNTAX", "2\n", head + "var a = 2\n" + route + tail},
		{"E_SYNTAX", "f()\n", head + "var a = f()\n" + route + tail},
		{"E_TYPE", "Global(", head + "var a = Global(\"k\")\n" + route + tail},
		{"E_SYNTAX", "uint64) {}", head + "func f(uint64) {}\n" + route + tail},
		{"E_SYNTAX", "List[uint64]", head + "func f(a List[uint64]) {}\n" + route + tail},
		{"E_ABI", "(a [4000]byte", method("//tealgo:method", "func F(a [4000]byte, "+manyArgs(13)+"o [4000]byte, p [4000]byte) {}")},
		{"E_ABI", "([4000]byte, [97]byte)", method("//tealgo:method", "func F() ([4000]byte, [97]byte) { return [4000]byte{}, [97]byte{} }")},
		// Unused helpers are checked like the others.
		{"E_NAME", "missing", head + "func f() { x := missing\n_ = x }\n" + route + tail},
		{"E_TYPE", "+ true", head + "func f(a uint64) uint64 { return a + true }\n" + route + tail},
		// None of these ends a function.
		{"E_FLOW", "", head + "func f() uint64 { Assert(false) }\n" + route + tail},
		{"E_FLOW", "", head + "func stop() { Trap() }\nfunc f() uint64 { stop() }\n" + route + tail},
		{"E_FLOW", "", head + "func f() uint64 { for i := range 3 { return i } }\n" + route + tail},
		{"E_ROUTE", "//tealgo:router\nfunc G", method("//tealgo:router", "func F() bool { return true }") + "//tealgo:router\nfunc G() bool { return true }"},
		{"E_FLOW", "}\n//tealgo:clear", head + "//tealgo:method\nfunc F(on bool) uint64 {\nif on { return 1 }\n}\n//tealgo:clear\nfunc Clear() bool { return true }"},
	} {
		want(t, tc.id, tc.at, tc.src, 0)
	}
}

// Sizes follow the ARC-4 encoding rules, with limits from section 3.
func TestWireLimits(t *testing.T) {
	list := func(n int, name string) string { return strings.TrimSuffix(strings.Repeat(name+",", n), ",") }
	for _, tc := range []struct {
		signature string
		ok        bool
	}{
		{"f(" + list(15, "pay") + ")void", true},
		{"f(" + list(16, "pay") + ")void", false},
		{"f(" + list(15, "txn") + "," + list(20, "uint64") + ")void", true},
		{"f(byte[4096])void", true},
		{"f(byte[4097])void", false},
		{"f(uint64[512])void", true},
		{"f(uint64[600])void", false},
		{"f()uint64[513]", false},
		{"f(bool[32768])void", true},
		{"f(bool[32769])void", false},
		{"f(string[1024])void", true}, // offset and count for each element
		{"f(string[1025])void", false},
		{"f(uint8[65535][65535][65535][65535][65535][65535])void", false},
		{"f((byte[4095],bool,bool))void", true},
		{"f((byte[4095],bool,byte,bool))void", false},
		{"f((byte[4092],string))void", true},
		{"f((byte[4093],string))void", false},
		{"f(uint512[65535][])void", false},
		{"f(uint512[64][])void", true}, // an empty sequence fits
		// Separate slots may be large, the packed tail is one value.
		{"f(" + list(15, "byte[4096]") + ")void", true},
		{"f(" + list(14, "byte") + ",byte[4000],byte[96])void", true},
		{"f(" + list(14, "byte") + ",byte[4000],byte[96],account)void", false},
	} {
		_, err := Build("ok.go", []byte(inBody("Log(Selector(\""+tc.signature+"\"))")))
		if tc.ok && err != nil || !tc.ok && !strings.Contains(fmt.Sprint(err), "E_ABI") {
			t.Errorf("%.80s: %v, want accepted %v", tc.signature, err, tc.ok)
		}
	}
}

// Entry bodies share scratch, since only one of them runs.
func TestScratchReuse(t *testing.T) {
	var src strings.Builder
	src.WriteString("//tealgo:app extra=7\npackage p\nvar a = Global[address](\"a\")\nvar v = Global[uint64](\"v\")\nvar c = Local[uint64](\"c\")\n")
	for i := range 50 {
		fmt.Fprintf(&src, "//tealgo:method\nfunc M%d(who address) { a.Set(a.GetOr(who)); v.Set(v.GetOr(0) + c.GetOr(who, 0)) }\n", i)
		fmt.Fprintf(&src, "//tealgo:method\nfunc N%d() bool { x, ok := a.Get(); return ok && x == Zero() }\n", i)
	}
	out, err := Build("ok.go", []byte(src.String()+tail))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(out.Files["approval.teal"]), "\n") {
		var n int
		if _, err := fmt.Sscanf(line, "store %d", &n); err == nil && n > 8 {
			t.Fatal("scratch is not reused:", line)
		}
	}
}

func TestRejectSize(t *testing.T) {
	blob, other := strings.Repeat("x", 1000), strings.Repeat("y", 1050) // equal ones would share their bytes
	src := func(app string) string {
		return "//tealgo:app" + app + "\npackage p\n//tealgo:method\nfunc Run() {\nLog(\"" + blob + "\")\nLog(\"" + other + "\")\n}" + tail
	}
	want(t, "E_SIZE", "", src(""), 0)
	if _, err := Build("ok.go", []byte(src(" extra=1"))); err != nil {
		t.Error(err)
	}
}

func TestRejectBody(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_TYPE", "return Trap()", "return Trap()"},
		{"E_TYPE", "return Reject()", "return Reject()"},
		{"E_TYPE", "return avm.Trap()", "return avm.Trap()"},
		{"E_TYPE", "return void(x)", "return void(x)"},
		{"E_TYPE", "nonsense", "switch data {\ncase Selector[nonsense](\"f()void\"):\ndefault:\n}"},
		{"E_STACK", "", "_ = " + strings.Repeat("(x + ", 1000) + "x" + strings.Repeat(")", 1000)},
		{"E_SYNTAX", ";", ";"},
		{"E_SYNTAX", "...)", "void(x...)"},
		{"E_SYNTAX", "Global[uint64](\"q\")", "_ = Global[uint64](\"q\")"},
		{"E_SYNTAX", "for 1", "for 1 = range 3 {}"},
		{"E_TYPE", "top = 1", "top = 1"},
		{"E_TYPE", "Size()", "x = x.Size()"},
		{"E_TYPE", "uint64](x)", "x = helper[uint64](x)"},
		{"E_TYPE", "x)", "x = Len(x)"},
		{"E_TYPE", "data)", "_ = RawBytes(data)"},
		{"E_TYPE", "uint64\n", "_ = uint64\n"},
		{"E_FLOW", "y uint64", "var y uint64"},
		{"E_SYNTAX", "go void", "go void(1)"},
		{"E_SYNTAX", "defer", "defer void(1)"},
		{"E_SYNTAX", "goto", "goto done"},
		{"E_SYNTAX", "x\n", "x\n"},
		{"E_SYNTAX", "-x", "x = -x"},
		{"E_TYPE", "1.5", "x = 1.5"},
		{"E_SYNTAX", "&x", "_ = &x"},
		{"E_SYNTAX", "func()", "_ = func() {}"},
		{"E_SYNTAX", "fallthrough", "switch x {\ncase 1:\nfallthrough\ndefault:\n}"},
		{"E_NAME", "nope", "x = nope"},
		{"E_NAME", "nope", "nope(1)"},
		{"E_NAME", "nope = 1", "nope = 1"},
		{"E_NAME", "Nope()", "x = txn.Nope()"},
		{"E_NAME", "avm.Nope", "x = avm.Nope()"},
		{"E_NAME", "x := 1", "x := 1"},
		{"E_NAME", "x, y := ", "if on { x, y := two(); _ = y; _ = x }"},
		{"E_NAME", "helper := ", "helper := 1"},
		{"E_NAME", "price := ", "price := 1"},
		{"E_NAME", "bytes := ", "bytes := 1"},
		{"E_NAME", "x = 1, 2", "x, x = 1, 2"},
		{"E_NAME", "z = 1", "if on { z := 1; _ = z }\nz = 1"},
		{"E_TYPE", "1 {", "if 1 {}"},
		{"E_TYPE", "+ on", "x = x + on"},
		{"E_TYPE", "+ true", "z := x + true"},
		{"E_TYPE", "true)", "price.Set(true)"},
		{"E_TYPE", "x)", "name.Set(x)"},
		{"E_TYPE", "x, who", "seen.Set(x, who)"},
		{"E_TYPE", "Nope(", "price.Nope()"},
		{"E_TYPE", "< who", "on = who < who"},
		{"E_TYPE", "== data", "on = text == data"},
		{"E_TYPE", "< on", "on = on < on"},
		{"E_TYPE", "helper(1, 2)", "x = helper(1, 2)"},
		{"E_TYPE", "helper(1)\n", "helper(1)\n"},
		{"E_TYPE", "x = ", "x = void(1)"},
		{"E_TYPE", "x = two()", "x = two()"},
		{"E_TYPE", "two())", "x = helper(two())"},
		{"E_TYPE", "x = data", "x = data"},
		{"E_TYPE", "return 1", "return 1"},
		{"E_TYPE", "\"a\"", "switch x {\ncase \"a\":\ndefault:\n}"},
		{"E_TYPE", "9:", "switch x {\ncase top:\ncase 9:\ndefault:\n}"},
		{"E_TYPE", "\"\\xff\"", "Assert(on, \"\\xff\")"},
		{"E_TYPE", "x)", "Assert(x)"},
		{"E_TYPE", "x()", "x()"},
		{"E_TYPE", "price()", "price()"},
		{"E_TYPE", "GMust(", "x = GMust(\"k\")"},
		{"E_TYPE", "bool]", "on = GMust[bool](\"k\")"},
		{"E_TYPE", "uint64]", "x = Btoi[uint64](data)"},
		{"E_TYPE", "== c", "c, _ := GRaw(\"k\")\non = c == c"},
		{"E_TYPE", "c)", "c, _ := GRaw(\"k\")\nx = Btoi(c)"},
		{"E_TYPE", "sha512", "on = VerifyRSA512(sha512, data, data, data)"},
		{"E_TYPE", "sha384", "on = VerifyRSA4096(sha384, data, data, data)"},
		{"E_TYPE", "keccak256", "on = VerifyRSA4096(keccak256, data, data, data)"},
		{"E_TYPE", "text", "on = VerifyRSA4096(sha256, text, data, data)"},
		{"E_TYPE", "VerifyRSA4096", "on = VerifyRSA4096(sha256, data, data)"},
		{"E_NAME", "VerifyRSA3072", "on = VerifyRSA3072(sha256, data, data, data)"},
		{"E_TYPE", "x)", "data = Hash(sha256, x)"},
		{"E_TYPE", "on, x)", "x = MulDiv(x, on, x)"},
		{"E_TYPE", "text", "x = BitLen(text)"},
		{"E_TYPE", "+ true", "hi, lo := MulWide(1, 2)\nz := hi + true\n_ = lo"},
		{"E_TYPE", "x = ", "x = AddWide(x, x)"},
		{"E_TYPE", "md5", "data = Hash(md5, data)"},
		{"E_ABI", "\"f(uint64) void\"", "_ = Selector(\"f(uint64) void\")"},
		{"E_ABI", "\"f(uint64[0])void\"", "_ = Selector(\"f(uint64[0])void\")"},
		{"E_ABI", "\"f(uint64[03])void\"", "_ = Selector(\"f(uint64[03])void\")"},
		{"E_ABI", "\"f((account))void\"", "_ = Selector(\"f((account))void\")"},
		{"E_TYPE", "data)", "_ = Selector(data)"},
		{"E_ROUTE", "Run(1", "Run(1, on, who, data, text)"},
		{"E_FLOW", "x = 2", "return\nx = 2"},
		{"E_FLOW", "x = 2", "Trap()\nx = 2"},
		{"E_FLOW", "x = 2", "if on { return } else { avm.Reject() }\nx = 2"},
		{"E_FLOW", "x = 2", "switch x {\ncase 1:\nreturn\ndefault:\nTrap()\n}\nx = 2"},
		{"E_FLOW", "continue", "continue"},
		// Loops outside the counted and range forms.
		{"E_SYNTAX", "i <= 3", "for i := 0; i <= 3; i++ {}"},
		{"E_SYNTAX", "i-- {}", "for i := 0; i < 3; i-- {}"},
		{"E_SYNTAX", "for ", "for i := 0; x < 3; i++ {}"},
		{"E_NAME", "loop }", "for i := range 3 { break loop }"},
		{"E_TYPE", "\"ab\" {}", "for range \"ab\" {}"},
		{"E_TYPE", "for ", "for i, v := range 3 {}"},
		{"E_TYPE", "i = 1", "for i := range 3 { i = 1 }"},
		{"E_NAME", "i, y := 1, 2", "for i := range 3 { _ = i }\nfor i := range 3 { _ = i }\nfor i := 0; i < top; i++ {\ni, y := 1, 2\n}"},
		{"E_NAME", "i := 1", "for i := range 3 {\ni := 1\n}"},
		{"E_NAME", "x := range", "for x := range 3 {}"},
		{"E_NAME", "i\n", "for i := range 3 {}\nx = i\n"},
		{"E_FLOW", "break", "break"},
		{"E_FLOW", "continue", "switch x {\ncase 1:\ncontinue\ndefault:\n}"},
		{"E_FLOW", "x = 2", "for i := range 3 {\ncontinue\nx = 2\n}"},
		{"E_TYPE", "== x", "_ = Narrow[uint8](x) == x"},
		{"E_TYPE", "256", "_ = Narrow[uint8](x) == 256"},
		{"E_TYPE", "300", "z := Narrow[uint8](x)\nz = 300"},
		{"E_TYPE", "300", "z := Narrow[uint8](x)\n_, z = 1, 300"},
		{"E_TYPE", "z = x", "z := Narrow[uint8](x)\nz = x"},
		{"E_TYPE", "18446744073709551616", "_ = 18446744073709551616"},
		{"E_TYPE", "70000", "_ = 70000 < Narrow[uint16](x)"},
		{"E_TYPE", "== Legacy", "_ = Big(x) == Legacy(x)"},
		{"E_TYPE", "+ 1", "_ = Big(x) + 1"},
		{"E_TYPE", "& Big", "_ = Big(x) & Big(x)"},
		{"E_TYPE", "x)", "_ = BigSqrt(x)"},
		{"E_TYPE", "data)", "_ = Big(data)"},
		{"E_TYPE", "Big(x))", "_ = Legacy(Big(x))"},
		{"E_TYPE", "Big(x))", "_ = LegacySqrt(Big(x))"},
		{"E_TYPE", "biguint]", "_ = Narrow[biguint](x)"},
		{"E_TYPE", "Narrow(x)", "_ = Narrow(x)"},
		{"E_TYPE", "data)", "_ = Narrow[uint8](data)"},
		{"E_TYPE", "data)", "_ = Magnitude(data)"},
		{"E_TYPE", "Big(x))", "GPut(\"k\", Big(x))"},
		{"E_TYPE", "uint128]", "_ = GMust[uint128](\"k\")"},
		{"E_TYPE", "text)", "_, _ = BoxGet(text)"},
		{"E_TYPE", "BoxMap[", "m := BoxMap[uint64, uint64](\"m\")"},
		{"E_TYPE", "[2]uint64{1, 2, 3}", "_ = [2]uint64{1, 2, 3}"},
		{"E_TYPE", "256", "_ = []uint8{1, 256}"},
		{"E_TYPE", "x}", "_ = []uint8{x}"},
		{"E_TYPE", "uint64{1}", "_ = uint64{1}"},
		{"E_TYPE", "[]byte", "_ = []byte{1}"},
		{"E_ABI", "0]", "_ = [0]uint64{}"},
		{"E_ABI", "70000]", "_ = [70000]uint8{}"},
		{"E_ABI", "[5000]", "_ = [5000]uint8{}"},
		{"E_ABI", "[1025][2]", "_ = [1025][2]string{}"},
		{"E_ABI", "biguint{", "_ = [2]biguint{}"},
		{"E_NAME", "none{", "_ = [2]none{}"},
		{"E_TYPE", "== b", "a, b := []uint64{x}, []uint64{x}\n_ = a == b"},
		{"E_TYPE", "+ a", "a := [1]uint64{x}\n_ = a + a"},
		{"E_TYPE", "on]", "a := [1]uint64{x}\n_ = a[on]"},
		{"E_TYPE", "data[0]", "data[0] = 1"},
		{"E_TYPE", "Amount", "_ = x.Amount"},
		{"E_TYPE", "on\n", "a := [1]uint64{x}\na[0] = on\n"},
		{"E_TYPE", "helper(1)[", "helper(1)[0] = 1"},
		{"E_TYPE", "price[", "price[0] = 1"},
		{"E_NAME", "none[", "none[0] = 1"},
		{"E_TYPE", "row[0]", "for i, row := range [1][1]uint64{[1]uint64{x}} {\nrow[0] = i\n}"},
		{"E_SYNTAX", "_, _", "for _, _ := range [1]uint64{x} {}"},
		{"E_NAME", "i := range", "for i, i := range [1]uint64{x} {}"},
		{"E_TYPE", "a)", "a := [1]uint64{x}\nGPut(\"k\", a)"},
		{"E_TYPE", "a)", "a := [1]uint64{x}\nLog(a)"},
		{"E_TYPE", "Decode(", "_ = Decode(data)"},
		{"E_TYPE", "text)", "_ = Decode[uint64](text)"},
		{"E_ABI", "biguint]", "_ = Decode[biguint](data)"},
		{"E_TYPE", "Big(x))", "_ = Encode(Big(x))"},
	} {
		src := inBody(tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, "{\n"+tc.body))
	}
}

func TestBoxRules(t *testing.T) {
	const maps = head + "var m = BoxMap[address, uint64](\"m\")\nvar n = BoxMap[string, bytes](\"n\")\n"
	const reads = "func peek() { _ = m.Exists(Zero()) }\nfunc deep() { peek() }\n"
	readonly := "//tealgo:readonly\nfunc Run(who address, x uint64) {\n"
	clear := "\n//tealgo:clear\nfunc Clear() bool {\n"
	good := maps + reads + readonly + "_ = m.Must(who)\n_, _ = BoxLen(\"b\")\ndeep()\n}\n" + tail
	if _, err := Build("contract.go", []byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, at, src string }{
		{"E_READONLY", "m.Set", maps + readonly + "m.Set(who, x)\n}\n" + tail},
		{"E_READONLY", "m.Delete", maps + readonly + "_ = m.Delete(who)\n}\n" + tail},
		{"E_READONLY", "BoxPut", maps + readonly + "BoxPut(\"b\", \"c\")\n}\n" + tail},
		{"E_READONLY", "BoxSplice", maps + readonly + "BoxSplice(\"b\", 0, 0, \"c\")\n}\n" + tail},
		{"E_CLEAR", "m.Exists(txn.Sender)", maps + route + clear + "return m.Exists(txn.Sender)\n}"},
		{"E_CLEAR", "BoxDelete", maps + route + clear + "return BoxDelete(\"b\")\n}"},
		{"E_CLEAR", "deep()\nreturn", maps + reads + route + clear + "deep()\nreturn true\n}"},
		{"E_TYPE", "x, x)", maps + readonly + "m.Set(x, x)\n}\n" + tail},
		{"E_TYPE", "who)\n}", maps + readonly + "m.Set(who, who)\n}\n" + tail},
		{"E_TYPE", "m.Must()", maps + readonly + "_ = m.Must()\n}\n" + tail},
		{"E_TYPE", "Len(who", maps + readonly + "_ = m.Len(who)\n}\n" + tail},
		{"E_TYPE", "BoxMap[", head + "var a = BoxMap[uint64](\"a\")\n" + route + tail},
		{"E_ABI", "biguint]", head + "var a = BoxMap[uint64, biguint](\"a\")\n" + route + tail},
		{"E_ABI", "account,", head + "var a = BoxMap[account, uint64](\"a\")\n" + route + tail},
		{"E_SCHEMA", "\"a\")\nfunc", head + "var a = BoxMap[uint64, bool](\"a\")\nvar b = BoxMap[bool, bool](\"a\")\nfunc f() {}\n" + route + tail},
		{"E_SCHEMA", "\"a\")", head + "var a = BoxMap[[64]byte, bool](\"a\")\n" + route + tail},
		{"E_SCHEMA", "\"a\")", head + "var a = BoxMap[[31]string, bool](\"a\")\n" + route + tail},
	} {
		want(t, tc.id, tc.at, tc.src, 0)
	}
	if _, err := Build("contract.go", []byte(head+"var a = BoxMap[[63]byte, bool](\"a\")\nvar b = BoxMap[bool, bool](\"ab\")\nvar c = BoxMap[bool, bool](\"b\")\n"+route+tail)); err != nil {
		t.Fatal(err)
	}
}

func TestRecordLiterals(t *testing.T) {
	body := func(b string) string {
		return head + "type P struct { X uint64; Y bool }\n//tealgo:method\nfunc Run(p P) P {\n" + b + "\n}\n" + tail
	}
	if _, err := Build("contract.go", []byte(body("p.X = P{X: 1, Y: true}.X\nreturn p"))); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, at, body string }{
		{"E_TYPE", "Y: true, X", "return P{Y: true, X: 1}"},
		{"E_TYPE", "true, Y", "return P{X: true, Y: true}"},
		{"E_TYPE", "Z", "p.Z = 1\nreturn p"},
		{"E_TYPE", "p[0]", "p[0] = 1\nreturn p"},
		{"E_TYPE", "return p", "return p.X"},
		{"E_TYPE", "P.X", "P.X = 1\nreturn p"},
		{"E_TYPE", "P.X", "p.X = P.X\nreturn p"},
		{"E_NAME", "P := 1", "P := 1\nreturn p"},
	} {
		src := body(tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, "{\n"+tc.body))
	}
}

// Independent errors of one stage are listed together in source order.
// A name that hides Selector also hides it from cases.
func TestCaseUsesBindings(t *testing.T) {
	arm := "switch data {\ncase Selector(\"f()void\"):\ndefault:\n}"
	src := head + "const Selector uint64 = 1\n//tealgo:method\nfunc Run(data bytes) {\n" + arm + "\n}\n" + tail
	want(t, "E_TYPE", "Selector(", src, 0)
	src = head + "//tealgo:method\nfunc Run(data bytes) {\nSelector := 1\n_ = Selector\n" + arm + "\n}\n" + tail
	want(t, "E_TYPE", "Selector(", src, 0)
}

// A failed exit must not cause a second report about the end of the function.
func TestNoFollowOnReports(t *testing.T) {
	for _, body := range []string{"return true", "Trap(1)", "return missing"} {
		_, err := Build("x.go", []byte(head+"func u() uint64 { "+body+" }\n"+route+tail))
		var list front.Errors
		if !errors.As(err, &list) || len(list) != 1 || list[0].ID == "E_FLOW" {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestReportsFirstStage(t *testing.T) {
	_, err := Build("a.go", []byte(inBody("x = on\ny := nope\nx = y + on\nif 1 { x = data }\nz := gone\n_ = z")))
	var list front.Errors
	if !errors.As(err, &list) || len(list) != 2 || list[0].ID != "E_NAME" || list[1].ID != "E_NAME" || list[0].Offset >= list[1].Offset {
		t.Fatal(err)
	}
	_, err = Build("a.go", []byte(inBody("x = on\ny := x + on\nx = y + 1\nif 1 { x = data }")))
	if !errors.As(err, &list) || len(list) != 4 || !strings.HasPrefix(err.Error(), "a.go:13:1: E_TYPE: ") {
		t.Fatal(err)
	}
	if fmt.Sprint(list[3].ID) != "E_TYPE" {
		t.Fatal(list)
	}
}

// Two method signatures with equal selectors cannot be dispatched.
func TestRejectSelectorCollision(t *testing.T) {
	seen := map[[4]byte]int{}
	for i := 0; ; i++ {
		sum := sha512.Sum512_256(fmt.Appendf(nil, "f%d()void", i))
		key := [4]byte(sum[:4])
		if j, ok := seen[key]; ok {
			second := fmt.Sprintf("//tealgo:method call OptIn\nfunc F%d() {}\n", i)
			want(t, "E_ROUTE", second[:26], fmt.Sprintf("%s//tealgo:method\nfunc F%d() {}\n%s%s", head, j, second, tail), 0)
			return
		}
		seen[key] = i
	}
}
