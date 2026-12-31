package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"filippo.io/edwards25519"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/front"
	"github.com/AlgoNode/tealgo/internal/account"
)

const sigHead = "//tealgo:lsig\npackage p\n"
const allowed = " allow=rekey,close,asset-close,fee,group"

// signs places statements in a signature program that allows every risk.
func signs(body string) string {
	return sigHead + "//tealgo:sign any" + allowed + "\nfunc Approve(x uint64, data bytes, who address) bool {\n" + body + "\n}\n"
}

func TestSignatureOutput(t *testing.T) {
	src := sigHead + "const most = Template[uint64](\"MOST\")\n//tealgo:sign pay allow=close\n" +
		"func Approve(secret bytes, n uint16, list []bool, text string) bool {\n\treturn txn.RekeyTo == Zero() && txn.Fee <= most\n}\n"
	a, err := BuildWith("a.go", []byte(src), Options{Templates: map[string]string{"MOST": "7"}})
	if err != nil {
		t.Fatal(err)
	}
	m := parsed(t, a)
	for key, want := range map[string]string{
		"kind": `"signature"`, "language": `"0.9"`, "signs": `"pay"`, "allow": `["close"]`, "allowance": "1000", "transactions": "1",
		"bytes":     fmt.Sprintf(`{"program":%d}`, len(a.Files["program.bin"])),
		"templates": `[{"name":"MOST","type":"uint64","value":"7"}]`,
		"arguments": `[{"encoding":"raw","name":"secret","type":"bytes"},{"encoding":"uint16","name":"n","type":"uint16"},` +
			`{"encoding":"bool[]","name":"list","type":"[]bool"},{"encoding":"raw","name":"text","type":"string"}]`,
	} {
		if got, err := json.Marshal(m[key]); err != nil || string(got) != want {
			t.Errorf("%s is %s, want %s", key, got, want)
		}
	}
	if len(a.Files) != 4 || a.Files["approval.bin"] != nil || m["schema"] != nil || m["routes"] != nil {
		t.Errorf("wrong files or keys: %v", m)
	}
	// The zero address is a well-known text form.
	if got := text([32]byte{}); got != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ" {
		t.Error(got)
	}
}

// Every account address must be off the curve, with the same salt each time.
func TestSignatureSalt(t *testing.T) {
	salts := 0
	for i := range 60 {
		src := signs(fmt.Sprintf("return x == %d", i))
		a := mustBuild(t, src)
		address := account.Of(a.Files["program.bin"])
		if _, err := new(edwards25519.Point).SetBytes(address[:]); err == nil {
			t.Fatal("the account address is a point of the curve")
		}
		listing := string(a.Files["program.teal"])
		salts += strings.Count(listing, "intcblock")
		if string(mustBuild(t, src).Files["program.bin"]) != string(a.Files["program.bin"]) {
			t.Fatal("unstable build")
		}
	}
	if salts < 15 || salts > 45 {
		t.Errorf("%d of 60 programs have a salt, want about half", salts)
	}
}

func TestReadsAll(t *testing.T) {
	for _, tc := range []struct {
		good bool
		n    int
		code string
	}{
		{true, 5, "arg_0; store 0; callsub f; arg_1; arg_2; arg_3; arg 4; pop; bz a; a:; pushint 1; return; f:; retsub"},
		{true, 2, "arg_0; a:; pushint 1; bnz a; arg_1; return"},                 // a loop while the first is decoded
		{true, 2, "arg_0; bz a; arg_1; return; a:; err"},                        // a failure needs no reads
		{true, 2, "arg_0; bz a; arg_1; b c; a:; arg_1; c:; return"},             // both ways read
		{true, 2, "arg_0; callsub f; arg_1; return; f:; bz a; err; a:; retsub"}, // a routine can fail
		{true, 0, "pushint 1; return"},
		{false, 2, "arg_0; return"},
		{false, 2, "arg_0; bz a; arg_1; a:; return"},
		{false, 2, "arg_0; switch a; arg_1; a:; return"},
		{false, 2, "arg_0; match a; arg_1; a:; return"},
		{false, 2, "arg_1; arg_1; return"},
		{false, 2, "arg_0; a:; pushint 1; bnz c; arg_1; b a; c:; return"}, // the loop can have no round
		{false, 2, "arg_0; callsub f; arg_1; return; f:; pushint 1; return"},
		{false, 2, "arg_0; callsub f; return; f:; arg_1; retsub"},
		{false, 2, "arg_0; pushint 1"}, // the end of the code approves too
		{false, 1, "arg_0; bz lost; return"},
		{false, 255, "arg_0; return"},
	} {
		var code []avm.Ins
		for _, line := range strings.Split(tc.code, "; ") {
			if label, ok := strings.CutSuffix(line, ":"); ok {
				code = append(code, avm.Ins{Label: label})
				continue
			}
			f := strings.Fields(line)
			code = append(code, avm.Ins{Op: f[0], Imm: f[1:]})
		}
		if err := readsAll(code, tc.n); (err == nil) != tc.good {
			t.Errorf("%s: %v", tc.code, err)
		}
	}
}

