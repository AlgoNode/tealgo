package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// caller is a stage with the contract shop deployed by the account shop.
type caller struct {
	*tasks
	app  uint64
	coin uint64 // an asset with 2 decimals
}

func newCounter(t *testing.T, version int) *caller {
	s := &caller{tasks: tasksOn(t, version)}
	source, err := os.ReadFile("testdata/shop.go")
	if err != nil {
		t.Fatal(err)
	}
	s.write(map[string]string{".algokit.toml": contractFile, "contracts/shop.go": string(source)})
	s.want(0, nil, nil, "compile", "--target-avm-version", fmt.Sprint(version))
	s.store("owner", s.owner)
	s.set("DEPLOYER_MNEMONIC", "")
	s.app = s.changes([]string{"shop created"}, "--deployer", "owner")[0]
	s.node.Pay(t, crypto.GetApplicationAddress(s.app), 20_000_000)
	tx, err := transaction.MakeAssetCreateTxn(s.owner.Address.String(), nil, s.params(), 100_000, 2, false, "", "", "", "", "COIN", "coin", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s.sent(s.owner, tx)
	info, err := s.node.Algod.AccountInformation(s.owner.Address.String()).Do(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.coin = info.CreatedAssets[0].Index
	return s
}

// call runs project call with the deployer owner, and checks its exit code, its
// texts and how many groups it sent.
func (s *caller) call(code, sent int, parts []string, args ...string) (out string) {
	s.Helper()
	return s.raw(code, sent, parts, append([]string{"--deployer", "owner"}, args...)...)
}

func (s *caller) raw(code, sent int, parts []string, args ...string) (out string) {
	s.Helper()
	s.gate.Sent()
	got, out, diag := s.input("", append([]string{"project", "call"}, args...)...)
	if n := s.gate.Sent(); got != code || n != sent {
		s.Errorf("call %q: exit code %d and %d groups, want %d and %d\n%s%s", args, got, n, code, sent, out, diag)
	}
	for _, part := range parts {
		if !strings.Contains(out+diag, part) {
			s.Errorf("call %q: no %q in\n%s%s", args, part, out, diag)
		}
	}
	return out
}

const offer = `{"Item": {"Name": "tea", "Price": %d, "Owner": "alice", "Code": "0x0102"}, "Sizes": [1, 2], "Open": %t}`

// TestCall is the use of every day: a deployed contract is called by the
// name of a method, and the command finds the rest.
func TestCall(t *testing.T) {
	versions(t, func(t *testing.T, version int) {
		s := newCounter(t, version)
		alice, bob := s.alice.Address.String(), s.bob.Address.String()
		item := `{"Name":"tea","Price":5,"Owner":"` + alice + `","Code":"0x0102"}`
		at := fmt.Sprintf("application %d on LocalNet, as %s (owner)", s.app, s.owner.Address)

		// A dry run changes nothing, the same call then does. The box is found.
		s.call(0, 0, []string{"put of shop, " + at, "fee     0.001 ALGO for 1 transaction\n", "result  " + item, "Nothing was sent."}, "--dry-run", "put", "7", fmt.Sprintf(offer, 5, true))
		s.call(1, 0, []string{"the call fails"}, "get", "7")
		s.call(0, 1, []string{`event   Stored {"ID":7,"Item":` + item + `}`, "log     0x707574\n", "result  " + item, "/transaction/"}, "put", "7", fmt.Sprintf(offer, 5, true))
		// The fields can also stand in a list.
		s.call(0, 1, []string{`event   Stored {"ID":8,`, "result  " + item}, "put", "8", `[["tea", 5, "`+alice+`", "b64:AQI="], [], true]`)

		// The texts of the errors come from the interface, and nothing is sent.
		s.call(1, 0, []string{"the call fails: the price is zero\n"}, "put", "7", fmt.Sprintf(offer, 0, true))
		s.call(1, 0, []string{"the call fails: the shop is closed (ERR:Closed)\n"}, "put", "7", fmt.Sprintf(offer, 5, false))

		// Payments and transfers in the order of the method.
		coin := fmt.Sprint(s.coin)
		s.call(0, 1, []string{"fee     0.002 ALGO for 2 transactions"}, "hold", coin)
		before, mine := s.node.Balance(t, crypto.GetApplicationAddress(s.app)), s.node.Balance(t, s.owner.Address)
		s.call(0, 1, []string{"before  2.500000 ALGO to ", "before  12.34 COIN (asset " + coin + ")", "fee     0.003 ALGO for 3 transactions", "result  [2500000,1234]"}, "buy", "--transfer", coin+"=12.34", "--pay", "2.5", "with thanks")
		if now := s.node.Balance(t, crypto.GetApplicationAddress(s.app)); now != before+2_500_000 {
			t.Errorf("the application got %d", now-before)
		}
		if now := s.node.Balance(t, s.owner.Address); now != mine-2_503_000 {
			t.Errorf("the caller paid %d", mine-now)
		}

		// Other accounts and inner transactions: the caller pays exactly the fees.
		to, _ := json.Marshal([]string{"alice", bob, s.node.Account(t, 1_000_000).Address.String()})
		before = s.node.Balance(t, s.owner.Address)
		s.call(0, 1, []string{"fee     0.004 ALGO for 4 transactions", "result  0"}, "share", string(to), "100000", coin)
		if now := s.node.Balance(t, s.owner.Address); now != before-4_000 {
			t.Errorf("the call cost %d", before-now)
		}
		var many []string
		for range 14 {
			many = append(many, s.node.Account(t, 1_000_000).Address.String())
		}
		to, _ = json.Marshal(many)
		// Fourteen holdings need the asset in two transactions.
		s.call(0, 1, []string{"fee     0.016 ALGO for 16 transactions"}, "share", string(to), "100000", coin)
		to, _ = json.Marshal(many[:7])
		s.call(0, 1, []string{"fee     0.008 ALGO for 8 transactions"}, "share", string(to), "100000", coin)
		// Boxes and local states need the application itself in the others.
		for _, who := range []string{"alice", "bob"} {
			s.call(0, 1, nil, "join", "3", "--opt-in", "--sender", who)
		}
		s.call(0, 1, []string{"fee     0.003 ALGO for 3 transactions", "result  [2,6]"}, "wide", "[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20]", `["alice","bob"]`, "0")
		s.call(0, 1, []string{"result  [2,6]"}, "wide", "[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20]", `["alice","bob"]`, "100")
		// All that an account can spend is enough for its call.
		poor := s.node.Account(t, 101_000)
		s.store("poor", poor)
		s.call(0, 1, nil, "work", "1", "--sender", "poor")
		s.call(1, 0, []string{"the call fails: "}, "work", "1", "--sender", "poor")
		s.node.Pay(t, poor.Address, 1_002_000)
		s.call(0, 1, []string{"result  1000000"}, "tip", "--pay", "1", "--sender", "poor")
		s.call(0, 1, []string{fmt.Sprintf(`result  ["%s",%d]`, bob, 100_002+s.app)}, "refs", "bob", coin, fmt.Sprint(s.app))

		// More budget, and a box larger than one reference lets a call write.
		s.call(0, 1, []string{"result  32"}, "work", "20")
		s.call(0, 1, []string{"transactions", "result  32"}, "work", "100")
		s.call(0, 0, []string{"result  32"}, "slow", "900")
		s.call(1, 0, []string{"transactions for its budget and its references, and a group has 16 at most"}, "work", "900")
		s.call(0, 1, []string{"fee     0.002 ALGO for 2 transactions"}, "fill", "20000")

		// Opt in and out, also without a method.
		s.call(2, 0, []string{"join needs --opt-in"}, "join", "3")
		s.call(0, 1, []string{"result  3"}, "join", "3", "--opt-in")
		s.call(2, 0, []string{"leave needs --close-out, which deletes the local state"}, "leave")
		s.call(0, 1, []string{"result  3"}, "leave", "--close-out")
		s.call(0, 1, []string{"result  3"}, "--sender", bob, "leave", "--close-out")
		s.call(0, 1, []string{"bare call of shop, application", "as " + bob + " (bob)"}, "--opt-in", "--sender", "bob")
		s.call(0, 1, []string{"result  1"}, "--sender", bob, "leave", "--close-out")
		s.call(0, 1, []string{"log     0x70696e67"})

		// The words of other types.
		s.call(0, 0, []string{`result  ["a","0x6869","0x01020304"]`}, "texts", `["a","b"]`, "true", "7", "str:hi", "0x01020304")
	})
}

// TestCallRead calls a readonly method of an account whose key nobody has here.
func TestCallRead(t *testing.T) {
	s := newCounter(t, 13)
	s.call(0, 1, nil, "put", "7", fmt.Sprintf(offer, 5, true))
	s.set("DEPLOYER_SENDER", s.owner.Address.String())
	balance := s.node.Balance(t, s.owner.Address)
	if out := s.raw(0, 0, []string{`result  {"Name":"tea"`}, "get", "7"); strings.Contains(out, "fee") || strings.Contains(out, "/transaction/") {
		t.Error(out)
	}
	s.raw(0, 0, []string{`result  {"Name":"tea"`}, "get", "7", "--sender", "bob")
	// Nobody needs a deployer for an application with a number.
	s.set("DEPLOYER_SENDER", "")
	s.raw(0, 0, []string{"as " + s.owner.Address.String(), `result  {"Name":"tea"`}, "get", "7", "--app-id", fmt.Sprint(s.app), "--ci")
	s.raw(1, 0, []string{"Mnemonic of ", "--ci asks for nothing"}, "work", "1", "--ci", "--app-id", fmt.Sprint(s.app), "--sender", s.node.Account(t, 200_000).Address.String())
	// The project file can name the deployer.
	s.write(map[string]string{".algokit.toml": contractFile + "[project.deploy]\ncommand = 'tealgokit project deploy --deployer owner'\n"})
	s.raw(0, 1, []string{"result  32", "The deployer is owner, from .algokit.toml"}, "work", "1")
	s.write(map[string]string{".algokit.toml": contractFile})
	s.set("DEPLOYER_SENDER", s.owner.Address.String())
	balance = s.node.Balance(t, s.owner.Address)
	s.raw(1, 0, []string{"missing DEPLOYER_MNEMONIC environment variable"}, "--ci", "work", "1")
	if now := s.node.Balance(t, s.owner.Address); now != balance {
		t.Error("it cost", balance-now)
	}
}

// TestCallJSON is the form for scripts: only JSON on the output, also for an
// error.
func TestCallJSON(t *testing.T) {
	s := newCounter(t, 14)
	type answer struct {
		Network, Contract, Method, Sender, Transaction, Error, Logged string
		Application, Fee, Transactions                                uint64
		Sent                                                          bool
		Result                                                        struct{ Name string }
		Events                                                        []struct {
			Name string
			Args struct{ ID uint64 }
		}
		Logs []string
	}
	read := func(code, sent int, args ...string) (a answer) {
		t.Helper()
		out := s.call(code, sent, nil, append(args, "--json")...)
		if err := json.Unmarshal([]byte(out), &a); err != nil {
			t.Fatal(err, out)
		}
		if a.Network != "localnet" || a.Contract != "shop" || a.Application != s.app || a.Sender != s.owner.Address.String() || a.Method != args[0] {
			t.Errorf("%q: %+v", args, a)
		}
		return a
	}
	a := read(0, 1, "put", "7", fmt.Sprintf(offer, 5, true))
	if !a.Sent || len(a.Transaction) != 52 || a.Fee != 1000 || a.Transactions != 1 || a.Result.Name != "tea" || len(a.Events) != 1 || a.Events[0].Name != "Stored" || a.Events[0].Args.ID != 7 || fmt.Sprint(a.Logs) != "[0x707574]" || a.Error != "" {
		t.Errorf("%+v", a)
	}
	if a := read(1, 0, "put", "7", fmt.Sprintf(offer, 5, false)); a.Sent || a.Transaction != "" || a.Error != "the call fails: the shop is closed (ERR:Closed)" || a.Logged != "ERR:Closed" {
		t.Errorf("%+v", a)
	}
	if a := read(0, 0, "put", "9", fmt.Sprintf(offer, 5, true), "--dry-run"); a.Sent || a.Result.Name != "tea" {
		t.Errorf("%+v", a)
	}
	if a := read(0, 0, "get", "7"); a.Sent || a.Result.Name != "tea" {
		t.Errorf("%+v", a)
	}
}

// TestCallWrong has what is refused before anything is sent.
func TestCallWrong(t *testing.T) {
	s := newCounter(t, 13)
	for _, c := range []struct {
		code int
		want string
		args []string
	}{
		{2, "There is no method nothing. shop has the methods\n", []string{"nothing"}},
		{2, "  put(id uint64, offer Offer ((string,uint64,address,byte[2]),uint64[],bool)) Item (string,uint64,address,byte[2])", []string{"nothing"}},
		{2, "create creates, changes or deletes the application. That is the work of project deploy", []string{"create"}},
		{2, "work takes 1 arguments and got 0. It is work(rounds uint64) uint64", []string{"work"}},
		{2, "Invalid value for 'rounds': \"many\" is no uint64", []string{"work", "many"}},
		{2, "Invalid value for 'rounds': \"1.5\" is no uint64", []string{"work", "1.5"}},
		{2, "Invalid value for 'rounds': \"18446744073709551616\" is no uint64", []string{"work", "18446744073709551616"}},
		{2, "Invalid value for 'offer': Item has no field Price", []string{"put", "1", `{"Item": {"Name": "x"}, "Sizes": [], "Open": true}`}},
		{2, "Invalid value for 'offer': Offer has only the fields Item, Sizes, Open", []string{"put", "1", strings.Replace(fmt.Sprintf(offer, 1, true), `"Open"`, `"Shut": 1, "Open"`, 1)}},
		{2, "Invalid value for 'to': nobody is no address and no alias", []string{"share", `["nobody"]`, "1", "1"}},
		{2, "Invalid value for 'data': \"hi\" does not say how to read it as bytes", []string{"texts", `[]`, "true", "7", "hi", "0x01020304"}},
		{2, "Invalid value for 'key'", []string{"texts", `[]`, "true", "7", "0x", "0x0102"}},
		{2, "work takes no --opt-in and no --close-out", []string{"work", "1", "--opt-in"}},
		{2, "exclude each other", []string{"work", "1", "--opt-in", "--close-out"}},
		{2, "work takes no such transaction, so 5 would be lost", []string{"work", "1", "--pay", "5"}},
		{2, "buy takes the transaction payment. Say --pay.", []string{"buy", "x"}},
		{2, "buy takes the transaction coins. Say --transfer.", []string{"buy", "x", "--pay", "1"}},
		{2, "'0.0000001' is no amount with 6 decimals at most", []string{"buy", "x", "--pay", "0.0000001"}},
		{2, "'1e3' is no amount", []string{"buy", "x", "--pay", "1e3"}},
		{2, "'-1' is no amount", []string{"buy", "x", "--pay=-1"}},
		{2, "is not ASSET=AMOUNT", []string{"buy", "x", "--pay", "1", "--transfer", "COIN=1"}},
		{2, "'1.234' is no amount with 2 decimals at most", []string{"buy", "x", "--pay", "1", "--transfer", fmt.Sprintf("%d=1.234", s.coin)}},
		{1, "there is no asset 999999", []string{"buy", "x", "--pay", "1", "--transfer", "999999=1"}},
		{1, "there is no build of a contract named other", []string{"--contract", "other", "work", "1"}},
		{1, "cannot read the application 999999", []string{"--app-id", "999999", "work", "1"}},
		{1, "no such file: ", []string{"-n", "other", "work", "1"}},
		{2, "unknown flag: --rekey-to", []string{"--rekey-to", "bob", "work", "1"}},
	} {
		s.call(c.code, 0, []string{c.want}, c.args...)
	}
	s.raw(1, 0, []string{s.alice.Address.String() + " has not deployed shop to LocalNet", "--app-id"}, "--deployer", "alice", "work", "1")

	// A program that this one calls logs its code too.
	deployed, _ := s.deploy(0, nil, "--deployer", "alice")
	other := made.FindStringSubmatch(deployed)[2]
	s.call(1, 0, []string{"inner tx", "(ERR:Closed)"}, "ask", other)
	s.raw(0, 1, []string{"application " + other + " on LocalNet"}, "--deployer", "alice", "work", "1")

	// Another program than the build, and two contracts.
	s.node.Pay(t, s.owner.Address, 1_000_000)
	s.write(map[string]string{"contracts/vault.go": vault{name: "vault"}.source()})
	s.compile(5)
	s.call(2, 0, []string{"The project has the contracts shop, vault. Name one with --contract."}, "work", "1")
	id := fmt.Sprint(s.changes([]string{"vault created"}, "--deployer", "owner", "--", "vault")[0])
	s.call(0, 1, []string{"result  32"}, "--contract", "shop", "work", "1")
	s.call(1, 0, []string{"warning: application " + id + " runs another program than the build in ", "the call fails: transaction "}, "--contract", "shop", "--app-id", id, "work", "1")
}

// TestCallRekeyed signs with the key that an account was rekeyed to.
func TestCallRekeyed(t *testing.T) {
	s := newCounter(t, 13)
	s.sent(s.bob, s.pay(s.bob, s.bob.Address, 0, func(tx *types.Transaction) { tx.RekeyTo = s.alice.Address }))
	s.call(0, 1, []string{"signs for it", "result  32"}, "--sender", "bob", "work", "100")
}

// TestCallMainNet never leaves this machine: a gate says that it is MainNet and
// takes no transaction. Its simulation is that of the local network.
func TestCallMainNet(t *testing.T) {
	s := newCounter(t, 13)
	args := []string{"--app-id", fmt.Sprint(s.app), "buy", "x", "--pay", "2", "--transfer", fmt.Sprint(s.coin) + "=1"}
	s.call(0, 1, nil, "hold", fmt.Sprint(s.coin))
	s.call(0, 0, nil, append(args, "--dry-run")...)
	s.gate.Pretend("mainnet")
	args = append(args, "-n", "mainnet")
	s.call(0, 0, []string{"on MainNet", "Nothing was sent."}, append(args, "--dry-run")...)
	question := []string{"Send this to MainNet?", "2.000000 ALGO to ", "1.00 COIN", "call application " + fmt.Sprint(s.app)}
	s.call(1, 0, append(question, "nobody could answer", "--yes"), args...)
	s.call(1, 0, append(question, "nobody could answer"), append(args, "--json")...)
	code, seen := s.screen([]answer{{"MainNet?", typed("n")}}, append([]string{"project", "call", "--deployer", "owner"}, args...)...)
	if code != 1 || s.gate.Sent() != 0 || !strings.Contains(seen, "nothing was done") {
		t.Error(code, seen)
	}
	s.call(1, 1, []string{"this is a test, not mainnet"}, append(args, "--yes")...)
	s.call(1, 0, []string{"is mainnet and not localnet"}, append(args, "-n", "localnet", "--yes")...)
	s.hidden("the requests", s.gate.Log())
}
