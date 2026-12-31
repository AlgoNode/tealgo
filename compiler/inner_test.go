package compiler

import (
	"bytes"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/avm"
)

// inInner places statements after helpers that do and do not touch the builder.
func inInner(body string) string {
	return head + "const one uint64 = 1\nconst none = 0\nconst note bytes = \"n\"\n" +
		"func plain(n uint64) uint64 { return n }\nfunc stop() { Reject() }\n" +
		"func send(n uint64) uint64 {\nInnerBegin(pay)\nInnerSet(Amount, n)\nInnerFee(0)\nInnerSubmit()\nreturn n\n}\n" +
		"func deep() { _ = send(1) }\n" +
		"//tealgo:method\nfunc Run(x uint64, on bool, who address, data bytes) {\n" + body + "\n}\n" + tail
}

// Short forms for the tests below.
var steps = strings.NewReplacer("BEGIN", "InnerBegin(pay)", "NEXT", "InnerNext(pay)", "FEE", "InnerFee(0)", "SUBMIT", "InnerSubmit()",
	"AMOUNT", "InnerSet(Amount, x)", "ARG", "InnerAppend(ApplicationArgs, data)", ";", "\n")

func TestAcceptedInner(t *testing.T) {
	for _, body := range []string{
		"BEGIN;FEE;SUBMIT", "BEGIN;FEE;AMOUNT;SUBMIT", "InnerBegin(keyreg);InnerDefaultFee();SUBMIT", "avm.InnerBegin(pay);avm.InnerFee(x);avm.InnerSubmit()",
		"BEGIN;FEE;NEXT;FEE;SUBMIT;x = InnerField(1, Amount) + InnerField(one, Fee)",
		"BEGIN;x = plain(x);AMOUNT;FEE;SUBMIT", "BEGIN;FEE;stop();SUBMIT", // helpers without builder steps
		"BEGIN;if on { Trap() };FEE;SUBMIT", "BEGIN;if on { Reject() };FEE;SUBMIT",
		// Equal members join and stay open. Different ones only if both are complete.
		"if on {;BEGIN;AMOUNT;} else {;BEGIN;AMOUNT;};InnerSet(Receiver, who);FEE;SUBMIT",
		"if on {;BEGIN;FEE;AMOUNT;} else {;BEGIN;AMOUNT;FEE;};InnerSet(Receiver, who);SUBMIT",
		"BEGIN;FEE;if on { AMOUNT };SUBMIT", "BEGIN;FEE;if on {;NEXT;FEE;};NEXT;FEE;SUBMIT;x = InnerField(1, Fee)",
		"switch x {;case 1:;InnerBegin(pay);FEE;case 2:;InnerBegin(axfer);InnerFee(1);default:;Trap();};NEXT;FEE;SUBMIT",
		// Loops that add members, add array entries or build whole groups.
		"BEGIN;FEE;for i := range 3 {;if i == 1 { continue };NEXT;InnerFee(i);};SUBMIT",
		"InnerBegin(appl);for range1 := range 3 {;ARG;_ = range1;};FEE;SUBMIT",
		"InnerBegin(appl);if on {;ARG;} else {;ARG;ARG;};FEE;SUBMIT",
		"for i := range 3 {;BEGIN;FEE;if i == 1 { NEXT;FEE };SUBMIT;};BEGIN;FEE;SUBMIT",
		"BEGIN;FEE;for i := range 3 {;if i == x { break };NEXT;FEE;};NEXT;FEE;SUBMIT;x = InnerField(1, Fee)",
		"for i := range 3 {;BEGIN;FEE;for j := range 2 {;NEXT;InnerFee(j);};SUBMIT;x = InnerField(2, Fee) + i;}",
		// Guaranteed turns count: three in the first, two times two in the second.
		"BEGIN;FEE;for i := range 3 {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(3, Fee)",
		"BEGIN;FEE;for i := range 2 {;for j := range 2 {;NEXT;InnerFee(i + j);};};SUBMIT;x = InnerField(4, Fee)",
		"BEGIN;FEE;for i := range 1000000 {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(15, Fee)",
		"for i := range 2 {;BEGIN;InnerFee(i);SUBMIT;};x = InnerField(0, Fee)",
		// A bound with a prefix or in parentheses.
		"BEGIN;FEE;for i := range 0x3 {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(3, Fee)",
		"BEGIN;FEE;for i := range (3) {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(3, Fee)",
		"BEGIN;FEE;for i := range ((0b11)) {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(3, Fee)",
		"const most = 3;BEGIN;FEE;for range (most) {;NEXT;FEE;};SUBMIT;x = InnerField(3, Fee)",
		"BEGIN;FEE;for i := 0; i < (3); i++ {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(3, Fee)",
		"for range (1) {;BEGIN;FEE;SUBMIT;};x = InnerField(0, Fee)",
		"BEGIN;FEE;SUBMIT;for i := range 0 {;deep();_ = i;};x = InnerField(0, Fee)",
		"if on {;BEGIN;FEE;NEXT;FEE;SUBMIT;} else {;BEGIN;FEE;SUBMIT;};x = InnerField(0, Fee)",
		"BEGIN;FEE;SUBMIT;x = plain(InnerField(0, Fee));data = InnerField(0, LastLog);data = InnerElement(0, Logs, x) + InnerElement(0, Logs, 0)",
		"InnerBegin(keyreg);InnerSet(VotePK, data);InnerSet(SelectionPK, \"" + strings.Repeat("k", 32) + "\");FEE;SUBMIT",
		"itxn.Submit(itxn.Payment{Receiver: who, Amount: 1, Fee: 0});x = InnerField(0, Amount)",
		"itxn.Submit(itxn.Payment{Fee: itxn.DefaultFee(), Note: note, Amount: x, Receiver: who, RekeyTo: who, Sender: who, CloseRemainderTo: who},itxn.AssetTransfer{Asset: x, Receiver: who, Amount: 1, Fee: x + 1, AssetSender: who, AssetCloseTo: who},)",
	} {
		if _, err := Build("ok.go", []byte(inInner(steps.Replace(body)))); err != nil {
			t.Errorf("%v\n%s", err, body)
		}
	}
}

