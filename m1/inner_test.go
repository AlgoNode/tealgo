//go:build goavm_m0

package logic

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	avm "github.com/algorand/go-algorand/data/transactions/logic"
	"github.com/algorand/go-algorand/ledger/simulation"
	"github.com/algorand/go-algorand/protocol"
)

// inners checks the inner transactions of one member: type, main operand and fee.
func inners(t *testing.T, r simulation.TxnGroupResult, at int, want ...string) []tx.SignedTxnWithAD {
	t.Helper()
	var got []string
	list := r.Txns[at].Txn.EvalDelta.InnerTxns
	for _, i := range list {
		a := i.Txn
		got = append(got, fmt.Sprintf("%s %d fee %d", a.Type, a.Amount.Raw+a.AssetAmount+uint64(a.ApplicationID), a.Fee.Raw))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("inner %q, want %q", got, want)
	}
	return list
}

func (w *world) micros(a basics.Address) uint64 { return w.account(a).MicroAlgos.Raw }

// innerWorld opens the hand-written contract with ten Algos.
func innerWorld(t *testing.T, use func(w *world, c *compiled, call func(sig string, fee uint64, args ...[]byte) tx.Transaction)) {
	fixture(t, "inner", func(w *world, c *compiled) {
		create := w.create(1, 1, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		w.must("fund", w.pay(0, 10_000_000))
		use(w, c, func(sig string, fee uint64, args ...[]byte) tx.Transaction {
			a := w.app(1, method(sig), args...)
			a.Fee.Raw = fee
			a.Accounts = []basics.Address{w.addrs[7]}
			return a
		})
	})
}

func returnedID(r simulation.TxnGroupResult) uint64 {
	list := logs(r)
	return binary.BigEndian.Uint64([]byte(list[len(list)-1][4:]))
}

func TestM1InnerAssets(t *testing.T) {
	innerWorld(t, func(w *world, c *compiled, call func(string, uint64, ...[]byte) tx.Transaction) {
		self, who := w.id.Address(), w.addrs[7]
		coin := w.must("mint", w.mint(0, "other")).Txns[0].Txn.ApplyData.ConfigAsset
		given := func(a tx.Transaction, ids ...basics.AssetIndex) tx.Transaction { a.ForeignAssets = ids; return a }

		// The default fee comes from the contract, unless the call paid more.
		join := given(call("join(uint64)void", 1000, word(uint64(coin))), coin)
		before := w.micros(self)
		w.ends(c, "trap", "Asset: id", call("join(uint64)void", 1000, word(uint64(coin)+9)))
		inners(t, w.ends(c, "approve", "", join), 0, "axfer 0 fee 1000")
		if _, in := w.account(self).Assets[coin]; !in || before-w.micros(self) != 1000 {
			t.Fatal("not joined")
		}

		// Life of an asset that the contract creates.
		made := w.ends(c, "approve", "", call("mint(string,uint64)uint64", 2000, encode(t, "string", "gold"), word(500)))
		id := basics.AssetIndex(returnedID(made))
		if a := inners(t, made, 0, "acfg 0 fee 0")[0]; a.ConfigAsset != id || w.account(self).AssetParams[id].AssetName != "gold" || w.account(self).Assets[id].Amount != 500 {
			t.Fatal("not minted")
		}
		w.must("join", w.move(7, 7, id, 0))
		both := func(amount, fee uint64) tx.Transaction {
			return given(call("both(address,uint64,uint64)void", fee, who[:], word(amount), word(uint64(id))), id)
		}
		start := w.micros(who)
		list := inners(t, w.ends(c, "approve", "", both(1234, 3000)), 0, "pay 1234 fee 0", "axfer 1 fee 0")
		if list[0].Txn.Group.IsZero() || list[0].Txn.Group != list[1].Txn.Group || w.micros(who)-start != 1234 || w.account(who).Assets[id].Amount != 1 {
			t.Fatal("not one paid group")
		}
		freeze := func(on byte) tx.Transaction {
			return given(call("freeze(uint64,address,bool)void", 2000, word(uint64(id)), who[:], []byte{on}), id)
		}
		inners(t, w.ends(c, "approve", "", freeze(0x80)), 0, "afrz 0 fee 0")
		if !w.account(who).Assets[id].Frozen {
			t.Fatal("not frozen")
		}
		// The second member fails, so the first one is undone as well.
		start = w.micros(who)
		w.ends(c, "trap", "itxn.Submit(\n\t\titxn.Payment{Receiver: who, Amount: amount, Fee: 0},\n\t\titxn.AssetTransfer{Asset: id, Receiver: who, Amount: 1, Fee: 0},\n\t)", both(5, 3000))
		w.ends(c, "approve", "", freeze(0))
		if w.account(who).Assets[id].Frozen || w.micros(who) != start {
			t.Fatal("not undone")
		}
		manage := func(next basics.Address, destroy byte) tx.Transaction {
			return given(call("manage(uint64,address,bool)void", 3000, word(uint64(id)), next[:], []byte{destroy}), id)
		}
		w.ends(c, "trap", "InnerSubmit()", manage(self, 0x80)) // one unit is still outside
		w.must("give back", w.move(7, 4, coin, 0), func() tx.Transaction { a := w.move(7, 0, id, 1); a.AssetReceiver = self; return a }())
		inners(t, w.ends(c, "approve", "", manage(self, 0x80)), 0, "acfg 0 fee 0", "pay 0 fee 0")
		if _, there := w.account(self).AssetParams[id]; there {
			t.Fatal("not destroyed")
		}
		id = basics.AssetIndex(returnedID(w.ends(c, "approve", "", call("mint(string,uint64)uint64", 2000, encode(t, "string", ""), word(1)))))
		inners(t, w.ends(c, "approve", "", manage(who, 0)), 0, "acfg 0 fee 0")
		if p := w.account(self).AssetParams[id]; p.Manager != who || !p.Freeze.IsZero() {
			t.Fatal("manager not changed")
		}
		w.ends(c, "trap", "InnerSubmit()", manage(who, 0))
	})
}

func TestM1InnerFees(t *testing.T) {
	innerWorld(t, func(w *world, c *compiled, call func(string, uint64, ...[]byte) tx.Transaction) {
		who := w.addrs[7]
		for _, tc := range []struct {
			outer, chosen, fee uint64
			first, second      uint64
			ok                 bool
		}{
			// Default fees fill what the group still lacks after the credit.
			{1000, 0, 0, 1000, 1000, true}, {1400, 0, 0, 600, 1000, true}, {2000, 0, 0, 0, 1000, true}, {3000, 0, 0, 0, 0, true},
			// A chosen zero stays zero and the next member pays for both.
			{1000, 1, 0, 0, 2000, true}, {2000, 1, 0, 0, 1000, true}, {3000, 1, 0, 0, 0, true},
			{1000, 1, 700, 700, 1300, true}, {1000, 1, 2000, 2000, 0, true}, {1000, 1, 5000, 5000, 0, true}, {9000, 1, 5, 5, 0, true},
			{1000, 1, top, 0, 0, false},
		} {
			before := w.upcoming(w.id.Address()).MicroAlgos.Raw // with rewards
			a := call("fees(address,bool,uint64)(uint64,uint64)", tc.outer, who[:], []byte{byte(tc.chosen << 7)}, word(tc.fee))
			if !tc.ok {
				w.ends(c, "trap", "InnerSubmit()", a)
				continue
			}
			r := w.ends(c, "approve", "", a)
			inners(t, r, 0, fmt.Sprintf("pay 0 fee %d", tc.first), fmt.Sprintf("pay 0 fee %d", tc.second))
			sameLogs(t, r, ret(t, "(uint64,uint64)", []any{tc.first, tc.second}))
			if before-w.micros(w.id.Address()) != tc.first+tc.second {
				t.Fatal("fee not paid by the contract", tc, before-w.micros(w.id.Address()))
			}
		}
		// Explicit zero never takes money, so the caller has to add enough.
		chain := func(fee, last uint64) tx.Transaction {
			return call("chain(address,uint64)void", fee, who[:], word(last))
		}
		w.ends(c, "trap", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 5, Fee: 0})", chain(1999, 1))
		w.ends(c, "trap", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 6, Fee: 0}, itxn.Payment{Receiver: who, Amount: last, Fee: 0})", chain(3999, 1))
		w.ends(c, "trap", "itxn.Submit(itxn.Payment{Receiver: who, Amount: 6, Fee: 0}, itxn.Payment{Receiver: who, Amount: last, Fee: 0})", chain(4000, 1<<60))
		w.holds(map[string]basics.TealValue{}) // the write before the failure is gone
		start := w.micros(who)
		inners(t, w.ends(c, "approve", "", chain(4000, 1)), 0, "pay 5 fee 0", "pay 6 fee 0", "pay 1 fee 0")
		if w.micros(who)-start != 12 {
			t.Fatal("not paid")
		}
		w.holds(map[string]basics.TealValue{"kids": u(99)})
	})
}

