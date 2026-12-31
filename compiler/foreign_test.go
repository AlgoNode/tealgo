package compiler

import (
	"encoding/json"
	"strings"
	"testing"
)

// The manifest names the separate reference lists that a method reads, because
// they are empty in a call with an access list.
func TestForeignArrays(t *testing.T) {
	route := func(source, method string) string {
		t.Helper()
		var m struct {
			Routes []struct {
				Signature     string
				ForeignArrays []string
			}
		}
		if err := json.Unmarshal(mustBuild(t, source).Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		for _, r := range m.Routes {
			if name, _, _ := strings.Cut(r.Signature, "("); name == method {
				return strings.Join(r.ForeignArrays, ",")
			}
		}
		t.Fatal("no method", method)
		return ""
	}
	const top = "//tealgo:app\npackage p\n\nfunc first() address { return Group(txn.GroupIndex).Accounts[1] }\n\n//tealgo:bare create NoOp\nfunc Create() {}\n\n"
	for _, tc := range []struct{ inputs, body, want string }{
		{"who account", "_ = Balance(Account(who))", "Accounts"},
		{"who account, id application, coin asset", "_ = Account(who); _ = ApplicationID(id); _ = AssetID(coin)", "Accounts,Applications,Assets"},
		{"who address, id uint64", "_ = Balance(who); _ = id", ""},
		{"", "Log(AddressBytes(first()))", "Accounts"}, // in a helper
		{"i uint64", "Log(Itob(Group(txn.GroupIndex).Assets[i]))", "Assets"},
		{"", "Log(Itob(Group(txn.GroupIndex).Assets[0]))", "Assets"},
		{"", "Log(Itob(Group(txn.GroupIndex).NumApplications))", "Applications"},
		{"", "Log(Itob(Group(0).NumAccounts))", "Accounts"},
		{"", "Log(AddressBytes(Group(txn.GroupIndex).Accounts[0]))", ""}, // the sender
		{"", "Log(Itob(Group(txn.GroupIndex).Applications[0]))", ""},     // the called application
		{"", "itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: 1, Fee: 0})", ""},
	} {
		source := top + "//tealgo:method\nfunc Run(" + tc.inputs + ") {\n" + strings.ReplaceAll(tc.body, "; ", "\n") + "\n}\n\n" +
			"//tealgo:method\nfunc Other() {}\n" + tail
		if got := route(source, "run"); got != tc.want {
			t.Errorf("%s, %s: got %q, want %q", tc.inputs, tc.body, got, tc.want)
		}
		if got := route(source, "other"); got != "" {
			t.Errorf("%s: the other method has %q", tc.body, got)
		}
	}
	// The code of a method is not known with a manual router.
	manual := "//tealgo:app\npackage p\n\n//tealgo:router\n//tealgo:wire call NoOp run(account,(uint64,uint64),asset)uint64\n//tealgo:wire call NoOp other((uint64,address))void\nfunc Router() bool { return true }\n" + tail
	if got := route(manual, "run"); got != "Accounts,Assets" {
		t.Errorf("manual router: got %q", got)
	}
	if got := route(manual, "other"); got != "" {
		t.Errorf("manual router: the other method has %q", got)
	}
}