func TestRejectInner(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		// Order of the steps.
		{"E_INNER", "InnerSet(", "AMOUNT;FEE;SUBMIT"},
		{"E_INNER", "InnerFee(", "FEE"},
		{"E_INNER", "InnerDefaultFee(", "InnerDefaultFee()"},
		{"E_INNER", "InnerNext(", "NEXT;FEE;SUBMIT"},
		{"E_INNER", "InnerSubmit(", "SUBMIT"},
		{"E_INNER", "InnerSubmit(", "BEGIN;SUBMIT"},
		{"E_INNER", "InnerSubmit(", "BEGIN;FEE;NEXT;AMOUNT;SUBMIT"},
		{"E_INNER", "InnerNext(", "BEGIN;AMOUNT;NEXT;FEE;SUBMIT"},
		{"E_INNER", "InnerBegin(axfer)", "BEGIN;FEE;InnerBegin(axfer);FEE;SUBMIT"},
		{"E_INNER", "avm.InnerSubmit()", "BEGIN;FEE;SUBMIT;avm.InnerSubmit()"},
		{"E_INNER", "InnerFee(1)", "BEGIN;FEE;InnerFee(1);SUBMIT"},
		{"E_INNER", "InnerDefaultFee()", "BEGIN;FEE;InnerDefaultFee();SUBMIT"},
		{"E_INNER", "InnerSet(Amount, 2)", "BEGIN;AMOUNT;InnerSet(Amount, 2);FEE;SUBMIT"},
		{"E_INNER", "InnerSet(Amount, 2)", "BEGIN;if on {;AMOUNT;} else {;AMOUNT;};InnerSet(Amount, 2);FEE;SUBMIT"},
		{"E_INNER", "}\n\n//tealgo:clear", "BEGIN;FEE"},
		{"E_INNER", "return", "BEGIN;FEE;if on { return };SUBMIT"},
		{"E_INNER", "itxn.Submit", "BEGIN;FEE;itxn.Submit(itxn.Payment{Receiver: who, Amount: 1, Fee: 0});SUBMIT"},
		{"E_INNER", "itxn.Submit", "BEGIN;itxn.Submit(itxn.Payment{Receiver: who, Amount: 1, Fee: 0})"},
		// Helpers.
		{"E_INNER", "send(1)", "BEGIN;InnerSet(Amount, send(1));FEE;SUBMIT"},
		{"E_INNER", "deep()", "BEGIN;FEE;deep();SUBMIT"},
		{"E_INNER", "send(1)", "itxn.Submit(itxn.Payment{Receiver: who, Amount: send(1), Fee: 0})"},
		// Paths that meet.
		{"E_INNER", "if on", "if on {;BEGIN;FEE;};SUBMIT"},
		{"E_INNER", "if on", "BEGIN;FEE;if on { SUBMIT };SUBMIT"},
		{"E_INNER", "if on", "BEGIN;if on { AMOUNT };FEE;SUBMIT"},
		{"E_INNER", "if on", "if on {;BEGIN;} else {;InnerBegin(axfer);};FEE;SUBMIT"},
		{"E_INNER", "if on", "BEGIN;if on { FEE } else { x = 1 };FEE;SUBMIT"},
		{"E_INNER", "switch x", "BEGIN;switch x {;case 1:;AMOUNT;default:;};FEE;SUBMIT"},
		{"E_INNER", "InnerSet(Receiver", "BEGIN;FEE;if on { AMOUNT };InnerSet(Receiver, who);SUBMIT"},
		{"E_INNER", "InnerFee(1)", "if on {;InnerBegin(axfer);FEE;} else {;BEGIN;FEE;};InnerFee(1);SUBMIT"},
		{"E_INNER", "InnerAppend(", "InnerBegin(appl);FEE;if on { InnerSet(OnCompletion, 0) };ARG;SUBMIT"},
		// Loops.
		{"E_INNER", "for i", "for i := range 3 {;BEGIN;InnerFee(i);};SUBMIT"},
		{"E_INNER", "InnerSubmit()", "BEGIN;FEE;for i := range 3 {;InnerSubmit();_ = i;}"},
		{"E_INNER", "InnerSubmit()", "BEGIN;FEE;for i := range 3 {;InnerSubmit();BEGIN;InnerFee(i);};SUBMIT"},
		{"E_INNER", "InnerSubmit()", "BEGIN;FEE;for i := range 3 {;if x == i {;InnerSubmit();return;};};SUBMIT"},
		{"E_INNER", "for i", "InnerBegin(appl);for i := range 3 {;InnerFee(i);};SUBMIT"},
		{"E_INNER", "InnerSet(Amount", "BEGIN;FEE;for i := range 3 {;InnerSet(Amount, i);};SUBMIT"},
		{"E_INNER", "InnerNext(", "InnerBegin(appl);for i := range 3 {;NEXT;InnerFee(i);};SUBMIT"},
		{"E_INNER", "InnerSet(Amount", "BEGIN;FEE;for i := range 3 {;NEXT;InnerFee(i);};InnerSet(Amount, 1);SUBMIT"}, // not the same member
		{"E_INNER", "InnerSet(Amount", "BEGIN;FEE;for i := range 3 {;if on {;NEXT;InnerFee(i);break;};};InnerSet(Amount, 1);SUBMIT"},
		{"E_INNER", "break", "for i := range 3 {;if on {;BEGIN;InnerFee(i);break;};};SUBMIT"},
		{"E_INNER", "for i", "for i := range 3 {;if on {;BEGIN;InnerFee(i);continue;};}"},
		// Results.
		{"E_INNER", "InnerField(0", "x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(1", "BEGIN;FEE;SUBMIT;x = InnerField(1, Fee)"},
		{"E_INNER", "InnerField(10", "BEGIN;FEE;NEXT;FEE;SUBMIT;x = InnerField(10, Fee)"},
		{"E_INNER", "16", "BEGIN;FEE;SUBMIT;x = InnerField(16, Fee)"},
		{"E_INNER", "InnerField(0", "BEGIN;FEE;SUBMIT;BEGIN;InnerSet(Amount, InnerField(0, Fee));FEE;SUBMIT"},
		{"E_INNER", "InnerField(0", "BEGIN;FEE;SUBMIT;x = send(1);x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(0", "BEGIN;FEE;SUBMIT;deep();x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(0", "if on {;BEGIN;FEE;SUBMIT;};x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(1", "if on {;BEGIN;FEE;NEXT;FEE;SUBMIT;} else {;BEGIN;FEE;SUBMIT;};x = InnerField(1, Fee)"},
		{"E_INNER", "InnerField(0", "for i := range 0 {;BEGIN;InnerFee(i);SUBMIT;};x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(0", "for i := range 3 {;if x == i { break };BEGIN;FEE;SUBMIT;};x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(4", "BEGIN;FEE;for i := range 3 {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(4, Fee)"},
		{"E_INNER", "InnerField(4", "BEGIN;FEE;for i := range (3) {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(4, Fee)"},
		{"E_INNER", "InnerField(4", "BEGIN;FEE;for i := 0; i < (0o3); i++ {;NEXT;InnerFee(i);};SUBMIT;x = InnerField(4, Fee)"},
		{"E_INNER", "InnerField(1", "BEGIN;FEE;for range (x) {;NEXT;FEE;};SUBMIT;x = InnerField(1, Fee)"},
		{"E_INNER", "InnerField(0", "for range (0) {;BEGIN;FEE;SUBMIT;};x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(1", "BEGIN;FEE;for i := range (3) {;if x == i { break };NEXT;FEE;};SUBMIT;x = InnerField(1, Fee)"},
		{"E_INNER", "InnerField(1", "BEGIN;FEE;for i := range 3 {;if x == i { continue };NEXT;FEE;};SUBMIT;x = InnerField(1, Fee)"},
		{"E_INNER", "InnerField(0", "BEGIN;FEE;SUBMIT;for i := range 3 {;x = InnerField(0, Fee) + i;deep();}"},
		// Tokens, types and widths.
		{"E_TYPE", "txn)", "InnerBegin(txn)"},
		{"E_TYPE", "stpf)", "InnerBegin(stpf)"},
		{"E_TYPE", "x)", "BEGIN;InnerNext(x)"},
		{"E_TYPE", "Fee, 1", "BEGIN;InnerSet(Fee, 1)"},
		{"E_TYPE", "Type, note", "BEGIN;InnerSet(Type, note)"},
		{"E_TYPE", "TypeEnum, 1", "BEGIN;InnerSet(TypeEnum, 1)"},
		{"E_TYPE", "FirstValid,", "BEGIN;InnerSet(FirstValid, 1)"},
		{"E_TYPE", "Lease,", "BEGIN;InnerSet(Lease, data)"},
		{"E_TYPE", "Logs,", "BEGIN;InnerAppend(Logs, data)"},
		{"E_TYPE", "NumAppArgs,", "BEGIN;InnerSet(NumAppArgs, 1)"},
		{"E_TYPE", "\"Amount\"", "BEGIN;InnerSet(\"Amount\", 1)"},
		{"E_TYPE", "Accounts,", "BEGIN;InnerSet(Accounts, who)"},
		{"E_TYPE", "Amount,", "BEGIN;InnerAppend(Amount, 1)"},
		{"E_TYPE", "x)", "BEGIN;InnerSet(Receiver, x)"},
		{"E_TYPE", "data)", "BEGIN;InnerSet(Receiver, data)"},
		{"E_TYPE", "1)", "BEGIN;InnerSet(FreezeAssetFrozen, 1)"},
		{"E_TYPE", "who)", "BEGIN;InnerSet(Note, who)"},
		{"E_TYPE", "on)", "BEGIN;InnerFee(on)"},
		{"E_TYPE", "note)", "BEGIN;InnerSet(VotePK, note)"},
		{"E_TYPE", "\"" + strings.Repeat("k", 32), "BEGIN;InnerSet(StateProofPK, \"" + strings.Repeat("k", 32) + "\")"},
		{"E_TYPE", "InnerSet(Amount)", "BEGIN;InnerSet(Amount)"},
		{"E_TYPE", "InnerSubmit(1)", "InnerSubmit(1)"},
		{"E_TYPE", "uint64]", "InnerBegin[uint64](pay)"},
		{"E_TYPE", "x = InnerSubmit()", "x = InnerSubmit()"},
		{"E_TYPE", "InnerField(0", "InnerField(0, Fee)"},
		{"E_TYPE", "x, Fee", "x = InnerField(x, Fee)"},
		{"E_TYPE", "Logs)", "data = InnerField(0, Logs)"},
		{"E_TYPE", "Fee, 0", "x = InnerElement(0, Fee, 0)"},
		{"E_TYPE", "Nope", "x = InnerField(0, Nope)"},
		{"E_TYPE", "on)", "data = InnerElement(0, Logs, on)"},
		{"E_TYPE", "x = InnerField", "x = InnerField(0, Sender)"},
		// Literals.
		{"E_INNER", "itxn.Payment", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 1})"},
		{"E_INNER", "itxn.Payment{Rec", "itxn.Submit(itxn.Payment{Fee: 0, Receiver: who, Amount: 1}, itxn.Payment{Receiver: who, Amount: 1})"},
		{"E_INNER", "itxn.Payment", "itxn.Submit(itxn.Payment{Amount: 1, Fee: 0})"},
		{"E_INNER", "itxn.AssetTransfer", "itxn.Submit(itxn.AssetTransfer{Asset: x, Fee: 0})"},
		{"E_INNER", "Fee: 1", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 1, Fee: 0, Fee: 1})"},
		{"E_INNER", "itxn.Submit", "itxn.Submit()"},
		{"E_INNER", "itxn.Submit", "itxn.Submit(" + strings.Repeat("itxn.Payment{Receiver: who, Amount: 1, Fee: 0},", 17) + ")"},
		{"E_INNER", "itxn.DefaultFee", "itxn.Submit(itxn.Payment{Receiver: who, Amount: itxn.DefaultFee(), Fee: 0})"},
		{"E_INNER", "itxn.DefaultFee", "InnerBegin(pay);InnerFee(itxn.DefaultFee())"},
		{"E_INNER", "itxn.DefaultFee", "itxn.DefaultFee()"},
		{"E_TYPE", "itxn.DefaultFee(1)", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 1, Fee: itxn.DefaultFee(1)})"},
		{"E_TYPE", "who, 1", "itxn.Submit(itxn.Payment{who, 1, 0})"},
		{"E_TYPE", "Asset:", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 1, Fee: 0, Asset: x})"},
		{"E_TYPE", "XferAsset:", "itxn.Submit(itxn.AssetTransfer{XferAsset: x, Receiver: who, Amount: 1, Fee: 0})"},
		{"E_TYPE", "on,", "itxn.Submit(itxn.Payment{Receiver: who, Amount: on, Fee: 0})"},
		{"E_TYPE", "x)", "itxn.Submit(x)"},
		{"E_TYPE", "itxn.Nope", "itxn.Submit(itxn.Nope{Fee: 0})"},
		{"E_TYPE", "itxn.Payment", "p := itxn.Payment{Receiver: who, Amount: 1, Fee: 0};_ = p"},
		{"E_TYPE", "uint64]", "itxn.Submit[uint64](itxn.Payment{Receiver: who, Amount: 1, Fee: 0})"},
		{"E_NAME", "Payment(", "itxn.Payment(x)"},
	} {
		body := steps.Replace(tc.body)
		src := inInner(body)
		want(t, tc.id, tc.at, src, strings.Index(src, "{\n"+body))
	}
}