func TestM1InnerGroups(t *testing.T) {
	innerWorld(t, func(w *world, c *compiled, call func(string, uint64, ...[]byte) tx.Transaction) {
		who := w.addrs[7]
		for _, amounts := range [][4]uint64{{0, 0, 0, 0}, {1, 2, 3, 4}, {5, 0, 0, 6}, {0, 7, 0, 0}} {
			for stop := range uint64(5) {
				want := []string{"pay 1 fee 0"}
				for i, n := range amounts {
					if uint64(i) < stop && n != 0 {
						want = append(want, fmt.Sprintf("pay %d fee 0", n))
					}
				}
				want = append(want, "pay 7 fee 0", "pay 8 fee 0")
				r := w.ends(c, "approve", "", call("spread(address,uint64[4],uint64)(uint64,uint64)", 9000, who[:], encode(t, "uint64[4]", amounts[:]), word(stop)))
				list := inners(t, r, 0, want...)
				for i, a := range list { // one group, then two single payments
					if in := len(want) > 3 && i < len(want)-2; a.Txn.Group.IsZero() == in || a.Txn.Receiver != who || in && a.Txn.Group != list[0].Txn.Group {
						t.Fatal("wrong group", i)
					}
				}
				sameLogs(t, r, ret(t, "(uint64,uint64)", []any{uint64(1), uint64(8)}))
			}
		}
		for n := range uint64(16) {
			if r := w.ends(c, "approve", "", call("crowd(uint64)void", 17000, word(n))); len(r.Txns[0].Txn.EvalDelta.InnerTxns) != int(n)+1 {
				t.Fatal("wrong size")
			}
		}
		w.ends(c, "trap", "InnerNext(pay)", call("crowd(uint64)void", 30000, word(16)))
		r := w.ends(c, "approve", "", call("fixed(address)uint64", 8000, who[:]))
		inners(t, r, 0, "pay 0 fee 0", "pay 0 fee 0", "pay 1 fee 0", "pay 10 fee 0", "pay 11 fee 0", "pay 20 fee 0", "pay 21 fee 0")
		sameLogs(t, r, ret(t, "uint64", uint64(21)))

		coin := w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
		either := func(kind uint64) tx.Transaction {
			a := call("either(uint64,uint64,address)byte[]", 3000, word(kind), word(uint64(coin)), who[:])
			a.ForeignAssets = []basics.AssetIndex{coin}
			return a
		}
		r = w.ends(c, "approve", "", either(1))
		inners(t, r, 0, "pay 0 fee 0", "keyreg 0 fee 0")
		sameLogs(t, r, ret(t, "string", "paykeyreg"))
		w.ends(c, "trap", "InnerSubmit()", either(4)) // neither side holds the asset
		w.ends(c, "false", "", either(2))

		quit := func(on byte) tx.Transaction { return call("quit(bool)void", 2000, []byte{on}) }
		w.ends(c, "false", "", quit(0x80))
		inners(t, w.ends(c, "approve", "", quit(0)), 0, "pay 0 fee 0")

		// Operands come right before their step, in written order.
		order := func(who basics.Address, late byte) tx.Transaction {
			return call("order(address,bool)void", 2000, who[:], []byte{late})
		}
		sameLogs(t, w.ends(c, "approve", "", order(who, 0x80)), string(word(0)), string(word(1)), string(word(2)))
		for _, tc := range []struct {
			who  basics.Address
			late byte
			site string
			logs int
		}{{w.addrs[8], 0x80, "Receiver: who", 2}, {w.addrs[8], 0, "InnerSet(XferAsset, mark(4))", 2}} {
			if r := w.ends(c, "trap", tc.site, order(tc.who, tc.late)); len(logs(r)) != tc.logs {
				t.Fatal("logs before the failure", len(logs(r)))
			}
		}
	})
}