// An argument whose decoder has a loop or a call can stand before others. The
// optimizer moves such a decoder into the program, and both levels accept the
// same sources. The arguments of every program are read in the source order.
func TestSignatureDecodersWithLoops(t *testing.T) {
	kinds := []string{"[]string", "[]bytes", "[2]string", "[][]uint64", "[]flags", "note", "[]bool", "bool", "[]note", "bytes"}
	list := func(names string, types ...string) string {
		var out []string
		for i, t := range types {
			out = append(out, string(names[i])+" "+t)
		}
		return strings.Join(out, ", ")
	}
	var params []string
	for _, a := range kinds {
		for _, b := range kinds {
			params = append(params, list("vw", a, b))
		}
	}
	params = append(params, list("vwxyz", "[]string", "[]string", "note", "[]flags", "bool"))
	for _, p := range params {
		src := sigHead + "type flags struct {\n\tA uint64\n\tB bool\n}\n\ntype note struct {\n\tA string\n\tB []flags\n}\n\n" +
			"//tealgo:sign any" + allowed + "\nfunc Approve(" + p + ") bool {\n\treturn txn.Fee == 0\n}\n"
		for _, options := range []Options{{Plain: true}, {}, {AVM: 13, Plain: true}, {AVM: 13}} {
			a, err := BuildWith("contract.go", []byte(src), options)
			if err != nil {
				t.Errorf("(%s) %+v: %v", p, options, err)
				continue
			}
			// The reads are there and in order.
			next := 0
			for _, line := range strings.Split(string(a.Files["program.teal"]), "\n") {
				if line == fmt.Sprintf("arg_%d", next) || line == fmt.Sprintf("arg %d", next) {
					next++
				}
			}
			if next != strings.Count(p, ",")+1 {
				t.Errorf("(%s) %+v: %d reads", p, options, next)
			}
		}
	}
}

// Every field that the language can name follows the pinned table.
func TestSignatureFields(t *testing.T) {
	refused := 0
	for _, op := range []string{"txn", "txnas", "gtxns", "gtxnsas", "global", "block"} {
		for field := range avm.Ops[op].Types {
			read := map[string]string{"txn": "txn.%s", "txnas": "txn.%s[0]", "gtxns": "Group(0).%s", "gtxnsas": "Group(0).%s[0]",
				"global": "global.%s", "block": "Block(1, %s)"}[op]
			read = fmt.Sprintf(read, field)
			if form := front.FieldForm("global", field); op == "global" && form != "" {
				read = form
			}
			src := signs("_ = " + read + "\nreturn true")
			if avm.Ops[op].Allows(avm.SignatureMode, []string{field}) {
				mustBuild(t, src)
				continue
			}
			refused++
			want(t, "E_TARGET", read, src, 0)
		}
	}
	// Four effects of txn and gtxns, both forms of Logs and seven globals.
	if refused != 17 {
		t.Errorf("%d fields refused", refused)
	}
}

func TestSignatureMode(t *testing.T) {
	for _, bad := range []string{
		"GPut(\"k\", 1)", "GDelete(\"k\")", "LPut(who, \"k\", 1)", "LDelete(who, \"k\")", "Log(data)",
		"GRaw(\"k\")", "GMust[uint64](\"k\")", "LGetOr[uint64](who, \"k\", 1)", "OtherGlobalRaw(1, \"k\")", "OtherLocalRaw(1, who, \"k\")",
		"Balance(who)", "MinBalance(who)", "OnlineStake()", "OptedIn(who, 1)", "CreatedID(0)", "app.Creator", "app.Address", "app.ID",
		"app.CallerID", "global.Round", "global.LatestTimestamp", "Holding(who, 1, AssetBalance)", "AssetParam(1, AssetTotal)",
		"AppParam(1, AppAddress)", "AccountParam(who, AcctBalance)", "VoterParam(who, VoterBalance)", "GroupScratchRaw(0, 1)",
		"InnerBegin(pay)", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 1, Fee: 0})", "InnerField(0, Fee)",
		"BoxExtract(\"b\", 0, 1)", "BoxDelete(\"b\")",
	} {
		line := "a := " + bad
		switch bad {
		case "GRaw(\"k\")", "OtherGlobalRaw(1, \"k\")", "OtherLocalRaw(1, who, \"k\")", "Holding(who, 1, AssetBalance)", "AssetParam(1, AssetTotal)",
			"AppParam(1, AppAddress)", "AccountParam(who, AcctBalance)", "VoterParam(who, VoterBalance)":
			line = "a, _ := " + bad
		}
		if strings.Contains(bad, "Put") || strings.Contains(bad, "Delete(\"k") || strings.Contains(bad, "LDelete") || bad == "InnerBegin(pay)" || strings.HasPrefix(bad, "itxn") || strings.HasPrefix(bad, "Log") {
			line = bad
		}
		want(t, "E_TARGET", bad, signs(line+"\nreturn true"), 0)
		// The same in helpers, called and not called.
		helper := "func helper(who address, data bytes) {\n" + line + "\n}\n"
		want(t, "E_TARGET", bad, signs("helper(who, data)\nreturn true")+helper, 0)
		want(t, "E_TARGET", bad, signs("return true")+helper, 0)
	}
	want(t, "E_TARGET", "Global[", sigHead+"var n = Global[uint64](\"n\")\n"+strings.TrimPrefix(signs("return true"), sigHead), 0)
	for _, good := range []string{
		"return VerifyEd25519(data, data, data)", "ScratchPut(1, x)\nreturn ScratchGet[uint64](1) == global.OpcodeBudget", "return global.MinTxnFee < Block(1, BlkTimestamp)",
		"return txn.Sender == txn.Sender && txn.ApplicationArgs[0] == txn.ApplicationArgs[x]", "return txn.Fee == 1 && txn.Accounts[x] == who",
		"return !(x == 1) || Selector(\"a()void\") == data",
	} {
		mustBuild(t, signs(good))
	}
}