func TestForbiddenInner(t *testing.T) {
	const build = "InnerBegin(pay)\nInnerFee(0)\nInnerSubmit()\n"
	const submit = "itxn.Submit(itxn.Payment{Receiver: Zero(), Amount: 1, Fee: 0})\n"
	const chain = "func low() {\n" + build + "}\nfunc mid(n uint64) uint64 {\nif false { low() }\nreturn n\n}\n"
	clear := func(body string) string { return "//tealgo:clear\nfunc Clear() bool {\n" + body + "return true\n}\n" }
	readonly := func(body string) string { return "//tealgo:readonly\nfunc F() {\n" + body + "}\n" }
	for _, tc := range []struct{ id, at, src string }{
		{"E_CLEAR", "InnerBegin", route + clear(build)},
		{"E_CLEAR", "itxn.Submit", route + clear(submit)},
		{"E_CLEAR", "mid(1)", route + chain + clear("x := 1 + mid(1)\n_ = x\n")},
		{"E_CLEAR", "low()\n}\nret", route + chain + clear("if false {\nlow()\n}\n")},
		{"E_INNER", "InnerSubmit", route + clear("InnerSubmit()\n")},
		{"E_INNER", "InnerField", route + clear("_ = InnerField(0, Fee)\n")},
		{"E_READONLY", "InnerBegin", readonly(build) + tail},
		{"E_READONLY", "itxn.Submit", readonly(submit) + tail},
		{"E_READONLY", "mid(1)", chain + readonly("_ = mid(1)\n") + tail},
		// A helper cannot see its caller's group or results, used or not.
		{"E_INNER", "InnerSet", route + "func f() { InnerSet(Amount, 1) }" + tail},
		{"E_INNER", "InnerField", route + "func f() uint64 { return InnerField(0, Fee) }" + tail},
		{"E_INNER", "return", route + "func f() uint64 {\nInnerBegin(pay)\nInnerFee(0)\nreturn 1\n}" + tail},
		{"E_INNER", "return", "//tealgo:router\nfunc F() bool {\nInnerBegin(pay)\nInnerFee(0)\nreturn false\n}" + tail},
	} {
		want(t, tc.id, tc.at, head+tc.src, max(0, strings.LastIndex(head+tc.src, "func f(")))
	}
}

