package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

const callerTop = `//tealgo:app global=2,2 local=1,0
package p

type Pair struct { From, To address }
type Named struct {
	Name string
	Age  uint64
}

var owner = Global[address]("owner")
var n = Global[uint64]("n")
var mine = Local[uint64]("mine")
var funds = BoxMap[address, uint64]("f")
var named = BoxMap[address, Named]("a")
var pairs = BoxMap[address, Pair]("p")
var rows = BoxMap[uint64, uint64]("r")

//tealgo:bare create NoOp
func Create() { owner.Set(txn.Sender) }

func only() { Assert(txn.Sender == owner.Must(), "owner") }
func isOwner(who address) bool { return who == owner.Must() }
func same(who address) address { return who }
func larger(a, b uint64) uint64 { if a > b { return a }; return b }
func set(x uint64) { n.Set(x) }
func is(who address) bool {
	if who == owner.Must() {
		return true
	}
	return false
}
func send(to address) { itxn.Submit(itxn.Payment{Receiver: to, Amount: 1, Fee: 0}) }

`

// The manifest names what a method changes if none of its tests depends on the
// caller.
func TestUncheckedCaller(t *testing.T) {
	const inner, state = "builds an inner transaction", "writes state"
	for _, tc := range []struct{ mark, body, want string }{
		{"method", "n.Set(x)", state},
		{"method", "send(who)", inner},
		{"method", "send(txn.Sender)", inner},
		{"method", "rows.Set(x, x); send(who)", inner + "," + state},
		{"method", "Assert(x > 5); n.Set(x)", state},
		{"method", "Assert(who == owner.Must()); n.Set(x)", state}, // who is an argument
		{"method", "n.Set(larger(x, 2))", state},
		{"method", "_ = txn.Sender; n.Set(x)", state},
		{"method", "Log(AddressBytes(txn.Sender)); n.Set(x)", state},
		{"method", "last := funds.GetOr(who, 0); Assert(last >= x); funds.Set(who, last-x)", state},
		{"method", "Assert(Group(0).Receiver == app.Address); n.Set(x)", state},
		// Reading data of the caller is no test, if nothing depends on them.
		{"method", "held := funds.GetOr(txn.Sender, 0); Log(Itob(held)); n.Set(x)", state},
		{"method", "held, ok := funds[txn.Sender]; Log(Itob(held)); _ = ok; n.Set(x)", state},
		{"method", "last, ok := pairs[txn.Sender]; _ = last; _ = ok; n.Set(x)", state},
		{"method", "last, ok := named[txn.Sender]; _ = last; _ = ok; n.Set(x)", state}, // with a routine that checks the encoding
		{"method", "OtherBoxPut(7, Itob(x), Itob(x))", state},
		{"method", "if txn.Sender == owner.Must() { Log(\"hello\") }; n.Set(x)", state},
		{"method", "if funds.GetOr(txn.Sender, 0) == 0 { funds.Set(txn.Sender, 1) }; n.Set(x)", state},

		{"method", "only(); n.Set(x)", ""},
		{"method", "Assert(isOwner(txn.Sender)); n.Set(x)", ""},
		{"method", "Assert(isOwner(same(txn.Sender))); n.Set(x)", ""},
		{"method", "caller := txn.Sender; if caller != owner.Must() { Reject() }; n.Set(x)", ""},
		{"method", "ScratchPut(3, AddressBytes(txn.Sender)); Assert(CellBytes(ScratchRaw(3)) == AddressBytes(owner.Must())); n.Set(x)", ""},
		{"method", "Assert(Group(0).Sender == owner.Must()); n.Set(x)", ""},
		{"method", "Assert(app.CallerID == 7); n.Set(x)", ""},
		{"method", "Assert(VerifyEd25519Bare(Itob(x), Itob(x), AddressBytes(who))); n.Set(x)", ""},
		{"method", "held := funds.GetOr(txn.Sender, 0); Assert(held >= x); send(who)", ""},
		{"method", "n.Set(Balance(txn.Sender) - x)", ""},
		{"method", "_ = funds.Must(txn.Sender); n.Set(x)", ""}, // it has an entry
		{"method", "if txn.Sender == owner.Must() { n.Set(x) }", ""},
		{"method", "if txn.Sender == owner.Must() { set(x) }", ""},
		{"method", "if txn.Sender != owner.Must() { return }; n.Set(x)", ""},
		{"method", "if txn.Sender != owner.Must() { Assert(x < 5) }; n.Set(x)", ""},
		{"method", "ok := false; if txn.Sender == owner.Must() { ok = true }; Assert(ok); n.Set(x)", ""},
		{"method", "Assert(is(txn.Sender)); n.Set(x)", ""},
		{"method", "ok := false; for i := range 3 { if rows.GetOr(i, 0) == 0 && txn.Sender == who { ok = true } }; Assert(ok); n.Set(x)", ""},
		{"method", "mine.Set(txn.Sender, x)", ""},  // the data of the caller
		{"method", "funds.Set(txn.Sender, x)", ""}, // the same in a box
		{"method", "OtherBoxPut(7, AddressBytes(txn.Sender), Itob(x))", ""},
		{"method", "Log(Itob(x))", ""}, // changes nothing
		{"readonly", "_ = x", ""},

		{"method call UpdateApplication", "_ = x", "updates the application"},
		{"method call NoOp,DeleteApplication", "n.Set(x)", "deletes the application," + state},
		{"method call DeleteApplication", "only()", ""},
		{"method call DeleteApplication", "if txn.Sender != owner.Must() { Reject() }", ""},
		{"method call DeleteApplication", "if txn.Sender != owner.Must() { panic(\"no\") }", ""},
		{"method create OptIn", "n.Set(x)", ""},
	} {
		src := callerTop + "//tealgo:" + tc.mark + "\nfunc Run(x uint64, who address) {\n" + strings.NewReplacer("; ", "\n", "{ ", "{\n", " }", "\n}").Replace(tc.body) + "\n}\n" + tail
		for _, options := range []Options{{}, {Plain: true}} {
			a, err := BuildWith("p.go", []byte(src), options)
			if err != nil {
				t.Errorf("%s: %v", tc.body, err)
				break
			}
			if got := open(t, a)["run"]; got != tc.want {
				t.Errorf("%s, %s: got %q, want %q", tc.mark, tc.body, got, tc.want)
			}
		}
	}
	// A bare route has no name.
	a, err := Build("p.go", []byte(callerTop+"//tealgo:bare call DeleteApplication\nfunc End() {}\n"+tail))
	if err != nil {
		t.Fatal(err)
	}
	if got := open(t, a)[""]; got != "deletes the application" {
		t.Errorf("bare route: got %q", got)
	}
}

// open maps the names of methods to what they change for everybody.
func open(t *testing.T, a *Artifact) map[string]string {
	t.Helper()
	var m struct {
		Routes []struct {
			Signature       string
			UncheckedCaller []string
		}
	}
	if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	all := map[string]string{}
	for _, r := range m.Routes {
		if r.UncheckedCaller != nil {
			name, _, _ := strings.Cut(r.Signature, "(")
			all[name] = strings.Join(r.UncheckedCaller, ",")
		}
	}
	return all
}

// The examples of the documents are open where they are meant to be.
func TestUncheckedCallerExamples(t *testing.T) {
	for path, want := range map[string]string{
		"../stdlib/testdata/till.go": "map[]", "../stdlib/testdata/token.go": "map[]", "../stdlib/testdata/smartasa.go": "map[]", "../stdlib/testdata/smartvault.go": "map[]",
		"../examples/testdata/exchange.go": "map[join:writes state swap:builds an inner transaction,writes state]",
		"../examples/testdata/pledges.go":  "map[reward:writes state sweep:builds an inner transaction,writes state]",
	} {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprint(open(t, mustBuild(t, string(src)))); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
