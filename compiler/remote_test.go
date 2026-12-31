package compiler

import (
	"bytes"
	"strings"
	"testing"
)

const remotes = `type Row struct { N uint64 }
type Peer interface {
	Sum(a uint64, b uint64) uint64
	Two(uint64) (uint64, bool)
	Row(r Row)
	Refer(who account, coin asset, target application)
	Paid(p pay, n uint64) uint64
	Any(txn, axfer)
	Config(a acfg)
	Ice(f afrz)
	Keys(k keyreg)
}
var kept = Global[uint64]("k")
func plain(n uint64) uint64 { return n }
func send(n uint64) uint64 { return Peer{ApplicationID: n, Fee: 0}.Sum(n, 1) }
`

// inRemote places statements in a method after the interface above.
func inRemote(body string) string {
	return head + remotes + "//tealgo:method\nfunc Run(x uint64, on bool, who address, data bytes) {\n" + body + "\n}\n" + tail
}

// P is the shortest legal literal of the interface.
var short = strings.NewReplacer("P{", "Peer{ApplicationID: x, Fee: 0", "PAY", "itxn.Payment{Receiver: who, Amount: 1, Fee: 0}",
	"MOVE", "itxn.AssetTransfer{Asset: x, Receiver: who, Amount: 1, Fee: 0}", ";", "\n")

func TestAcceptedRemote(t *testing.T) {
	for _, body := range []string{
		"x = P{}.Sum(x, 1)", "_ = (Peer{Fee: itxn.DefaultFee(), ApplicationID: x}).Sum(1, 2)", "n, ok := P{}.Two(x);x = n;on = ok",
		"P{}.Row(Row{N: 1})", "P{}.Refer(who, x, x)", "x = P{}.Paid(PAY, 1);x = InnerField(0, Amount) + InnerField(1, Fee)", "P{}.Any(PAY, MOVE);P{}.Any(MOVE, MOVE)",
		"P{}.Keys(itxn.KeyRegistration{Fee: 0});P{}.Config(itxn.AssetConfig{Asset: x, Fee: 0});P{}.Any(itxn.AssetConfig{Total: 1, Fee: 0}, MOVE);P{}.Any(itxn.KeyRegistration{Fee: 0}, MOVE)",
		"P{, Accounts: []address{who, who}, Assets: []uint64{}, Applications: []uint64{x}, Sender: who, Note: data, RekeyTo: who, OnCompletion: 1}.Row(Row{N: x})",
		"Peer{Fee: 0, ApprovalProgram: data, ClearStateProgram: data, ExtraProgramPages: 1, GlobalNumUint: 1, GlobalNumByteSlice: 1, LocalNumUint: 1, LocalNumByteSlice: 1}.Row(Row{N: x})",
		"Peer{Fee: 0, ApprovalProgramPages: []bytes{data, data}, ClearStateProgramPages: []bytes{data}}.Row(Row{N: x})",
		"P{, RejectVersion: plain(2)}.Row(Row{N: x})", "for i := range 3 {;P{}.Row(Row{N: i});}",
		"if on {;P{}.Row(Row{N: 1});} else {;P{}.Row(Row{N: 2});};x = InnerField(0, Fee)", "x = P{}.Sum(1, 2) + P{}.Sum(3, 4)", "if (P{}.Sum(1, 2) > 3) {;x = 1;}",
	} {
		if _, err := Build("ok.go", []byte(inRemote(short.Replace(body)))); err != nil {
			t.Errorf("%v\n%s", err, body)
		}
	}
}

