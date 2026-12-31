package compiler

import (
	"fmt"
	"strings"
	"testing"
)

// inCall places statements in a method with transaction and reference inputs.
func inCall(body string) string {
	return head + "const five uint64 = 5\nfunc helper(n uint64) uint64 { return n }\n" +
		"//tealgo:method\nfunc Run(payment pay, any txn, who account, what application, coin asset, x uint64, on bool, to address, data bytes) {\n" + body + "\n}\n" + tail
}

func TestAcceptedContext(t *testing.T) {
	for _, body := range []string{
		"", "_ = Group(99)", "h := Group(0)\nx = h.Fee", "x, y := payment.Amount, Group(1).Fee\n_ = x + y", "x = (payment).Amount + (Group((x))).Fee",
		"data = any.ApplicationArgs[x]", "on = Group(x).Nonparticipation", "to = avm.Group(x).Receiver", "to = Account((who))",
		"n, ok := Holding(to, x, AssetBalance)\non = ok && n > 0", "ScratchPut(five, x)\nx = ScratchGet[uint64](0x05)", "on = VerifyECDSA(Secp256k1, data, data, data, data, data)",
		"x = global.MinBalance + global.Round + Block(x, BlkTimestamp)",
		// A field token is no variable, whatever the names in scope.
		"Fee := payment.Fee\nx = Fee + any.Fee",
		// The kind of a raw cell is only known at run time.
		"c, _ := AssetParamRaw(x, AssetName)\nx = CellUint(c)", "ScratchPut(1, \"\")\nx = ScratchGet[uint64](1)",
	} {
		if _, err := Build("ok.go", []byte(inCall(body))); err != nil {
			t.Errorf("%v\n%s", err, body)
		}
	}
	// Reads and scratch are allowed under readonly and in clear.
	reads := "ScratchPut(1, Balance(Group(0).Sender))\n_, _ = AppParam(1, AppCreator)\n_, _ = OtherGlobal[bytes](1, \"k\")\n_ = OptedIn(Zero(), 1)\n_, _ = GroupScratchRaw(0, 1), CreatedID(0)\n_ = VerifyEd25519(\"\", ZeroBytes(64), ZeroBytes(32))\n"
	for _, src := range []string{
		"//tealgo:readonly\nfunc F(a appl, b account) {\n" + reads + "}\n//tealgo:clear\nfunc Clear() bool {\n" + reads + "return true }",
		"func reads() {\n" + reads + "}\n//tealgo:readonly\nfunc F() { reads() }\n//tealgo:clear\nfunc Clear() bool {\nreads()\nreturn true }",
	} {
		mustBuild(t, head+src)
	}
}