func TestM1InnerApps(t *testing.T) {
	innerWorld(t, func(w *world, c *compiled, call func(string, uint64, ...[]byte) tx.Transaction) {
		self := w.id.Address()
		data := func(b []byte) []byte { return encode(t, "string", string(b)) }
		deploy := func(approval []byte, filler uint64) tx.Transaction {
			return call("deploy(byte[],byte[],uint64,uint64)uint64", 2000, data(approval), data(teal(t, version, "int 1")), word(filler), word(77))
		}
		child := teal(t, version, "txna ApplicationArgs 0\nlog\nint 1\nreturn")
		for filler := range uint64(4) {
			r := w.ends(c, "approve", "", deploy(child, filler))
			id := basics.AppIndex(returnedID(r))
			a := inners(t, r, 0, "appl 0 fee 0")[0]
			params := w.account(self).AppParams[id]
			if a.ApplicationID != id || !bytes.Equal(params.ApprovalProgram, append(slices.Clone(child), make([]byte, 2000*filler)...)) || params.ExtraProgramPages != 3 || params.GlobalStateSchema.NumUint != 2 {
				t.Fatal("wrong child")
			}
			w.holds(map[string]basics.TealValue{"kids": u(filler + 1), "note": s(string(word(77)) + string(word(77)))})
		}
		w.ends(c, "trap", "one log", deploy(teal(t, version, "int 1"), 0))
		w.ends(c, "trap", "InnerSubmit()", deploy(teal(t, version, "int 0"), 0))
		w.ends(c, "trap", "InnerSubmit()", deploy(teal(t, 5, "int 1"), 0)) // below the inner minimum
		w.ends(c, "trap", "InnerSubmit()", deploy(nil, 0))
	})
}