// A literal is only another spelling of the steps.
func TestInnerLiteral(t *testing.T) {
	for _, tc := range [][2]string{
		{"itxn.Submit(itxn.Payment{Receiver: who, Amount: x, Fee: 0})",
			"InnerBegin(pay)\nInnerSet(Receiver, who)\nInnerSet(Amount, x)\nInnerFee(0)\nInnerSubmit()"},
		{"itxn.Submit(itxn.AssetTransfer{Fee: itxn.DefaultFee(), Note: data, Amount: plain(x), Asset: 7, AssetCloseTo: who, Sender: who, AssetSender: who, Receiver: who},\n" +
			"itxn.Payment{Amount: 5, Receiver: who, CloseRemainderTo: who, Fee: x, RekeyTo: who})",
			"InnerBegin(axfer)\nInnerDefaultFee()\nInnerSet(Note, data)\nInnerSet(AssetAmount, plain(x))\nInnerSet(XferAsset, 7)\nInnerSet(AssetCloseTo, who)\nInnerSet(Sender, who)\n" +
				"InnerSet(AssetSender, who)\nInnerSet(AssetReceiver, who)\nInnerNext(pay)\nInnerSet(Amount, 5)\nInnerSet(Receiver, who)\nInnerSet(CloseRemainderTo, who)\nInnerFee(x)\nInnerSet(RekeyTo, who)\nInnerSubmit()"},
	} {
		short, long := mustBuild(t, inInner(tc[0])), mustBuild(t, inInner(tc[1]))
		if !bytes.Equal(short.Files["approval.bin"], long.Files["approval.bin"]) {
			t.Errorf("%s\n%s", tc[0], short.Files["approval.teal"])
		}
	}
}