func TestRejectRemote(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_INNER", "Peer{", "Peer{ApplicationID: x}.Row(Row{N: 1})"}, // no fee
		{"E_INNER", "Peer{", "Peer{Fee: 0}.Row(Row{N: 1})"},
		{"E_INNER", "Fee: 1", "P{, Fee: 1}.Row(Row{N: 1})"},
		{"E_INNER", "ApplicationID: 1", "P{, ApplicationID: 1}.Row(Row{N: 1})"},
		{"E_TYPE", "ApplicationArgs", "P{, ApplicationArgs: data}.Row(Row{N: 1})"},
		{"E_TYPE", "Amount", "P{, Amount: 1}.Row(Row{N: 1})"},
		{"E_TYPE", "x, 0}", "Peer{x, 0}.Row(Row{N: 1})"},
		{"E_TYPE", "who}", "P{, Accounts: who}.Row(Row{N: 1})"},
		{"E_TYPE", "[1]address", "P{, Accounts: [1]address{who}}.Row(Row{N: 1})"},
		{"E_TYPE", "[]uint64{x}", "P{, Accounts: []uint64{x}}.Row(Row{N: 1})"},
		{"E_TYPE", "x}}", "P{, Accounts: []address{who, x}}.Row(Row{N: 1})"},
		{"E_NAME", "Less(", "x = P{}.Less(1, 2)"},
		{"E_TYPE", "Peer{", "x = P{}.Sum(1)"},
		{"E_TYPE", "on)", "x = P{}.Sum(1, on)"},
		{"E_TYPE", "Peer{", "P{}.Sum(1, 2)"}, // the result is not used
		{"E_TYPE", "x = ", "x = P{}.Two(1)"},
		{"E_TYPE", "Peer{", "x = plain(P{}.Row(Row{N: 1}))"},
		{"E_TYPE", "x, x, x)", "P{}.Refer(x, x, x)"},
		{"E_TYPE", "who, x)", "P{}.Refer(who, who, x)"},
		{"E_TYPE", "x, 1)", "x = P{}.Paid(x, 1)"},
		{"E_TYPE", "itxn.AssetTransfer", "x = P{}.Paid(MOVE, 1)"},
		{"E_TYPE", "itxn.Payment", "P{}.Any(MOVE, PAY)"},
		{"E_TYPE", "x)", "P{}.Keys(x)"},
		{"E_TYPE", "itxn.Payment", "P{}.Keys(PAY)"},
		{"E_TYPE", "itxn.KeyRegistration", "P{}.Config(itxn.KeyRegistration{Fee: 0})"},
		{"E_ABI", "x)", "P{}.Ice(x)"},
		{"E_ABI", "itxn.AssetConfig", "P{}.Ice(itxn.AssetConfig{Asset: x, Fee: 0})"},
		{"E_TYPE", "ApplicationArgs", "P{, ApplicationArgs: []bytes{data}}.Row(Row{N: 1})"},
		{"E_INNER", "itxn.Payment", "x = P{}.Paid(itxn.Payment{Receiver: who, Amount: 1}, 1)"},
		{"E_TYPE", "Peer{", "x = P{}"},
		{"E_TYPE", "Peer)", "x = plain(Peer)"},
		// The flow rules of the builder.
		{"E_INNER", "Peer{ApplicationID: x, Fee: 0}.Sum(1, 2), 3", "x = P{}.Sum(P{}.Sum(1, 2), 3)"},
		{"E_INNER", "send(1)", "x = P{}.Sum(send(1), 3)"},
		{"E_INNER", "Peer{", "InnerBegin(pay);InnerFee(0);P{}.Row(Row{N: 1});InnerSubmit()"},
		{"E_INNER", "InnerSubmit()", "P{}.Row(Row{N: 1});InnerSubmit()"},
		{"E_INNER", "InnerField(1, Fee)", "x = P{}.Sum(1, 2);x = InnerField(1, Fee)"},
		{"E_INNER", "InnerField(0, Fee)", "x = send(1);x = InnerField(0, Fee)"},
		{"E_INNER", "InnerField(0, Fee)", "P{}.Row(Row{N: 1});x = P{}.Sum(InnerField(0, Fee), 1)"},
	} {
		src := inRemote(short.Replace(tc.body))
		want(t, tc.id, tc.at, src, strings.Index(src, "func Run"))
	}
	method := "//tealgo:method\nfunc Run(x uint64) {}\n"
	for _, tc := range []struct{ id, at, src string }{
		{"E_NAME", "run()", head + "type Peer interface { run() }\n" + method},
		{"E_SYNTAX", "Peer interface", head + "type Peer interface {}\n" + method},
		{"E_SYNTAX", "Peer[T uint64]", head + "type Peer[T uint64] interface { Run() }\n" + method},
		{"E_SYNTAX", "Other }", head + "type Other interface { Run() }\ntype Peer interface { Run(); Other }\n" + method},
		{"E_SYNTAX", "...uint64", head + "type Peer interface { Run(n ...uint64) }\n" + method},
		{"E_SYNTAX", "n uint64", head + "type Peer interface { Run() (n uint64) }\n" + method},
		{"E_SYNTAX", "*uint64", head + "type Peer interface { Run(n *uint64) }\n" + method},
		{"E_NAME", "Run()", head + "type Peer interface { Run(uint64); Run() }\n" + method},
		{"E_NAME", "Row", head + "type Peer interface { Run(Row) }\n" + method},
		{"E_NAME", "Peer struct", head + "type Peer interface { Run() }\ntype Peer struct { N uint64 }\n" + method},
		{"E_ABI", "Raw", head + "type Peer interface { Run(Raw[uint64]) }\n" + method},
		{"E_ABI", "biguint", head + "type Peer interface { Run(biguint) }\n" + method},
		{"E_ABI", "account", head + "type Peer interface { Run() account }\n" + method},
		{"E_DIRECTIVE", "//tealgo:method name=_1run", head + "type Peer interface { \n//tealgo:method name=_1run\n_1run() }\n" + method},
		{"E_ABI", "(pay", head + "type Peer interface { Run(pay" + strings.Repeat(", pay", 15) + ") }\n" + method},
		{"E_TYPE", "Peer) {}", head + "type Peer interface { Run() }\nfunc f(p Peer) {}\n" + method},
		{"E_DIRECTIVE", "//tealgo:method\n\tRun", head + "type Peer interface {\n\t//tealgo:method\n\tRun()\n}\n" + method},
		{"E_READONLY", "Peer{", head + remotes + "//tealgo:readonly\nfunc Run() { _ = Peer{ApplicationID: 1, Fee: 0}.Sum(1, 2) }\n"},
		{"E_READONLY", "send(1) }\n\n", head + remotes + "//tealgo:readonly\nfunc Run() { _ = send(1) }\n"},
	} {
		want(t, tc.id, tc.at, tc.src+tail, max(0, strings.Index(tc.src, "//tealgo:readonly")))
	}
	// A reference argument is one byte. Place zero of accounts and applications is taken.
	refer := func(kind string, n int) string {
		return strings.Replace(head, "//tealgo:app", "//tealgo:app extra=1", 1) + "type Peer interface { Take(" + strings.Repeat(kind+", ", n) + "uint64) }\n//tealgo:method\nfunc Run() { Peer{ApplicationID: 1, Fee: 0}.Take(" +
			strings.Repeat(map[string]string{"account": "txn.Sender", "asset": "7", "application": "7"}[kind]+", ", n) + "0) }\n" + tail
	}
	for kind, most := range map[string]int{"account": 255, "application": 255, "asset": 256} {
		mustBuild(t, refer(kind, most))
		_, err := Build("contract.go", []byte(refer(kind, most+1)))
		if err == nil || !strings.Contains(err.Error(), "E_INNER: ") || !strings.Contains(err.Error(), "is a place below 256") {
			t.Error(kind, err)
		}
	}
	clear := head + remotes + method + "//tealgo:clear\nfunc Clear() bool { return send(1) == 1 }\n"
	want(t, "E_CLEAR", "send(1) ==", clear, 0)
	sign := "//tealgo:lsig\npackage p\ntype Peer interface { Sum(uint64) }\n//tealgo:sign pay allow=rekey,close,fee\nfunc Run() bool {\nPeer{ApplicationID: 1, Fee: 0}.Sum(1)\nreturn true\n}\n"
	want(t, "E_TARGET", "Peer{", sign, 0)
}

