package compiler

import (
	"strings"
	"testing"
)

// listing builds source and returns the approval code in one line.
func listing(t *testing.T, src string) string {
	t.Helper()
	return " " + strings.Join(strings.Fields(string(mustBuild(t, src).Files["approval.teal"])), " ") + " "
}

// The proof refused this program when a pass left blocks behind that another
// one had taken over: the check of x looked like a repetition.
func TestJoinedBlocks(t *testing.T) {
	code := listing(t, head+`func pass() uint64 {
	Log("a")
	return global.OpcodeBudget
}
//tealgo:method
func Meet() uint64 {
	x := pass()
	if global.OpcodeBudget > 9 {
		w := global.OpcodeBudget
		Assert(w < 100, "w")
		Assert(x < 100, "x")
		Log(Itob(w))
	}
	Log(Itob(x))
	return x
}
`+tail)
	if n := strings.Count(code, " < assert "); n != 2 {
		t.Fatal(n, "assertions in", code)
	}
}

// A jump takes the opposite form instead of a negation.
func TestNegatedJumps(t *testing.T) {
	for _, body := range []string{
		"for i := range 9 {\nif !on { break }\nLog(Itob(i))\n}",
		"for i := range 9 {\nif x == 0 { continue }\nLog(Itob(i))\n}\nif !on { Log(data) }",
	} {
		if code := listing(t, inBody(body)); strings.Contains(code, " ! bz ") || strings.Contains(code, " ! bnz ") {
			t.Errorf("%s: %s", body, code)
		}
	}
}

// An operation that asks whether a word is zero needs no comparison with zero
// and no pair of negations in front of it.
func TestNegations(t *testing.T) {
	for _, body := range []string{
		"if !(!on) { Log(data) }",
		"y := x != 0\nif y { Log(data) }\nif y { Log(StringBytes(text)) }",
		"y := !on\nif !y { Log(data) }\nif !y { Log(StringBytes(text)) }",
		"y := x == 0\nif !y && on { Log(data) }",
		"y := x != 0\nAssert(y && on)",
		"if !(x == 0) { Log(data) }",
		"if x != 0 && !(!on) { Log(data) }",
		"if !(x != 0 || x > 5) { Log(data) }",
	} {
		code := listing(t, inBody(body))
		code = code[strings.LastIndex(code, " extract 2 0 "):] // behind the parameters
		if strings.Contains(code, " ! ") || strings.Contains(code, " == ") || strings.Contains(code, " != ") {
			t.Errorf("%s: %s", body, code)
		}
	}
}

// An encoding without a prefix begins with its first part.
func TestNoEmptyPrefix(t *testing.T) {
	src := head + "type pair struct {\n\ta uint64\n\tb uint64\n}\n\nvar last = BoxMap[uint64, pair](\"l\")\n\n//tealgo:method\nfunc Run(a uint64, b uint64) { last.Set(a, pair{a: a, b: b}) }\n" + tail
	if code := listing(t, src); strings.Count(code, " concat ") != 2 || strings.Contains(code, " 0x ") {
		t.Fatal(code)
	}
}

// A number with a fallback needs no jump, because an absent key reads as zero.
func TestFallbackWithoutJump(t *testing.T) {
	code := listing(t, inBody("Log(Itob(price.GetOr(x)))"))
	code = code[strings.Index(code, " app_global_get_ex "):]
	if !strings.Contains(code, " select ") || strings.Contains(code, " bz ") || strings.Contains(code, " bnz ") {
		t.Fatal(code)
	}
}

// The type of a group transaction is a small number.
func TestTransactionKind(t *testing.T) {
	for kind, n := range map[string]string{"pay": "1", "keyreg": "2", "acfg": "3", "axfer": "4", "afrz": "5", "appl": "6"} {
		code := string(mustPlain(t, head+"//tealgo:method\nfunc Run(x "+kind+") {}\n"+tail).Files["approval.teal"])
		if !strings.Contains(code, "gtxns TypeEnum\n") || !strings.Contains(code, "int "+n+"\n") || strings.Contains(code, kind) {
			t.Fatal(kind, code)
		}
	}
}