// Each risky field must be used on every path that can accept.
func TestSignatureDecisions(t *testing.T) {
	program := func(mark, body string) string {
		return sigHead + "//tealgo:sign " + mark + "\nfunc Approve(x uint64) bool {\n" + body + "\n}\n" +
			"func never() { Reject() }\nfunc clean() { Assert(txn.RekeyTo == Zero()) }\nfunc loose() {\n\tif txn.Fee > 9 {\n\t\tclean()\n\t}\n}\n" +
			"func cheap() bool { return txn.Fee < 9 }\nfunc first() uint64 { return Group(0).Amount }\n"
	}
	const rekey, fee = "txn.RekeyTo == Zero()", "txn.Fee < 9"
	for _, tc := range []struct{ mark, body, at string }{
		{"appl", "return " + rekey + " && " + fee, ""},
		{"appl", "return x > 1 && (" + rekey + " && " + fee + ") && x < 7", ""},
		{"appl", "Assert(" + rekey + ")\nif x == 1 {\n\treturn false\n}\nreturn " + fee, ""},
		{"appl", "Assert(" + rekey + ")\nif x == 1 {\n\tnever()\n\tTrap()\n}\nif x == 2 {\n\tReject()\n}\nreturn " + fee, ""},
		{"appl", "clean()\nreturn cheap()", ""},
		{"appl", "clean()\nswitch x {\ncase 1:\n\tAssert(cheap())\ndefault:\n\tAssert(" + fee + ")\n}\nreturn true", ""},
		{"appl", "if " + rekey + " && " + fee + " {\n\treturn true\n}\nreturn false", ""},
		{"appl", "return false", ""},
		{"appl allow=rekey,fee", "return true", ""},
		{"pay", "return " + rekey + " && " + fee + " && txn.CloseRemainderTo == Zero()", ""},
		{"axfer", "return " + rekey + " && " + fee + " && txn.AssetCloseTo == Zero()", ""},
		{"any", "return " + rekey + " && " + fee + " && txn.AssetCloseTo == Zero() && txn.CloseRemainderTo == Zero()", ""},
		{"appl allow=rekey,fee", "return first() > 1 && txn.GroupIndex == 1", ""},
		{"appl allow=rekey,fee", "return first() > txn.GroupIndex", "return first"},
		{"appl allow=rekey,fee,group", "return first() > 1", ""},
		{"appl", "Assert(Group(txn.GroupIndex).RekeyTo == Zero())\nreturn " + fee, ""},
		{"appl", "for i := range 3 {\n\tAssert(i < 9 && " + rekey + ")\n}\nreturn " + fee, ""},
		{"appl allow=fee", "if txn.Fee < x {\n\tif txn.Fee >= x {\n\t\treturn true\n\t}\n}\nreturn " + rekey, ""},
		{"appl allow=fee", "switch txn.Fee {\ncase 5:\n\tAssert(x == 1)\ndefault:\n\tif txn.Fee == 5 {\n\t\treturn true\n\t}\n}\nreturn " + rekey, ""},

		{"appl", "return true", "return true"},
		{"appl allow=fee", "for i := range x {\n\tif txn.Fee < 9 {\n\t\tx = 1\n\t}\n\tif i == 200 && txn.Fee >= 9 {\n\t\treturn true\n\t}\n}\nreturn " + rekey, "return true"},
		{"appl allow=fee", "for i := range x {\n\tif txn.Fee < 9 {\n\t\tx = 1\n\t}\n\tif i == 200 && txn.Fee < 9 {\n\t\treturn true\n\t}\n}\nreturn " + rekey, "return true"},
		{"appl allow=fee", "if txn.Fee < global.OpcodeBudget {\n\tif txn.Fee >= global.OpcodeBudget {\n\t\treturn true\n\t}\n}\nreturn " + rekey, "return true"}, // it changes
		{"appl allow=fee", "return true", "return true"},
		{"appl allow=rekey", "return true", "return true"},
		{"appl", "return " + rekey + " || " + fee, "return"},
		{"appl", "if x == 1 {\n\treturn " + fee + "\n}\nreturn " + rekey + " && " + fee, "return txn.Fee"},
		{"appl", "_ = txn.RekeyTo\nreturn " + fee, "return"},
		{"appl", "loose()\nreturn x == 1", "return x"},
		{"appl", "return " + rekey + " && (" + fee + " || x == 1)", "return"},
		{"appl", "for i := range x {\n\tAssert(i < 9 && " + rekey + ")\n}\nreturn " + fee, "return txn.Fee"},
		{"pay", "return " + rekey + " && " + fee, "return"},
		{"axfer", "return " + rekey + " && " + fee, "return"},
		{"any", "return " + rekey + " && " + fee + " && txn.AssetCloseTo == Zero()", "return"},
		{"any", "return " + rekey + " && " + fee + " && txn.CloseRemainderTo == Zero()", "return"},
		{"appl allow=rekey,fee", "return first() > 1", "return first"},
		{"appl allow=rekey,fee", "return first() > global.GroupSize", "return first"},
	} {
		src := program(tc.mark, tc.body)
		if tc.at == "" {
			mustBuild(t, src)
			continue
		}
		want(t, "E_FLOW", tc.at, src, strings.Index(src, "bool {\n"))
	}
	_, err := Build("p.go", []byte(program("pay", "return "+fee)))
	if err == nil || !strings.Contains(err.Error(), "txn.RekeyTo, txn.CloseRemainderTo;") || !strings.Contains(err.Error(), "allow=rekey,close") {
		t.Error(err)
	}
}