func TestRejectEvent(t *testing.T) {
	event := func(name, body string) string {
		return head + "type " + name + " struct { N uint64 }\n//tealgo:method\nfunc Run(x uint64, rows [2]" + name + ") {\n" + body + "\n}\n" + tail
	}
	for _, tc := range []struct{ id, at, src string }{
		{"E_TYPE", "Emit(", event("Sold", "Emit()")},
		{"E_TYPE", "Emit(", event("Sold", "Emit(Sold{N: x}, Sold{N: x})")},
		{"E_TYPE", "x)", event("Sold", "Emit(x)")},
		{"E_TYPE", "rows)", event("Sold", "Emit(rows)")},
		{"E_TYPE", "x = ", event("Sold", "x = Emit(rows[0])")},
		{"E_ABI", "__{N", event("__", "Emit(__{N: x})")},
		{"E_ABI", "Vé{N", event("Vé", "Emit(Vé{N: x})")},
		// Found by search: both signatures hash to the same four bytes.
		{"E_ABI", "E16953{N", event("E3378", "Emit(E3378{N: x})\nEmit(E16953{N: x})") + "type E16953 struct { N uint64 }\n"},
		{"E_TARGET", "Emit(", "//tealgo:lsig\npackage p\ntype Sold struct { N uint64 }\n//tealgo:sign pay allow=rekey,close,fee\nfunc Run() bool {\nEmit(Sold{N: 1})\nreturn true\n}\n"},
	} {
		want(t, tc.id, tc.at, tc.src, 0)
	}
	mustBuild(t, event("E3378", "Emit(rows[1])"))
	mustBuild(t, event("E3378", "avm.Emit(rows[1])\nLog(\"\")"))
}