// A strict answer, a short one, a rejection and a trap of the called app.
func TestM1InnerCalls(t *testing.T) {
	innerWorld(t, func(w *world, c *compiled, call func(string, uint64, ...[]byte) tx.Transaction) {
		self, who := w.id.Address(), w.addrs[7]
		kid := w.deploy(`txn ApplicationID
bz ok
txn OnCompletion
bnz ok
txna ApplicationArgs 0
btoi
switch answer short no
err
answer:
byte 0x151f7c75
txn NumAppArgs
itob
concat
log
ok:
int 1
return
short:
byte 0x151f7c7501
log
int 1
return
no:
int 0
return`, 0)
		ask := func(args ...any) tx.Transaction {
			a := call("call(uint64,byte[][],address)uint64", 2000, word(uint64(kid)), encode(t, "byte[][]", args), who[:])
			a.ForeignApps = []basics.AppIndex{kid}
			return a
		}
		r := w.ends(c, "approve", "", ask(word(0)))
		inners(t, r, 0, fmt.Sprintf("appl %d fee 0", kid))
		sameLogs(t, r, ret(t, "uint64", uint64(1)))
		many := make([]any, 16)
		for i := range many {
			many[i] = word(0)
		}
		sameLogs(t, w.ends(c, "approve", "", w.pooled(ask(many...), 12)...), ret(t, "uint64", uint64(16)))
		w.ends(c, "trap", "Decode[uint64](Extract(log, 4, len(log)-4))", ask(word(1)))
		for how := range uint64(2) { // the called app returns false or traps
			r := w.ends(c, "trap", "InnerSubmit()", ask(word(how+2)))
			if fmt.Sprint(r.FailedAt) != "[0 0]" {
				t.Fatal("failure outside the called app", r.FailedAt)
			}
		}
		w.ends(c, "trap", "InnerSet(ApplicationID, id)", func() tx.Transaction { a := ask(word(0)); a.ForeignApps = nil; return a }())
		loop := ask(word(0))
		loop.ApplicationArgs[1] = word(uint64(w.id))
		w.ends(c, "trap", "InnerSubmit()", loop) // no call to itself

		// Join, update and delete an app that the contract created.
		owned := func(approval string) []byte { return encode(t, "string", string(teal(t, version, approval))) }
		none, next := encode(t, "string", ""), "int 1\nreturn"
		made := w.ends(c, "approve", "", call("deploy(byte[],byte[],uint64,uint64)uint64", 2000, owned("txn OnCompletion\nbnz ok\ntxna ApplicationArgs 0\nlog\nok:\nint 1"), owned("int 1"), word(0), word(1)))
		id := basics.AppIndex(returnedID(made))
		update := func(action uint64, approval, exit []byte) tx.Transaction {
			a := call("update(uint64,uint64,byte[],byte[])void", 2000, word(uint64(id)), word(action), approval, exit)
			a.ForeignApps = []basics.AppIndex{id}
			return a
		}
		w.ends(c, "approve", "", update(1, none, none))
		if _, in := w.account(self).AppLocalStates[id]; !in {
			t.Fatal("not opted in")
		}
		w.ends(c, "trap", "InnerSubmit()", update(4, none, none)) // an update needs programs
		w.ends(c, "approve", "", update(4, owned(next), owned("int 1")))
		if !bytes.Equal(w.account(self).AppParams[id].ApprovalProgram, teal(t, version, next)) {
			t.Fatal("not updated")
		}
		w.ends(c, "trap", "InnerSet(OnCompletion, action)", update(6, none, none))
		w.ends(c, "approve", "", update(5, none, none))
		if _, there := w.account(self).AppParams[id]; there {
			t.Fatal("not deleted")
		}
	})
}