// Application arguments, key registration and asset configuration. Fields, values and their order are free.
func TestInnerLiterals2(t *testing.T) {
	key, long := strings.Repeat("k", 32), strings.Repeat("s", 64)
	for _, tc := range [][2]string{
		{"itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []bytes{}, Fee: 0}", "appl;InnerSet(ApplicationID, x);InnerFee(0)"},
		{"itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []bytes{Selector(\"f(uint64,bool)void\"), Itob(plain(x)), note, \"\\x80\", data}, Fee: 0}",
			"appl;InnerSet(ApplicationID, x);InnerAppend(ApplicationArgs, Selector(\"f(uint64,bool)void\"));InnerAppend(ApplicationArgs, Itob(plain(x)));InnerAppend(ApplicationArgs, note);" +
				"InnerAppend(ApplicationArgs, \"\\x80\");InnerAppend(ApplicationArgs, data);InnerFee(0)"},
		{"itxn.ApplicationCall{Fee: itxn.DefaultFee(), Assets: []uint64{x, 7}, ApplicationArgs: []bytes{data}, Accounts: []address{who}, Applications: []uint64{x}, ApplicationID: 5, OnCompletion: 1}",
			"appl;InnerDefaultFee();InnerAppend(Assets, x);InnerAppend(Assets, 7);InnerAppend(ApplicationArgs, data);InnerAppend(Accounts, who);InnerAppend(Applications, x);InnerSet(ApplicationID, 5);InnerSet(OnCompletion, 1)"},
		{"itxn.ApplicationCall{ApprovalProgramPages: []bytes{data, data}, ClearStateProgram: note, ApplicationArgs: []bytes{note}, Fee: x}",
			"appl;InnerAppend(ApprovalProgramPages, data);InnerAppend(ApprovalProgramPages, data);InnerSet(ClearStateProgram, note);InnerAppend(ApplicationArgs, note);InnerFee(x)"},
		{"itxn.KeyRegistration{Fee: 0}", "keyreg;InnerFee(0)"},
		{"itxn.KeyRegistration{Nonparticipation: on, Fee: itxn.DefaultFee(), Sender: who, RekeyTo: who, Note: data}",
			"keyreg;InnerSet(Nonparticipation, on);InnerDefaultFee();InnerSet(Sender, who);InnerSet(RekeyTo, who);InnerSet(Note, data)"},
		{"itxn.KeyRegistration{VotePK: data, SelectionPK: \"" + key + "\", StateProofPK: \"" + long + "\", VoteFirst: x, VoteLast: plain(x), VoteKeyDilution: 9, Fee: 2_000_000}",
			"keyreg;InnerSet(VotePK, data);InnerSet(SelectionPK, \"" + key + "\");InnerSet(StateProofPK, \"" + long + "\");InnerSet(VoteFirst, x);InnerSet(VoteLast, plain(x));InnerSet(VoteKeyDilution, 9);InnerFee(2_000_000)"},
		{"itxn.KeyRegistration{VoteLast: x, Fee: x, VoteKeyDilution: x, StateProofPK: data, VoteFirst: x, VotePK: data, SelectionPK: data}",
			"keyreg;InnerSet(VoteLast, x);InnerFee(x);InnerSet(VoteKeyDilution, x);InnerSet(StateProofPK, data);InnerSet(VoteFirst, x);InnerSet(VotePK, data);InnerSet(SelectionPK, data)"},
		{"itxn.AssetConfig{Total: 0, Fee: 0}", "acfg;InnerSet(ConfigAssetTotal, 0);InnerFee(0)"},
		{"itxn.AssetConfig{Total: x, Decimals: 6, DefaultFrozen: on, UnitName: note, Name: data, URL: \"u\", MetadataHash: \"" + key + "\", Manager: who, Reserve: app.Address, Freeze: Zero(), Clawback: who, Note: note, Sender: who, RekeyTo: who, Fee: 0}",
			"acfg;InnerSet(ConfigAssetTotal, x);InnerSet(ConfigAssetDecimals, 6);InnerSet(ConfigAssetDefaultFrozen, on);InnerSet(ConfigAssetUnitName, note);InnerSet(ConfigAssetName, data);InnerSet(ConfigAssetURL, \"u\");" +
				"InnerSet(ConfigAssetMetadataHash, \"" + key + "\");InnerSet(ConfigAssetManager, who);InnerSet(ConfigAssetReserve, app.Address);InnerSet(ConfigAssetFreeze, Zero());InnerSet(ConfigAssetClawback, who);" +
				"InnerSet(Note, note);InnerSet(Sender, who);InnerSet(RekeyTo, who);InnerFee(0)"},
		{"itxn.AssetConfig{Clawback: who, Asset: 7, Fee: 0, Reserve: who, Manager: who, Freeze: Zero()}",
			"acfg;InnerSet(ConfigAssetClawback, who);InnerSet(ConfigAsset, 7);InnerFee(0);InnerSet(ConfigAssetReserve, who);InnerSet(ConfigAssetManager, who);InnerSet(ConfigAssetFreeze, Zero())"},
		{"itxn.AssetConfig{Asset: one + 3, Fee: itxn.DefaultFee()}", "acfg;InnerSet(ConfigAsset, one + 3);InnerDefaultFee()"},
	} {
		// Alone, and between other members of a group.
		kind, fields, _ := strings.Cut(tc[1], ";")
		pay := "itxn.Payment{Receiver: who, Amount: x, Fee: 0}"
		for _, form := range [][2]string{
			{"itxn.Submit(" + tc[0] + ")", "InnerBegin(" + kind + ");" + fields + ";InnerSubmit()"},
			{"itxn.Submit(" + pay + ", " + tc[0] + ", " + tc[0] + ")", "InnerBegin(pay);InnerSet(Receiver, who);InnerSet(Amount, x);InnerFee(0);InnerNext(" + kind + ");" + fields + ";InnerNext(" + kind + ");" + fields + ";InnerSubmit()"},
		} {
			for _, version := range avm.Versions {
				for _, plain := range []bool{false, true} {
					var code [2][]byte
					for i, body := range form {
						a, err := BuildWith("ok.go", []byte(inInner(steps.Replace(body))), Options{AVM: version, Plain: plain})
						if err != nil {
							t.Fatalf("%v\n%s", err, body)
						}
						code[i] = a.Files["approval.bin"]
					}
					if !bytes.Equal(code[0], code[1]) {
						t.Errorf("AVM %d, plain %v: %s is not\n%s", version, plain, form[0], form[1])
					}
				}
			}
		}
	}

	for _, tc := range []struct{ id, at, body string }{
		{"E_TYPE", "data, Fee", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: data, Fee: 0}"},
		{"E_TYPE", "[1]bytes", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: [1]bytes{data}, Fee: 0}"},
		{"E_TYPE", "[]uint64{", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []uint64{x}, Fee: 0}"},
		{"E_TYPE", "x}", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []bytes{data, x}, Fee: 0}"},
		{"E_TYPE", "who}", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []bytes{who}, Fee: 0}"},
		{"E_TYPE", "0: data", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []bytes{0: data}, Fee: 0}"},
		{"E_INNER", "ApplicationArgs: []bytes{note}", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []bytes{data}, ApplicationArgs: []bytes{note}, Fee: 0}"},
		{"E_INNER", "itxn.ApplicationCall", "itxn.ApplicationCall{ApplicationArgs: []bytes{data}, Fee: 0}"},
		{"E_INNER", "send(1)", "itxn.ApplicationCall{ApplicationID: x, ApplicationArgs: []bytes{Itob(send(1))}, Fee: 0}"},
		{"E_INNER", "itxn.KeyRegistration", "itxn.KeyRegistration{}"},
		{"E_INNER", "itxn.KeyRegistration", "itxn.KeyRegistration{Nonparticipation: true}"},
		{"E_INNER", "itxn.KeyRegistration", "itxn.KeyRegistration{VotePK: data, SelectionPK: data, VoteFirst: 1, VoteLast: 2, VoteKeyDilution: 3, Fee: 0}"},
		{"E_INNER", "itxn.KeyRegistration", "itxn.KeyRegistration{VoteLast: 0, Fee: 0}"},
		{"E_INNER", "Fee: 1", "itxn.KeyRegistration{Fee: 0, Fee: 1}"},
		{"E_TYPE", "note, Sel", "itxn.KeyRegistration{VotePK: note, SelectionPK: data, StateProofPK: data, VoteFirst: 1, VoteLast: 2, VoteKeyDilution: 3, Fee: 0}"},
		{"E_TYPE", "who, Sel", "itxn.KeyRegistration{VotePK: who, SelectionPK: data, StateProofPK: data, VoteFirst: 1, VoteLast: 2, VoteKeyDilution: 3, Fee: 0}"},
		{"E_TYPE", "1, Fee", "itxn.KeyRegistration{Nonparticipation: 1, Fee: 0}"},
		{"E_TYPE", "Amount", "itxn.KeyRegistration{Amount: 1, Fee: 0}"},
		{"E_TYPE", "0}", "itxn.KeyRegistration{0}"},
		{"E_INNER", "itxn.AssetConfig", "itxn.AssetConfig{Total: 1}"},
		{"E_INNER", "itxn.AssetConfig", "itxn.AssetConfig{Fee: 0}"},
		{"E_INNER", "itxn.AssetConfig", "itxn.AssetConfig{Name: data, Manager: who, Fee: 0}"},
		{"E_INNER", "itxn.AssetConfig", "itxn.AssetConfig{Asset: x, Manager: who, Fee: 0}"},
		{"E_INNER", "itxn.AssetConfig", "itxn.AssetConfig{Asset: x, Manager: who, Reserve: who, Clawback: who, Fee: 0}"},
		{"E_INNER", "Total: 1", "itxn.AssetConfig{Asset: x, Fee: 0, Total: 1}"},
		{"E_INNER", "URL:", "itxn.AssetConfig{URL: data, Asset: x, Manager: who, Reserve: who, Freeze: who, Clawback: who, Fee: 0}"},
		{"E_INNER", "Total: 2", "itxn.AssetConfig{Total: 1, Total: 2, Fee: 0}"},
		{"E_INNER", "0, Fee", "itxn.AssetConfig{Asset: 0, Fee: 0}"},
		{"E_INNER", "none, Fee", "itxn.AssetConfig{Asset: none, Fee: 0}"},
		{"E_INNER", "(3 - 3), Fee", "itxn.AssetConfig{Asset: (3 - 3), Fee: 0}"},
		{"E_TYPE", "on, Fee", "itxn.AssetConfig{Asset: on, Fee: 0}"},
		{"E_TYPE", "false, Fee", "itxn.AssetConfig{Asset: false, Fee: 0}"},
		{"E_TYPE", "ConfigAsset:", "itxn.AssetConfig{ConfigAsset: x, Fee: 0}"},
		{"E_TYPE", "Receiver:", "itxn.AssetConfig{Total: 1, Receiver: who, Fee: 0}"},
		{"E_TYPE", "x, Fee", "itxn.AssetConfig{Total: 1, DefaultFrozen: x, Fee: 0}"},
		{"E_TYPE", "x, Fee", "itxn.AssetConfig{Total: 1, Manager: x, Fee: 0}"},
		{"E_TYPE", "on, Fee", "itxn.AssetConfig{Total: on, Fee: 0}"},
		{"E_TYPE", "\"short\"", "itxn.AssetConfig{Total: 1, MetadataHash: \"short\", Fee: 0}"},
		{"E_TYPE", "itxn.AssetFreeze", "itxn.AssetFreeze{Fee: 0}"},
	} {
		src := inInner(steps.Replace("itxn.Submit(" + tc.body + ")"))
		want(t, tc.id, tc.at, src, strings.Index(src, "itxn.Submit("+tc.body)+len("itxn.Submit("))
	}
	// A literal is no value.
	src := inInner(steps.Replace("k := itxn.KeyRegistration{Fee: 0};_ = k"))
	want(t, "E_TYPE", "itxn.KeyRegistration", src, 0)
	const effects = "itxn.Submit(itxn.KeyRegistration{Fee: 0})\n"
	want(t, "E_READONLY", "itxn.Submit", head+"//tealgo:readonly\nfunc F() {\n"+effects+"}\n"+tail, 0)
	want(t, "E_CLEAR", "itxn.Submit", head+"//tealgo:method\nfunc F() {}\n//tealgo:clear\nfunc Clear() bool {\n"+effects+"return true\n}\n", 0)
}