func TestEnsureBudget(t *testing.T) {
	source := func(body string) string {
		return head + "func help(n uint64) { EnsureBudget(n, AppAccount) }\nfunc pays() uint64 { return 1 }\n" +
			"//tealgo:method\nfunc Run(x uint64, on bool, who address) {\n" + body + "\n}\n" + tail
	}
	// The qualified names mean the same, also where a declaration hides the short ones.
	short := mustBuild(t, source("EnsureBudget(x, GroupCredit)")).Files["approval.bin"]
	if long := mustBuild(t, source("avm.EnsureBudget(x, avm.GroupCredit)")).Files["approval.bin"]; !bytes.Equal(short, long) {
		t.Errorf("%x and %x", short, long)
	}
	want(t, "E_TYPE", "AppAccount)", head+"const AppAccount uint64 = 1\n//tealgo:method\nfunc Run() { EnsureBudget(700, AppAccount) }\n"+tail, 0)
	mustBuild(t, source("GroupCredit := x\navm.EnsureBudget(GroupCredit, avm.GroupCredit)"))
	mustBuild(t, head+"const AppAccount uint64 = 700\n//tealgo:method\nfunc Run() { EnsureBudget(AppAccount, avm.AppAccount) }\n"+tail)
	mustBuild(t, source("EnsureBudget(2100, GroupCredit)\nif on { avm.EnsureBudget(x, AppAccount) }\nfor i := range 3 { help(i) }"))
	// Nothing raises the budget unless the source says so.
	for body, calls := range map[string]int{"Log(Itob(x))": 0, "EnsureBudget(x, GroupCredit)": 1} {
		a := mustBuild(t, strings.Replace(source(body), "EnsureBudget(n, AppAccount)", "", 1))
		if n := strings.Count(string(a.Files["approval.teal"]), "itxn_begin"); n != calls {
			t.Errorf("%s: %d inner transactions", body, n)
		}
	}
	for _, tc := range []struct{ id, at, body string }{
		{"E_TYPE", "EnsureBudget(", "EnsureBudget(700)"}, // the payer has no default
		{"E_TYPE", "1000)", "EnsureBudget(700, 1000)"},
		{"E_TYPE", "pays())", "EnsureBudget(700, pays())"},
		{"E_TYPE", "Any)", "EnsureBudget(700, Any)"},
		{"E_TYPE", "avm.Any)", "EnsureBudget(700, avm.Any)"},
		{"E_TYPE", "GroupCredit[1])", "EnsureBudget(700, GroupCredit[1])"},
		{"E_TYPE", "GroupCredit)", "GroupCredit := 0\nEnsureBudget(700, GroupCredit)"},
		{"E_TYPE", "AppAccount)", "AppAccount := who\nEnsureBudget(700, AppAccount)"},
		{"E_TYPE", "on, G", "EnsureBudget(on, GroupCredit)"},
		{"E_TYPE", "x = ", "x = EnsureBudget(700, GroupCredit)"},
		{"E_INNER", "EnsureBudget(", "InnerBegin(pay)\nInnerFee(0)\nEnsureBudget(700, GroupCredit)\nInnerSubmit()"},
		{"E_INNER", "help(", "InnerBegin(pay)\nInnerFee(0)\nhelp(700)\nInnerSubmit()"},
		// The results of an earlier group are gone.
		{"E_INNER", "InnerField", "InnerBegin(pay)\nInnerFee(0)\nInnerSubmit()\nEnsureBudget(700, GroupCredit)\nx = InnerField(0, Fee)"},
	} {
		src := source(tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, "func Run"))
	}
	use := "EnsureBudget(700, GroupCredit)"
	want(t, "E_READONLY", use, head+"//tealgo:readonly\nfunc Run() { "+use+" }\n"+tail, 0)
	want(t, "E_CLEAR", use, head+"//tealgo:method\nfunc Run() {}\n//tealgo:clear\nfunc Clear() bool {\n"+use+"\nreturn true\n}\n", 0)
	want(t, "E_TARGET", use, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=rekey,close,fee\nfunc Run() bool {\n"+use+"\nreturn true\n}\n", 0)
}