// An approval must depend on the field. A value that nothing asks about, or a
// question with one answer, is not a check. The others are checks in every form.
func TestSignatureInfluence(t *testing.T) {
	const helpers = `
func fee() uint64 { return txn.Fee }
func ignore(n uint64) uint64 { return 5 }
func same(a uint64, b uint64) bool { return a == b }
func below(n uint64, most uint64) bool { return n < most }
func must(on bool) { Assert(on) }
func fail() { Reject() }
func both(n uint64) (uint64, bool) { return n, n < 9 }
func small(n uint64) bool {
	if n > 9 {
		return false
	}
	return true
}
func deep(n uint64) uint64 { return ignore(n) + fee() }
func sum(n uint64) uint64 {
	total := 0
	for i := range n {
		total = total + i
	}
	return total
}
`
	program := func(body string) string {
		return "//tealgo:lsig\npackage p\n//tealgo:sign appl allow=rekey\nfunc Approve(x uint64, data bytes) bool {\n" + body + "\n}\n" + helpers
	}
	many := ""
	for i := range 12 {
		many += fmt.Sprintf("a%d := 0\nif x > %d {\n\ta%d = 1\n}\n", i, i, i)
	}
	used := "0"
	for i := range 12 {
		used += fmt.Sprintf(" + a%d", i)
	}
	for _, body := range []string{
		"return fee() < 9", "f := fee()\nreturn f < 9", "f := txn.Fee\ng := f\nreturn g < 9", "return below(fee(), 9)", "must(fee() < 9)\nreturn true",
		"must(below(txn.Fee, 9))\nreturn true", "n, ok := both(txn.Fee)\n_ = n\nreturn ok", "n, ok := both(txn.Fee)\n_ = ok\nreturn n == 1", "return small(fee())",
		"return !small(txn.Fee) && x == 1", "ok := x == 1 && txn.Fee < 9\nreturn ok", "ok := txn.Fee < 9 && x == 1\nAssert(ok)\nreturn true",
		"ok := false\nif txn.Fee < 9 {\n\tok = true\n}\nreturn ok", "ok := true\nif txn.Fee > 9 {\n\tok = false\n}\nAssert(ok)\nreturn true",
		"switch txn.Fee {\ncase 1000:\n\treturn x == 1\ndefault:\n\treturn false\n}", "switch fee() {\ncase 1:\n\tfail()\ncase 2:\n\tReject()\ndefault:\n\tx = 1\n}\nreturn true",
		"if txn.Fee > 9 {\n\tfail()\n}\nreturn true", "return txn.Fee == 1 || txn.Fee == 2", "return txn.Fee == 1 || x == 3 && txn.Fee == 2",
		"for i := range 3 {\n\tif txn.Fee > i * 1000 {\n\t\treturn false\n\t}\n}\nreturn true", "f := txn.Fee\nfor i := range 100 {\n\tf = f + i\n}\nreturn f < 9",
		"f := txn.Fee\nfor f > 9 {\n\tf = f / 2\n\tif x == 1 {\n\t\treturn false\n\t}\n}\nreturn f == 1", "return deep(1) < 9",
		"ScratchPut(1, txn.Fee)\nreturn ScratchGet[uint64](1) < 9", "f := 0\nif x == 1 {\n\tf = txn.Fee\n} else {\n\tf = txn.Fee + 1\n}\nreturn f < 9",
		"limit := 9\nif x == 1 {\n\tlimit = 20\n}\nreturn txn.Fee <= limit", "limit := sum(200)\nreturn txn.Fee <= limit",
		many + "ok := x == 1 && fee() < 9\nreturn ok && x == " + used, "Assert(!(fee() >= 9))\nreturn true",
		"if x == 1 {\n\treturn false\n}\nif x == 2 {\n\tAssert(txn.Fee == 0)\n\treturn true\n}\nreturn small(txn.Fee)", "for {\n\tif txn.Fee < 9 {\n\t\treturn true\n\t}\n}",
		"for x > 0 {\n\tx = x - 1\n}\nreturn txn.Fee < 9", "return Extract(Itob(txn.Fee), 0, 7) == ZeroBytes(7)", "return txn.Fee % 1000 == 0", "return txn.Fee & 1 == 0",
		"return Group(txn.GroupIndex).Fee < 9 && txn.GroupIndex == 1",
	} {
		if _, err := Build("contract.go", []byte(program(body))); err != nil {
			t.Errorf("%v\n%s", err, body)
		}
	}
	for _, body := range []string{
		"f := txn.Fee\n_ = f\nreturn true", "f := txn.Fee\nf = 5\nreturn f < 9", "f := fee()\n_ = f\nreturn x == 1", "return txn.Fee == txn.Fee", "f := txn.Fee\nreturn same(f, fee())",
		"return ignore(txn.Fee) == 5", "return ignore(fee()) == x", "_ = txn.Fee + 1\nreturn true", "_ = 1000 - txn.Fee\nreturn true", "a := txn.Fee * 2\nb := a + 1\n_ = b\nreturn true",
		"if txn.Fee > 9 {\n\tx = 1\n} else {\n\tx = 1\n}\nreturn x == 1", "if txn.Fee > 9 {\n\tx = 1\n} else {\n\tx = 2\n}\nreturn true", "if txn.Fee > 9 {\n\tx = 3\n}\nreturn true",
		"if txn.Fee > 9 {\n\tAssert(x == 1)\n} else {\n\tAssert(x == 1)\n}\nreturn true", "if txn.Fee > 9 {\n\tAssert(x == 1)\n}\nreturn true",
		"if txn.Fee > 9 {\n\treturn x == 1\n}\nreturn x == 1", "switch txn.Fee {\ncase 1:\n\tx = 1\ndefault:\n\tx = 1\n}\nreturn true", "switch txn.Fee {\ncase 1:\n\treturn true\ndefault:\n\treturn x == 1\n}",
		"return txn.Fee >= 0", "return !(txn.Fee < 0)", "return txn.Fee <= 18446744073709551615", "return txn.Fee * 0 == 0", "return txn.Fee - txn.Fee == 0", "return txn.Fee ^ txn.Fee == x", "return txn.Fee % 1 == 0",
		"return txn.Fee & 0 == 0", "return Len(Itob(txn.Fee)) == 8", "return Extract(Itob(txn.Fee), 3, 0) == data", "return x == 1 || txn.Fee < 9", "return txn.Fee < 9 || x == 1", "ok := txn.Fee < 9 || x == 1\nreturn ok",
		"ok := x == 1 || txn.Fee < 9\nAssert(ok)\nreturn true", "if x == 1 {\n\tAssert(txn.Fee < 9)\n}\nreturn true", "for i := range x {\n\tAssert(txn.Fee < i)\n}\nreturn true",
		"for i := range 3 {\n\tif txn.Fee > i {\n\t\tx = i\n\t}\n}\nreturn true", "f := txn.Fee\nfor i := range x {\n\tf = i\n}\nreturn f < 9", "f := txn.Fee\nif x == 1 {\n\tf = 0\n}\nreturn f < 9",
		"if txn.Fee > 9 {\n\tif txn.Fee <= 9 {\n\t\tReject()\n\t}\n}\nreturn true", "if txn.Fee > 9 {\n\tif !(9 < txn.Fee) {\n\t\tReject()\n\t}\n}\nreturn true",
		"f := txn.Fee\nfor i := range x {\n\tf = f + 1\n\tif i == 200 {\n\t\tf = 0\n\t}\n}\nreturn f < 9", // more states than it follows
		"f := txn.Fee\nfor f > 9 {\n\tf = f / 2\n}\nreturn true", "ScratchPut(1, txn.Fee)\nreturn true", "ScratchPut(1, txn.Fee)\nreturn ScratchGet[uint64](1) == txn.Fee", "ScratchPut(1, txn.Fee)\nScratchPut(1, x)\nreturn ScratchGet[uint64](1) < 9",
		// The sender chooses the other fields too.
		"return Itob(txn.Fee) == txn.Note", "return Hash(sha256, Itob(txn.Fee)) == txn.Lease", "f := txn.Fee\nf = f + txn.Amount\nreturn f < 9",
		"n, ok := both(txn.Fee)\n_, _ = n, ok\nreturn true", "ok := small(txn.Fee)\n_ = ok\nreturn true", "f, r := txn.Fee, txn.RekeyTo\n_, _ = f, r\nreturn true",
	} {
		if _, err := Build("contract.go", []byte(program(body))); err == nil || !strings.Contains(err.Error(), "E_FLOW: this can accept without a check of txn.Fee;") {
			t.Errorf("got %v\n%s", err, body)
		}
	}
	// The place in the group is below 16.
	for body, ok := range map[string]bool{
		"return Group(0).Amount > 1 && txn.GroupIndex < 16": false, "return Group(0).Amount > 1 && txn.GroupIndex < 2": true,
		"return Group(txn.GroupIndex - 1).Amount > 1": true, "return Group(txn.GroupIndex + 2).Amount > 1": true, "return Group(txn.GroupIndex - 1).Amount > x": false,
		// Two members can rely on the same one.
		"return Group(txn.GroupIndex - 1).Amount > 1 && Group(0).Amount > 1": false, "return Group(txn.GroupIndex - 1).Amount > 1 || Group(txn.GroupIndex + 1).Amount > 1": false,
		"return Group(txn.GroupIndex % 2).Amount > 1": false, "return Group(txn.GroupIndex + 0).Amount > 1 && Group(0).Amount > 1": false, "return Group(txn.GroupIndex + x).Amount > 1": false,
		"return Group(0).Amount > 1 && txn.GroupIndex == global.GroupSize - 1": false, "g := Group(txn.GroupIndex)\n_ = g.Amount\nreturn Group(0).Amount > 1": false,
	} {
		_, err := Build("contract.go", []byte(strings.Replace(program(body), "allow=rekey", "allow=rekey,fee", 1)))
		if (err == nil) != ok || err != nil && !strings.Contains(err.Error(), "E_FLOW: this can accept without a check of txn.GroupIndex;") {
			t.Errorf("got %v\n%s", err, body)
		}
	}
}