// The check of the emitted code knows nothing about the source.
func TestCheckInner(t *testing.T) {
	for _, tc := range []struct {
		code string
		ok   bool
	}{
		{"itxn_begin;itxn_next;itxn_submit;gitxn 0 Fee;pop;pushint 1;return", true},
		{"txn Fee;bz a;itxn_begin;itxn_submit;b z;a:;itxn_begin;itxn_submit;z:;gitxn 0 Fee;return", true},
		{"itxn_begin;txn Fee;bz a;itxn_submit;pushint 1;return;a:;pushint 0;return", true},
		{"itxn_begin;callsub f;itxn_submit;pushint 1;return;f:;retsub", true},
		{"itxn_begin;l:;pushint 0;itxn_field Fee;txn Fee;bnz l;itxn_submit;pushint 1;return", true},
		{"itxn_submit;pushint 1;return", false},
		// A rejection can take its zero from the constant block.
		{"intcblock 7 0;itxn_begin;intc_1;return", true},
		{"intcblock 7 0;itxn_begin;intc_0;return", false},
		{"intcblock 7 1 2 3 4 0;itxn_begin;intc 5;return", true},
		{"itxn_begin;txn Fee;switch a;itxn_submit;pushint 1;return;a:;itxn_begin;err", false},
		{"itxn_next;err", false},
		{"pushint 0;itxn_field Fee;err", false},
		{"itxn_begin;itxn_begin;err", false},
		{"itxn_begin;pushint 1;return", false},
		{"txn Fee;bz a;itxn_begin;a:;itxn_submit;pushint 1;return", false},
		{"itxn_begin;l:;itxn_submit;txn Fee;bnz l;pushint 1;return", false},
		{"itxn_begin;callsub f;err;f:;callsub g;retsub;g:;itxn_begin;itxn_submit;retsub", false},
		{"callsub f;err;f:;itxn_begin;retsub", false},
		{"itxn_begin;itxn_submit;callsub f;gitxn 0 Fee;err;f:;itxn_begin;itxn_submit;retsub", false},
		{"gitxn 0 Fee;return", false},
		{"txn Fee;bz a;itxn_begin;itxn_submit;a:;gitxna 0 Logs 0;err", true},
	} {
		var code []avm.Ins
		for _, line := range strings.Split(tc.code, ";") {
			f := strings.Fields(line)
			if label, ok := strings.CutSuffix(line, ":"); ok {
				code = append(code, avm.Ins{Label: label})
			} else {
				code = append(code, avm.Ins{Op: f[0], Imm: f[1:]})
			}
		}
		if err := avm.CheckInner(code); (err == nil) != tc.ok {
			t.Errorf("%s: %v", tc.code, err)
		}
	}
}