func TestM1InnerDepth(t *testing.T) {
	innerWorld(t, func(w *world, c *compiled, call func(string, uint64, ...[]byte) tx.Transaction) {
		ids := []any{}
		var apps []basics.AppIndex
		for range 9 {
			a := w.create(1, 1, 0, 0, "")
			a.ExtraProgramPages = 1
			id := w.must("copy", a).Txns[0].Txn.ApplyData.ApplicationID
			fund := w.pay(0, 1_000_000)
			fund.Receiver = id.Address()
			w.must("fund copy", fund)
			ids, apps = append(ids, uint64(id)), append(apps, id)
		}
		dive := func(end uint64) []tx.Transaction { // two members share the references
			other := w.app(2, "")
			other.ForeignApps = apps[:8]
			a := call("dive(uint64[9],uint64,uint64)uint64", 1000*(end+1), encode(t, "uint64[9]", ids), word(0), word(end))
			a.Accounts, a.ForeignApps = nil, apps[8:]
			return []tx.Transaction{other, a}
		}
		for end := range uint64(9) {
			logged(t, w.ends(c, "approve", "", dive(end)...), 1, ret(t, "uint64", end))
		}
		w.ends(c, "trap", "InnerSubmit()", dive(9)...)
	})
}

// Every settable field from the instruction table, set from a record and read
// back in the contract. The ledger's own record of the inner transaction must
// equal the one that the test asked for.
func TestM1InnerFields(t *testing.T) {
	c := built(t, "setters")
	w := open(t, "TealGo", c.pair)
	defer w.l.Close()
	create := w.create(0, 0, 0, 0, "")
	create.ExtraProgramPages = 2
	w.must("create", create)
	w.must("fund", w.pay(0, 20_000_000))
	r := &reader{w, 0, 0, map[string]bool{}}
	scalars, arrays := r.names(c, avm.TxnScalarFields, "InnerField(0, %s)"), r.names(c, avm.TxnArrayFields, "InnerElement(0, %s, index)")
	set := map[string]bool{}
	for _, name := range avm.ItxnSettableFields.Names {
		if name != "" && name != "Type" && name != "TypeEnum" && name != "Fee" {
			set[name] = false
		}
	}
	record := regexp.MustCompile(`(?s)type Member_(\w+) struct \{\n(.*?)\n\}`)
	members := map[string][][2]string{}
	for _, m := range record.FindAllStringSubmatch(c.source, -1) {
		for _, line := range strings.Split(m[2], "\n") {
			f := strings.Fields(line)
			if _, ok := set[f[0]]; !ok || !strings.Contains(c.source, "InnerSet("+f[0]+", v."+f[0]+")") && !strings.Contains(c.source, "InnerAppend("+f[0]+", v."+f[0]+"[i])") {
				t.Fatal("unexpected field", f[0])
			}
			wire, list := strings.CutPrefix(strings.ReplaceAll(f[1], "bytes", "byte[]"), "[]")
			if list {
				wire += "[]"
			}
			members[m[1]] = append(members[m[1]], [2]string{f[0], wire})
		}
	}
	coins, apps := []basics.AssetIndex{}, []basics.AppIndex{w.id}
	used := func(name string, v any) {
		if list, ok := v.([]any); ok {
			set[name] = set[name] || len(list) > 1 && !empty(list[0]) && !empty(list[1])
		} else {
			set[name] = set[name] || !empty(v)
		}
	}
	// send asks for one inner transaction and gives its record.
	send := func(want tx.Transaction, option string) tx.SignedTxnWithAD {
		t.Helper()
		if want.Sender.IsZero() {
			want.Sender = w.id.Address()
		}
		want.FirstValid = w.l.Latest() + 1
		want.LastValid = want.FirstValid + 100
		values := transaction(w, tx.SignedTxnWithAD{SignedTxn: tx.SignedTxn{Txn: want}}, 0)
		values["Accounts"], values["Applications"] = values["Accounts"].([]any)[1:], values["Applications"].([]any)[1:]
		for _, name := range []string{"ApprovalProgram", "ClearStateProgram"} {
			if p := values[name].([]byte); len(p) > 0 { // one page is set, two are appended
				values[name], values[name+"Pages"] = p[:len(p)/2], []any{p[len(p)/2 : len(p)-1], p[len(p)-1:]}
			}
		}
		var types []string
		var list []any
		for _, m := range members[string(want.Type)] {
			v := values[m[0]]
			if _, choice := map[string]bool{"RekeyTo": true, "CloseRemainderTo": true, "AssetSender": true, "AssetCloseTo": true, "ConfigAsset": true, "ApplicationID": true}[m[0]]; choice && empty(v) == (m[0] == option) {
				t.Fatal("wrong option", m[0])
			}
			used(m[0], v)
			if a, ok := v.(basics.Address); ok {
				v = a[:]
			} else if l, ok := v.([]any); ok {
				l = slices.Clone(l)
				for i := range l {
					if a, ok := l[i].(basics.Address); ok {
						l[i] = a[:]
					}
				}
				v = l
			}
			types, list = append(types, m[1]), append(list, v)
		}
		args := func(field string, at uint64) []tx.Transaction { // the first members only add budget
			choice, code := uint64(0), uint64(255)
			if option != "" {
				choice = binary.BigEndian.Uint64(number(avm.TxnFields, option))
			}
			if field != "" {
				code = binary.BigEndian.Uint64(number(avm.TxnFields, field))
			}
			a := w.app(1, method("one(byte[],byte[],uint64,uint64,uint64,uint64)void"), encode(t, "string", string(want.Type)),
				encode(t, "string", string(encode(t, "("+strings.Join(types, ",")+")", list))), word(choice), word(want.Fee.Raw), word(code), word(at))
			a.Accounts = []basics.Address{w.addrs[5], w.addrs[6], w.addrs[7], w.addrs[8]}[:min(4, 8-len(coins)-len(apps))]
			a.ForeignAssets, a.ForeignApps = coins, apps
			idle := w.app(2, "")
			return []tx.Transaction{idle, idle, idle, idle, idle, idle, idle, a}
		}
		check := func(r simulation.TxnGroupResult) tx.SignedTxnWithAD {
			t.Helper()
			if r.FailureMessage != "" {
				t.Fatal(r.FailureMessage)
			}
			got := r.Txns[7].Txn.EvalDelta.InnerTxns[0]
			if have := got.Txn; !bytes.Equal(protocol.Encode(&have), protocol.Encode(&want)) {
				t.Fatalf("sent %+v\nwant %+v", got.Txn, want)
			}
			return got
		}
		seen := w.peek(args("", 0)...)
		model := transaction(w, check(seen), 0)
		for _, name := range scalars {
			if name == "TxID" {
				id := want.InnerID(w.peek(args(name, 0)...).Txns[7].Txn.ID(), 0)
				model[name] = id[:]
			}
			r.expect(name, r.single(name, model[name]), args(name, 0)...)
		}
		for _, name := range arrays {
			items := model[name].([]any)
			for i, v := range items {
				r.expect(name, r.single(name, v), args(name, uint64(i))...)
			}
			r.expect(name, nil, args(name, uint64(len(items)))...)
		}
		return check(w.must("send "+string(want.Type), args("", 0)...))
	}
	member := func(kind protocol.TxType, sender int) (a tx.Transaction) {
		a.Type, a.Fee.Raw, a.Note = kind, 1000, []byte("note")
		if sender >= 0 {
			a.Sender = w.addrs[sender]
		}
		return
	}
	for _, i := range []int{5, 6, 8} { // the contract may sign for these
		a := w.pay(i, 0)
		a.RekeyTo = w.id.Address()
		w.must("rekey", a)
	}

	a := member(protocol.PaymentTx, 6)
	a.Receiver, a.Amount.Raw, a.CloseRemainderTo = w.addrs[7], 12345, w.addrs[8]
	send(a, "CloseRemainderTo")
	a = member(protocol.PaymentTx, 5)
	a.Receiver, a.Amount.Raw, a.RekeyTo = w.addrs[7], 1, w.addrs[5]
	send(a, "RekeyTo")
	if w.micros(w.addrs[6]) != 0 || !w.account(w.addrs[5]).AuthAddr.IsZero() || w.account(w.addrs[8]).AuthAddr.IsZero() {
		t.Fatal("not closed or rekeyed")
	}

	for _, frozen := range []bool{true, false} {
		a = member(protocol.AssetConfigTx, -1)
		a.AssetParams = w.mint(0, "coin").AssetParams
		a.AssetParams.DefaultFrozen, a.AssetParams.Clawback, a.AssetParams.Freeze, a.AssetParams.Manager = frozen, w.id.Address(), w.id.Address(), w.id.Address()
		coins = append(coins, send(a, "").ConfigAsset)
	}
	coin := coins[1]
	w.must("join", w.move(7, 7, coin, 0))
	a = member(protocol.AssetTransferTx, 8)
	a.XferAsset, a.AssetReceiver = coin, w.addrs[8]
	send(a, "")
	transfer := func(sender int, amount uint64, to int) tx.Transaction {
		a := member(protocol.AssetTransferTx, sender)
		a.XferAsset, a.AssetAmount, a.AssetReceiver = coin, amount, w.addrs[to]
		return a
	}
	send(transfer(-1, 10, 7), "")
	a = transfer(-1, 4, 8)
	a.AssetSender = w.addrs[7]
	send(a, "AssetSender")
	a = transfer(8, 1, 7)
	a.AssetCloseTo = w.id.Address()
	send(a, "AssetCloseTo")
	if _, in := w.account(w.addrs[8]).Assets[coin]; in || w.account(w.addrs[7]).Assets[coin].Amount != 7 {
		t.Fatal("wrong holdings")
	}
	a = member(protocol.AssetFreezeTx, -1)
	a.FreezeAsset, a.FreezeAccount, a.AssetFrozen = coin, w.addrs[7], true
	send(a, "")
	a = member(protocol.AssetConfigTx, -1)
	a.ConfigAsset, a.AssetParams.Manager, a.AssetParams.Reserve = coin, w.addrs[3], w.addrs[4]
	send(a, "ConfigAsset")
	if p := w.account(w.id.Address()).AssetParams[coin]; p.Manager != w.addrs[3] || !p.Freeze.IsZero() || !w.account(w.addrs[7]).Assets[coin].Frozen {
		t.Fatal("asset not changed")
	}

	a = member(protocol.KeyRegistrationTx, 8)
	keys := w.register(8, 5000)
	a.KeyregTxnFields = keys.KeyregTxnFields
	send(a, "")
	if w.account(w.addrs[8]).VoteKeyDilution != 77 {
		t.Fatal("not online")
	}
	a = member(protocol.KeyRegistrationTx, 8)
	a.Nonparticipation = true
	send(a, "")

	a = member(protocol.ApplicationCallTx, -1)
	a.OnCompletion = tx.OptInOC
	a.ApplicationArgs, a.Accounts = [][]byte{[]byte("one"), []byte("second")}, []basics.Address{w.addrs[7], w.addrs[5]}
	a.ForeignAssets, a.ForeignApps = []basics.AssetIndex{coin, coins[0]}, []basics.AppIndex{w.id, w.id}
	a.ApprovalProgram, a.ClearStateProgram = teal(t, version, "byte \"left\"\nlog\nbyte \"right\"\nlog\nint 1"), teal(t, version, "int 1\nreturn")
	a.GlobalStateSchema, a.LocalStateSchema = basics.StateSchema{NumUint: 1, NumByteSlice: 2}, basics.StateSchema{NumUint: 3, NumByteSlice: 4}
	a.ExtraProgramPages = 1
	made := send(a, "").ApplicationID
	if p := w.account(w.id.Address()).AppParams[made]; !bytes.Equal(p.ApprovalProgram, a.ApprovalProgram) || p.LocalStateSchema != a.LocalStateSchema {
		t.Fatal("wrong application")
	}
	apps = append(apps, made)
	a = member(protocol.ApplicationCallTx, -1)
	a.ApplicationID, a.RejectVersion = made, 9
	send(a, "ApplicationID")

	for name, seen := range set {
		if !seen {
			t.Errorf("%s was never set to a value", name)
		}
	}
	r.used(append(scalars, arrays...), "Lease", "GroupIndex")
	t.Logf("setters: %d groups, %d of them traps, %d fields set", r.groups, r.traps, len(set))
}