func TestRejectContext(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_TYPE", "Nope", "x = payment.Nope"},
		{"E_TYPE", "fee", "x = payment.fee"},
		{"E_TYPE", "Accounts", "to = payment.Accounts"},
		{"E_TYPE", "Amount", "x = payment.Amount[0]"},
		{"E_TYPE", "on]", "to = payment.Accounts[on]"},
		{"E_TYPE", "on)", "_ = Group(on)"},
		{"E_TYPE", "x = payment.Sender", "x = payment.Sender"},
		{"E_TYPE", "+ any.Nonparticipation", "x = x + any.Nonparticipation"},
		{"E_TYPE", "== x", "on = payment.Type == x"},
		{"E_TYPE", "payment\n", "_ = payment\n"},
		{"E_TYPE", "payment\n", "h := payment\n_ = h\n"},
		{"E_TYPE", "who\n", "to = who\n"},
		{"E_TYPE", "what)", "x = helper(what)"},
		{"E_TYPE", "coin +", "x = coin + 1"},
		{"E_TYPE", "payment = Group(0)", "payment = Group(0)"},
		{"E_TYPE", "h = Group(1)", "h := Group(0)\nh = Group(1)"},
		{"E_TYPE", "h, y := ", "h := Group(0)\nh, y := Group(1), x\n_ = y"},
		{"E_TYPE", "who = to", "who = to"},
		{"E_TYPE", "payment.Amount = 1", "payment.Amount = 1"},
		{"E_TYPE", "any.Accounts[0] = to", "any.Accounts[0] = to"},
		{"E_TYPE", "== Group", "on = Group(0) == Group(0)"},
		{"E_TYPE", "to)", "to = Account(to)"},
		{"E_TYPE", "coin)", "x = ApplicationID(coin)"},
		{"E_TYPE", "what)", "x = AssetID(what)"},
		{"E_TYPE", "Account(who, x)", "to = Account(who, x)"},
		{"E_NAME", "Amount()", "x = txn.Amount()"},
		{"E_SYNTAX", "Global[uint64]", "x = Global[uint64](\"k\")"},
		{"E_TYPE", "AssetTotal", "x = Block(x, AssetTotal)"},
		{"E_TYPE", "AssetBalance", "_, _ = AssetParam(x, AssetBalance)"},
		{"E_TYPE", "x = Holding", "x = Holding(to, x, AssetBalance)"},
		{"E_TYPE", "x, x, AssetBalance", "_, _ = Holding(x, x, AssetBalance)"},
		{"E_TYPE", "Holding(to", "_, _ = Holding(to, AssetBalance)"},
		{"E_TYPE", "who, coin", "_, _ = Holding(who, coin, AssetBalance)"},
		{"E_TYPE", "+ c", "c, _ := AppParamRaw(x, AppVersion)\nx = x + c"},
		{"E_NAME", "VoterParamRaw", "_, _ = VoterParamRaw(to, VoterBalance)"},
		{"E_TYPE", "x)", "x = Balance(x)"},
		{"E_TYPE", "x, to", "on = OptedIn(x, to)"},
		{"E_TYPE", "OtherGlobal(", "_, _ = OtherGlobal(x, data)"},
		{"E_TYPE", "bool]", "_, _ = OtherGlobal[bool](x, data)"},
		{"E_TYPE", "to, x", "_, _ = OtherLocal[uint64](to, x, data)"},
		{"E_TYPE", "uint64]", "_, _ = OtherGlobalRaw[uint64](x, data)"},
		{"E_TYPE", "256", "ScratchPut(256, x)"},
		{"E_TYPE", "x, 1", "ScratchPut(x, 1)"},
		{"E_TYPE", "\"0\"", "ScratchPut(\"0\", x)"},
		{"E_TYPE", "on)", "ScratchPut(0, on)"},
		{"E_TYPE", "to)", "ScratchPut(0, to)"},
		{"E_TYPE", "address]", "to = ScratchGet[address](0)"},
		{"E_TYPE", "ScratchGet(", "x = ScratchGet(0)"},
		{"E_TYPE", "x)", "x = GroupScratch[uint64](0, x)"},
		{"E_TYPE", "Secp256k2", "on = VerifyECDSA(Secp256k2, data, data, data, data, data)"},
		{"E_TYPE", "VerifyECDSA", "on = VerifyECDSA(Secp256k1, data, data, data, data)"},
		{"E_TYPE", "to)", "on = VerifyEd25519(data, data, to)"},
		{"E_ABI", "pay]", "x = GMust[pay](\"k\")"},
	} {
		src := inCall(tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, "{\n"+tc.body))
	}
	many := strings.TrimSuffix(strings.Repeat("t%d pay, ", 16), ", ")
	var n []any
	for i := range 16 {
		n = append(n, i)
	}
	for _, tc := range []struct{ id, at, src string }{
		{"E_ABI", "pay {", "func f(p pay) pay { return p }"},
		{"E_ABI", "asset)", "func f(p asset) {}"},
		{"E_ABI", "account {", "//tealgo:method\nfunc F() account { return Zero() }"},
		{"E_ABI", "txn,", "//tealgo:method\nfunc F() (txn, uint64) { Trap() }"},
		{"E_ABI", "pay)", "//tealgo:bare call OptIn\nfunc F(p pay) {}"},
		{"E_ABI", "(t0 pay", "//tealgo:method\nfunc F(" + fmt.Sprintf(many, n...) + ") {}"},
	} {
		want(t, tc.id, tc.at, head+tc.src+"\n"+route+tail, 0)
	}
}

// Every slot that the source names stays free of compiler values, even where a
// caller, a callee and an entry all need slots of their own.
func TestNamedSlots(t *testing.T) {
	src := "func f(a uint64) uint64 {\nb := a + 1\nScratchPut(1, b)\nreturn b * a + b\n}\n" +
		"//tealgo:method\nfunc Run(x uint64, y uint64, z uint64) {\nScratchPut(0, x)\nScratchPut(3, y)\nw := f(x) + f(y) * f(z)\nScratchPut(3, w + x)\n_ = ScratchRaw(5)\n}"
	count := map[string]int{}
	for _, line := range strings.Split(string(mustPlain(t, head+src+tail).Files["approval.teal"]), "\n") {
		count[line]++
	}
	for line, n := range map[string]int{"store 0": 1, "store 1": 1, "store 3": 2, "store 5": 0, "load 5": 1, "load 0": 0, "load 1": 0, "load 3": 0} {
		if count[line] != n {
			t.Errorf("%q appears %d times, want %d", line, count[line], n)
		}
	}
	if count["store 2"] == 0 || count["store 4"] == 0 {
		t.Error("free slots between the named ones are not used")
	}
	var all strings.Builder
	for i := range 254 {
		fmt.Fprintf(&all, "ScratchPut(%d, 1)\n", i)
	}
	mustBuild(t, "//tealgo:app\npackage p\n//tealgo:method\nfunc Run(a uint64, b uint64) {\n"+all.String()+"}"+tail)
	want(t, "E_STACK", "", head+"//tealgo:method\nfunc Run(a uint64, b uint64, c uint64) {\n"+all.String()+"}"+tail, 0)
}