// A read of the own place in the group is a read of the signed transaction.
// Every other index can be that of another member.
func TestSignatureOwnMember(t *testing.T) {
	const missing = "E_FLOW: this can accept without a check of txn."
	const helpers = `
func at(i uint64) uint64 { return Group(i).Fee }
func here() uint64 { return txn.GroupIndex }
func own() uint64 { return Group(here()).Fee }
func amount(i uint64) uint64 { return Group(i).Amount }
func fixed() uint64 { return Group(0).Amount }
func nested() uint64 { return amount(0) }
func moved(i uint64) uint64 {
	i = txn.GroupIndex
	return Group(i).Fee
}
func pick(on bool, a uint64, b uint64) uint64 {
	if on {
		return a
	}
	return b
}
`
	for _, tc := range []struct{ body, field string }{ // the field that lacks a check
		{"return Group(txn.GroupIndex).Fee < 9", ""},
		{"return Group(txn.GroupIndex).Fee < 9", ""},
		{"g := Group(txn.GroupIndex)\nreturn g.Fee < 9", ""},
		{"i := here()\nreturn Group(i).Fee < 9", ""},
		{"return own() < 9", ""},
		{"return at(txn.GroupIndex) < 9", ""},
		{"ScratchPut(1, txn.GroupIndex)\nreturn at(ScratchGet[uint64](1)) < 9", ""},
		{"i := txn.GroupIndex\nfor j := range 3 {\n\tAssert(Group(i).Fee < j + 9)\n}\nreturn true", ""},
		{"i := txn.GroupIndex\nk := i\nif x == 1 {\n\tAssert(Group(k).Amount > 1)\n}\nreturn Group(k).Fee < 9", ""},
		{"return tx.Fee() < 9 && tx.Amount() > 1", ""},
		{"Assert(Group(0).Amount > 1 && txn.GroupIndex == 1)\nreturn tx.Fee() < 9", ""},
		{"Assert(Group(0).Amount > 1 && Group(txn.GroupIndex).GroupIndex == 1)\nreturn tx.Fee() < 9", ""},

		// The same value twice is still no check.
		{"return txn.Fee == tx.Fee()", "Fee"},
		{"_ = tx.Fee()\nreturn true", "Fee"},
		{"return tx.Fee() < 9 || x == 1", "Fee"},
		{"return tx.Amount() < 9", "Fee"},
		// Another index, even if it has the same number each time.
		{"return Group(txn.GroupIndex + 0).Fee < 9 && txn.GroupIndex == 0", "Fee"},
		{"return Group(txn.GroupIndex - 1).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(txn.GroupIndex * 1).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(txn.GroupIndex % 16).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(min(txn.GroupIndex, 14)).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(Btoi(Itob(txn.GroupIndex))).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(0).Fee < 9 && txn.GroupIndex == 0", "Fee"},
		{"return at(1) < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(global.GroupSize - 1).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		// One of several values, even if each is the own place.
		{"i := 0\nif x == 1 {\n\ti = txn.GroupIndex\n} else {\n\ti = here()\n}\nreturn Group(i).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"i := 0\ni = txn.GroupIndex\nreturn Group(i).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(min(txn.GroupIndex, 15)).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return Group(max(txn.GroupIndex, 0)).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return at(pick(x == 1, txn.GroupIndex, txn.GroupIndex)) < 9 && txn.GroupIndex == 1", "Fee"},
		{"return at(pick(true, txn.GroupIndex, 0)) < 9 && txn.GroupIndex == 1", "Fee"},
		{"return moved(txn.GroupIndex) < 9 && txn.GroupIndex == 1", "Fee"},
		{"ScratchPut(1, 0)\nif x == 1 {\n\tScratchPut(1, txn.GroupIndex)\n} else {\n\tScratchPut(1, here())\n}\nreturn at(ScratchGet[uint64](1)) < 9 && txn.GroupIndex == 1", "Fee"},
		// Such a read is one of another member, so it calls for the place too.
		{"i := txn.GroupIndex\nif txn.Amount > 5 {\n\ti = 3\n}\nreturn Group(i).Amount < 10 && txn.Fee < 9", "GroupIndex"},
		{"if Group(0).Amount > 7 {\n\treturn false\n}\ni := txn.GroupIndex\nif txn.Amount > 5 {\n\ti = 3\n}\nreturn Group(i).Amount < 10 && txn.Fee < 9", "GroupIndex"},
		{"i := txn.GroupIndex\nif x == 1 {\n\ti = here()\n}\nreturn Group(i).Amount < 10 && txn.Fee < 9", "GroupIndex"},
		{"return Group(min(txn.GroupIndex, 15)).Amount < 10 && txn.Fee < 9", "GroupIndex"},
		{"i := txn.GroupIndex\nif txn.Amount > 5 {\n\ti = 3\n}\nreturn Group(i).Amount < 10 && txn.Fee < 9 && txn.GroupIndex == 1", ""},
		// An argument, also one that has to be the own place.
		{"return Group(x).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"Assert(x == txn.GroupIndex)\nreturn Group(x).Fee < 9", "Fee, txn.GroupIndex"},
		{"return at(x) < 9 && x == txn.GroupIndex", "Fee, txn.GroupIndex"},
		// One way leads to another member.
		{"i := txn.GroupIndex\nif x == 1 {\n\ti = 0\n}\nreturn Group(i).Fee < 9 && txn.GroupIndex == 1", "Fee"},
		{"return at(pick(x == 1, txn.GroupIndex, x)) < 9 && txn.GroupIndex == 1", "Fee"},
		{"i := txn.GroupIndex\nfor j := range x {\n\ti = i / 2 + j * 0\n}\nreturn Group(i).Fee < 9 && txn.GroupIndex == 1", "Fee"},

		// A program that reads another member needs the group check, wherever
		// the read is and whatever else reads the own one.
		{"return tx.Fee() < 9 && Group(0).Amount > 1", "GroupIndex"},
		{"return tx.Fee() < 9 && fixed() > 1", "GroupIndex"},
		{"return tx.Fee() < 9 && amount(txn.GroupIndex) > 1 && amount(0) > 1", "GroupIndex"},
		{"return tx.Fee() < 9 && amount(0) > 1 && amount(txn.GroupIndex) > 1", "GroupIndex"},
		{"return tx.Fee() < 9 && amount(x) > 1", "GroupIndex"},
		{"_ = amount(txn.GroupIndex - 1)\nreturn tx.Fee() < 9 && amount(txn.GroupIndex) > 1", "GroupIndex"},
		{"Assert(tx.Fee() < 9 && amount(txn.GroupIndex) > 1)\n_ = amount(txn.GroupIndex - 1)\nreturn true", "GroupIndex"},
		{"return tx.Fee() < 9 && amount(txn.GroupIndex) > 1 && nested() > 1", "GroupIndex"},
		{"i := txn.GroupIndex\nif x == 1 {\n\ti = 0\n}\nAssert(Group(i).Amount > 1)\nreturn tx.Fee() < 9", "GroupIndex"},
		{"Assert(tx.Fee() < 9 && tx.Amount() > 1)\nreturn Group(0).Amount > 1", "GroupIndex"},
		{"if false {\n\t_ = Group(txn.GroupIndex).Amount\n}\nreturn tx.Fee() < 9", "GroupIndex"}, // no path reads it, so nothing shows the index
		{"return tx.Fee() < 9 && Group(0).ApplicationArgs[0] == data", "GroupIndex"},
		{"_ = Group(txn.GroupIndex).ApplicationArgs[0]\nreturn tx.Fee() < 9", "GroupIndex"}, // only plain fields
	} {
		src := sigHead + "//tealgo:sign appl allow=rekey\nfunc Approve(x uint64, data bytes) bool {\n" + tc.body + "\n}\n" + helpers
		src = strings.NewReplacer("tx.Fee()", "Group(txn.GroupIndex).Fee", "tx.Amount()", "Group(txn.GroupIndex).Amount").Replace(src)
		if tc.field == "" {
			mustBuild(t, src)
		} else if _, err := Build("a.go", []byte(src)); err == nil || !strings.Contains(err.Error(), missing+tc.field+";") {
			t.Errorf("got %v\n%s", err, tc.body)
		}
	}
	// The packages read by the own place, or by one that the caller gives.
	const library = "import \"tealgo/tx\"\nimport \"tealgo/group\"\n//tealgo:sign any\nfunc Approve(x uint64) bool {\n"
	wallet, err := os.ReadFile("../stdlib/testdata/wallet.go")
	if err != nil || !strings.Contains(string(wallet), "sign any"+allowed+"\n") {
		t.Fatal(err)
	}
	mustBuild(t, strings.Replace(string(wallet), allowed, "", 1))
	const all = "Assert(tx.RekeyTo() == Zero() && tx.CloseRemainderTo() == Zero() && tx.AssetCloseTo() == Zero())\n"
	mustBuild(t, sigHead+library+all+"return tx.Fee() <= 1000 && group.Size() == 1\n}\n")
	mustBuild(t, sigHead+library+all+"return group.TxnFee(tx.GroupIndex()) <= 1000\n}\n")
	for body, field := range map[string]string{
		all + "return group.TxnFee(x) <= 1000 && tx.GroupIndex() == 1": "Fee",
		all + "return tx.Fee() <= 1000 && group.TxnAmount(0) > 1":      "GroupIndex",
		"return tx.Fee() <= 1000 && group.Size() == 1":                 "RekeyTo, txn.CloseRemainderTo, txn.AssetCloseTo",
	} {
		if _, err := Build("a.go", []byte(sigHead+library+body+"\n}\n")); err == nil || !strings.Contains(err.Error(), missing+field+";") {
			t.Errorf("got %v\n%s", err, body)
		}
	}
}

func TestRejectSignature(t *testing.T) {
	entry := "\n//tealgo:sign any" + allowed + "\nfunc Approve() bool { return true }\n"
	one := func(mark, sig string) string {
		return sigHead + mark + "\nfunc Approve" + sig + " { return true }\n"
	}
	const sign = "//tealgo:sign any" + allowed
	for _, tc := range []struct{ id, at, src string }{
		{"E_DIRECTIVE", "//tealgo:lsig", strings.Replace(sigHead, "lsig", "lsig ", 1) + entry},
		{"E_DIRECTIVE", "//tealgo:lsig", strings.Replace(sigHead, "lsig", "lsig extra=1", 1) + entry},
		{"E_DIRECTIVE", "//tealgo:app", "//tealgo:lsig\n" + head + entry},
		{"E_DIRECTIVE", "//tealgo:lsig", "//tealgo:app\n" + sigHead + entry},
		{"E_DIRECTIVE", "//tealgo:sign", head + entry},
		{"E_DIRECTIVE", "//tealgo:method", sigHead + route + entry},
		{"E_DIRECTIVE", "//tealgo:clear", sigHead + entry + tail},
		{"E_DIRECTIVE", sign, one("//tealgo:sign", "() bool")},
		{"E_DIRECTIVE", sign, one("//tealgo:sign stpf", "() bool")},
		{"E_DIRECTIVE", sign, one("//tealgo:sign pay allow=", "() bool")},
		{"E_DIRECTIVE", sign, one("//tealgo:sign pay allow=money", "() bool")},
		{"E_DIRECTIVE", sign, one("//tealgo:sign pay allow=fee,fee", "() bool")},
		{"E_DIRECTIVE", sign, one("//tealgo:sign pay allow=fee ", "() bool")},
		{"E_DIRECTIVE", "//tealgo:sign pay", one(sign+"\n//tealgo:sign pay", "() bool")},
		{"E_ROUTE", "package", sigHead + "func other() bool { return true }\n"},
		{"E_ROUTE", "//tealgo:sign pay", sigHead + entry + "//tealgo:sign pay\nfunc Other() bool { return true }\n"},
		{"E_ROUTE", "func Approve", one(sign, "()")},
		{"E_ROUTE", "func Approve", one(sign, "() uint64")},
		{"E_ROUTE", "func Approve", one(sign, "() (bool, bool)")},
		{"E_ABI", "biguint", one(sign, "(n biguint) bool")},
		{"E_ABI", "Raw[", one(sign, "(n Raw[uint64]) bool")},
		{"E_ABI", "account", one(sign, "(n account) bool")},
		{"E_ABI", "pay)", one(sign, "(n pay) bool")},
		{"E_ROUTE", "Approve()\n", sigHead + entry + "func other() bool {\n\treturn Approve()\n}\n"},
		{"E_NAME", "txn.NoSuch", signs("return txn.NoSuch == 1")},
		{"E_TYPE", "txn.Fee = 1", signs("txn.Fee = 1\nreturn true")},
		{"E_TYPE", "txn\n", signs("t := txn\nreturn true")},
		{"E_TYPE", "x\n", signs("return x\n")},
		{"E_TYPE", "x &&", signs("return x && true")},
		{"E_FLOW", "}\n", signs("_ = x")},
		{"E_CYCLE", "loop() bool", signs("return loop()") + "func loop() bool { return loop() }\n"},
	} {
		at := tc.at
		if at == sign {
			at = "//tealgo:sign"
		} else if tc.at == "txn.NoSuch" {
			at = "NoSuch"
		} else if tc.at == "txn.Fee = 1" {
			at = "txn.Fee"
		}
		from := 0
		if tc.id == "E_FLOW" {
			from = strings.Index(tc.src, "_ = x")
		}
		want(t, tc.id, at, tc.src, from)
	}
	many := make([]string, 256)
	for i := range many {
		many[i] = fmt.Sprintf("a%d bool", i)
	}
	want(t, "E_ABI", "a255", one(sign, "("+strings.Join(many, ", ")+") bool"), 0)
}

// Programs over the absolute limit fail. Those over the allowance of one
// transaction only say so.
func TestSignatureSize(t *testing.T) {
	sized := func(n int) string {
		consts, body := "", ""
		for i := range n {
			consts += fmt.Sprintf("const c%d bytes = \"%04d%s\"\n", i, i, strings.Repeat("a", 996))
			body += fmt.Sprintf("Assert(data != c%d)\n", i)
		}
		return strings.Replace(signs(body+"return true"), "package p\n", "package p\n"+consts, 1)
	}
	if got := parsed(t, mustBuild(t, sized(15)))["transactions"]; got != 16.0 {
		t.Error(got)
	}
	want(t, "E_SIZE", "//tealgo", sized(16), 0)
}

// The answers are those of TestLogicSigSaltedAddress of go-algorand.
func TestSaltedAccount(t *testing.T) {
	for _, c := range []struct {
		program, address string
		salt             int
	}{
		{"\x02\x81\x00", "ZTVEN2GVT6W3DYVZT5KO4PSY7AXRSFGUIKLH4YD4KGZTFYKBP2RWDRXDIQ", 0},
		{"\x02\x81\x01", "7YFBCWMMRGDBDM6VRV7YSK4TNOJK46BJHT26DKBOQALMSW6LC4PT2JVDRQ", 1},
		{"\x0e\x80\x0bopen sesame\x2d\x12", "X27OL4EPK5EQO6BAINO3NSJ7IRYP4JL4R4FGEINIABZIVOZBLS2WFHRTTM", 2},
	} {
		address, salt, err := account.Salted([]byte(c.program))
		if err != nil || int(salt) != c.salt || text(address) != c.address {
			t.Errorf("%x: %s, salt %d, %v", c.program, text(address), salt, err)
		}
	}
	for _, version := range []int{13, 14} {
		a, err := BuildWith("x.go", []byte(sigHead+"//tealgo:sign pay allow=rekey,close,fee\nfunc Run() bool { return true }\n"), Options{AVM: version})
		if err != nil {
			t.Fatal(err)
		}
		var m struct {
			Address string
			Salted  *struct {
				Scheme, Address string
				Salt            int
			}
		}
		if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		if version == 13 {
			if m.Salted != nil {
				t.Error("AVM 13 has no such account")
			}
			continue
		}
		address, salt, _ := account.Salted(a.Files["program.bin"])
		if m.Salted == nil || m.Salted.Scheme != "ls" || m.Salted.Address != text(address) || m.Salted.Salt != int(salt) || m.Salted.Address == m.Address {
			t.Errorf("%+v", m)
		}
	}
}
