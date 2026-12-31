//go:build goavm_m0

package logic

import (
	"fmt"
	"testing"

	"github.com/algorand/go-algorand/agreement"
	"github.com/algorand/go-algorand/config"
	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	"github.com/algorand/go-algorand/ledger/simulation"
	"github.com/algorand/go-algorand/protocol"
)

func newContext(w *world, args ...[]byte) tx.Transaction {
	sel := ""
	if args != nil {
		sel = method("born(application,uint64,address)uint64")
	}
	a := w.create(1, 2, 1, 0, sel, args...)
	a.ExtraProgramPages = 1
	return a
}

// logged compares the logs of one member of an approved group.
func logged(t *testing.T, r simulation.TxnGroupResult, at int, want ...string) {
	t.Helper()
	if got := r.Txns[at].Txn.EvalDelta.Logs; fmt.Sprintf("%q", got) != fmt.Sprintf("%q", want) {
		t.Fatalf("member %d logs %q, want %q", at, got, want)
	}
}

// members returns one valid transaction of each kind, by its protocol name.
func (w *world) members(coin basics.AssetIndex) (kinds []string, group []tx.Transaction) {
	freeze := tx.Transaction{Type: protocol.AssetFreezeTx}
	freeze.Sender, freeze.Fee.Raw, freeze.FreezeAsset, freeze.FreezeAccount = w.addrs[3], 1000, coin, w.addrs[0]
	leave := tx.Transaction{Type: protocol.KeyRegistrationTx}
	leave.Sender, leave.Fee.Raw = w.addrs[9], 1000
	for _, a := range []tx.Transaction{w.pay(5, 100000), w.move(0, 0, coin, 0), w.app(1, ""), w.mint(0, "x"), freeze, leave} {
		kinds, group = append(kinds, string(a.Type)), append(group, a)
	}
	return
}

func TestM1TransactionInputs(t *testing.T) {
	fixture(t, "context", func(w *world, c *compiled) {
		w.ends(c, "approve", "", newContext(w))
		coin := w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
		w.must("fund", w.pay(0, 1_000_000))
		kinds, group := w.members(coin)
		names := map[string]string{"pay": "onPay", "axfer": "onAxfer", "appl": "onAppl", "acfg": "onAcfg", "afrz": "onAfrz", "keyreg": "onKeyreg", "txn": "onAny"}
		for want, name := range names {
			sel := method(fmt.Sprintf("%s(%s)uint64", name, want))
			for i, kind := range kinds {
				// The input is the neighbour, whatever else the group holds.
				all := []tx.Transaction{group[(i+1)%len(group)], group[i], w.app(2, sel)}
				if kind == want || want == "txn" {
					logged(t, w.ends(c, "approve", "", all...), 2, ret(t, "uint64", uint64(1)))
				} else {
					w.ends(c, "trap", "", all...)
				}
			}
			w.ends(c, "trap", "", w.app(2, sel)) // nothing precedes the call
			w.ends(c, "trap", "", append([]tx.Transaction{w.app(2, sel)}, group...)...)
			w.ends(c, "trap", "", group[0], group[1], group[2], group[3], group[4], group[5], w.app(2, sel, word(1)))
		}

		mixed := method("mixed(pay,uint64,account,txn,bool,asset,axfer)(uint64,uint64,uint64,address,bool,uint64,uint64)")
		pay, sent := w.pay(5, 700), w.move(0, 0, coin, 21)
		call := func(args ...[]byte) tx.Transaction {
			a := w.app(2, mixed, args...)
			a.Accounts, a.ForeignAssets = []basics.Address{w.addrs[7], w.addrs[8]}, []basics.AssetIndex{coin + 5, coin}
			return a
		}
		good := call(word(11), []byte{2}, []byte{0x80}, []byte{1})
		want := ret(t, "(uint64,uint64,uint64,address,bool,uint64,uint64)", []any{uint64(1), uint64(711), uint64(2), w.addrs[8][:], true, uint64(coin), uint64(21)})
		logged(t, w.ends(c, "approve", "", group[2], pay, group[5], sent, good), 4, want)
		w.ends(c, "trap", "", pay, sent, good)                     // one member short
		w.ends(c, "trap", "", group[2], group[5], pay, sent, good) // pay and any swapped
		w.ends(c, "trap", "", pay, sent, group[5], good)
		w.ends(c, "trap", "", pay, group[5], sent, call(word(11), []byte{2}, []byte{0x80}))
		w.ends(c, "trap", "", pay, group[5], sent, call(word(11), []byte{2}, []byte{0x80}, []byte{1}, []byte{0}))
		away := pay
		away.Receiver = w.addrs[1]
		w.ends(c, "trap", "receiver", away, group[5], sent, good)

		args, sum := [][]byte{}, uint64(1)
		for i := range uint64(15) {
			args, sum = append(args, word(100+i)), sum+100+i
		}
		logged(t, w.ends(c, "approve", "", group[2], pay, w.app(2, method("fifteen(uint64,uint64,txn"+repeat(",uint64", 13)+")uint64"), args...)), 2, ret(t, "uint64", sum))
	})
}

func repeat(s string, n int) (out string) {
	for range n {
		out += s
	}
	return
}

func TestM1References(t *testing.T) {
	fixture(t, "context", func(w *world, c *compiled) {
		// Index zero names the called application, which is zero on creation.
		r := w.ends(c, "approve", "", newContext(w, []byte{0}, word(7), w.addrs[1][:]))
		sameLogs(t, r, ret(t, "uint64", uint64(0)))
		coin := w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
		sel := method("refs(account,application,asset)(address,uint64,uint64)")
		call := func(args ...[]byte) tx.Transaction {
			a := w.app(2, sel, args...)
			a.Accounts, a.ForeignAssets, a.ForeignApps = []basics.Address{w.addrs[7]}, []basics.AssetIndex{coin, coin + 1}, []basics.AppIndex{w.id + 9, w.id}
			return a
		}
		accounts, apps, assets := []basics.Address{w.addrs[2], w.addrs[7]}, []uint64{uint64(w.id), uint64(w.id) + 9, uint64(w.id)}, []uint64{uint64(coin), uint64(coin) + 1}
		for i, who := range accounts {
			for j, app := range apps {
				for k, asset := range assets {
					r := w.ends(c, "approve", "", call([]byte{byte(i)}, []byte{byte(j)}, []byte{byte(k)}))
					sameLogs(t, r, ret(t, "(address,uint64,uint64)", []any{who[:], app, asset}))
				}
			}
		}
		for _, bad := range [][3]string{{"\x02", "\x00", "\x00"}, {"\x00", "\x03", "\x00"}, {"\x00", "\x00", "\x02"}, {"\xff", "\x00", "\x00"},
			{"", "\x00", "\x00"}, {"\x00\x01", "\x00", "\x00"}, {"\x00", "\x00\x00", "\x00"}, {"\x00", "\x00", ""}} {
			w.ends(c, "trap", "", call([]byte(bad[0]), []byte(bad[1]), []byte(bad[2])))
		}
		// An asset index has no implicit zero, and Access fills no array.
		w.ends(c, "trap", "", w.app(2, sel, []byte{0}, []byte{0}, []byte{0}))
		access := w.app(2, sel, []byte{0}, []byte{0}, []byte{0})
		access.Access = []tx.ResourceRef{{Asset: coin}}
		w.ends(c, "trap", "", access)

		// Element evaluates handle and index before any bounds check.
		member := method("member(uint64,uint64)address")
		first := call()
		first.ApplicationArgs = nil
		reads := func(i, at uint64) []tx.Transaction {
			return []tx.Transaction{first, w.app(3, member, word(i), word(at))}
		}
		logged(t, w.ends(c, "approve", "", reads(0, 1)...), 1, string(word(1)), string(word(2)), ret(t, "address", w.addrs[7][:]))
		logged(t, w.ends(c, "approve", "", reads(1, 0)...), 1, string(word(1)), string(word(2)), ret(t, "address", w.addrs[3][:]))
		w.ends(c, "trap", "Group(mark(1, i)).Accounts[mark(2, at)]", reads(0, 2)...)
		w.ends(c, "trap", "h.Fee", reads(2, 0)...)
	})
}

func TestM1ForeignState(t *testing.T) {
	fixture(t, "context", func(w *world, c *compiled) {
		w.ends(c, "approve", "", newContext(w))
		self := w.id
		born := newContext(w, []byte{0}, word(77), w.addrs[4][:])
		other := w.ends(c, "approve", "", born).Txns[0].Txn.ApplyData.ApplicationID
		optIn := w.app(6, method("join(uint64)void"), word(5))
		optIn.ApplicationID, optIn.OnCompletion = other, tx.OptInOC
		w.must("join", optIn)
		who, sel := w.addrs[4], method("foreign(uint64,uint64,address,byte[])byte[]")
		call := func(form, id uint64, who basics.Address, key string) tx.Transaction {
			a := w.app(2, sel, word(form), word(id), who[:], encode(t, "string", key))
			a.ForeignApps, a.Accounts = []basics.AppIndex{other}, []basics.Address{w.addrs[6], w.addrs[7]}
			return a
		}
		n, zero := string(word(77)), string(word(0))
		id, joined := uint64(other), w.addrs[6]
		for _, tc := range []struct {
			form, id  uint64
			who       basics.Address
			key, want string // no result means a trap
		}{
			{0, id, who, "n", n + "t"}, {0, id, who, "none", zero + "f"}, {0, id, who, "b", ""}, {0, 1, who, "n", n + "t"}, // slot one
			{0, 0, who, "n", zero + "f"}, {0, uint64(self), who, "n", zero + "f"}, {0, id + 500, who, "n", ""}, {0, 2, who, "n", ""},
			{1, id, who, "b", "abct"}, {1, id, who, "none", "f"}, {1, id, who, "n", ""}, {1, id, who, "a", string(who[:]) + "t"},
			{2, id, who, "a", string(who[:]) + "t"}, {2, id, who, "none", string(make([]byte, 32)) + "f"}, {2, id, who, "b", ""}, {2, id, who, "n", ""},
			{3, id, who, "b", "abc"}, {3, id, who, "none", zero}, {3, id, who, "n", ""},
			{4, id, joined, "n", string(word(5)) + "t"}, {4, id, joined, "none", zero + "f"}, {4, id, w.addrs[7], "n", ""}, {4, id, w.addrs[8], "n", ""}, {4, 0, joined, "n", ""},
			{5, id, joined, "n", string(word(5)) + "t"}, {5, id, joined, "none", zero + "f"}, {5, id, w.addrs[7], "n", ""},
			{6, id, joined, "", "t"}, {6, id, w.addrs[7], "", "f"}, {6, 0, joined, "", "f"}, {6, id, w.addrs[8], "", ""}, {6, id + 500, joined, "", ""},
		} {
			a := call(tc.form, tc.id, tc.who, tc.key)
			if tc.want == "" {
				w.ends(c, "trap", "", a)
			} else {
				sameLogs(t, w.ends(c, "approve", "", a), ret(t, "string", tc.want))
			}
		}

		// Stake comes from a balance round, so let the registration take effect.
		w.must("register", w.register(6, 5000))
		tick := w.pay(5, 0)
		tick.Receiver = w.addrs[5]
		for range 330 {
			w.must("tick", tick)
		}
		funds := method("funds(address)(uint64,uint64,uint64)")
		next, proto := w.l.Latest()+1, config.Consensus[w.proto]
		stake, e := w.l.OnlineCirculation(agreement.BalanceRound(next, proto), next)
		check(t, e)
		if stake.Raw == 0 {
			t.Fatal("no stake")
		}
		for _, who := range []basics.Address{w.addrs[6], self.Address(), w.addrs[0]} {
			a := w.app(2, funds, who[:])
			a.Accounts = []basics.Address{who}
			ad := w.upcoming(who)
			res := w.peek(a)
			if res.FailureMessage != "" {
				t.Fatal(res.FailureMessage)
			}
			sameLogs(t, res, ret(t, "(uint64,uint64,uint64)", []any{ad.MicroAlgos.Raw, ad.MinBalance(proto.BalanceRequirements()).Raw, stake.Raw}))
		}
		w.ends(c, "trap", "Balance(who)", w.app(2, funds, w.addrs[0][:]))
	})
}

func TestM1CreatedInGroup(t *testing.T) {
	fixture(t, "context", func(w *world, c *compiled) {
		w.ends(c, "approve", "", newContext(w))
		mint, child := w.mint(4, "gold"), newContext(w, []byte{0}, word(31), w.addrs[1][:])
		fresh := w.app(2, method("fresh(acfg,appl,account)(uint64,uint64,address,uint64,uint64,address)"), []byte{1})
		fresh.Accounts = []basics.Address{w.addrs[4]}
		idle := w.app(1, "")
		r := w.ends(c, "approve", "", idle, mint, child, fresh)
		coin, app := r.Txns[1].Txn.ApplyData.ConfigAsset, r.Txns[2].Txn.ApplyData.ApplicationID
		if coin == 0 || app == 0 {
			t.Fatal("nothing created")
		}
		logged(t, r, 3, ret(t, "(uint64,uint64,address,uint64,uint64,address)", []any{uint64(1000003), uint64(1000003), w.addrs[1][:], uint64(app), uint64(31), w.addrs[0][:]}))
		w.ends(c, "trap", "CreatedID(coin.GroupIndex)", func() []tx.Transaction { // a change creates nothing
			change := w.mint(1, "gold")
			change.ConfigAsset = coin
			return []tx.Transaction{change, child, fresh}
		}()...)

		created := method("created(uint64)uint64")
		at := func(i uint64) []tx.Transaction {
			return []tx.Transaction{mint, idle, w.pay(5, 200_000), child, w.app(2, created, word(i)), mint}
		}
		for i, kind := range []byte{'a', 0, 0, 'p', 0, 0, 0} {
			group := at(uint64(i))
			if kind == 0 {
				w.ends(c, "trap", "CreatedID(i)", group...)
				continue
			}
			r := w.ends(c, "approve", "", group...)
			id := uint64(r.Txns[i].Txn.ApplyData.ConfigAsset) + uint64(r.Txns[i].Txn.ApplyData.ApplicationID)
			logged(t, r, 4, ret(t, "uint64", id))
		}
		w.ends(c, "trap", "CreatedID(i)", at(top)...)

		// Context reads in a clear program, whose result decides about its write.
		join := w.app(7, method("join(uint64)void"), word(40))
		join.OnCompletion = tx.OptInOC
		out := w.app(7, "")
		out.OnCompletion = tx.ClearStateOC
		for _, name := range []string{"gold", "dust"} {
			outcome := map[string]string{"gold": "approve", "dust": discarded}[name]
			w.ends(c, "approve", "", join)
			r := w.ends(c, outcome, "", w.mint(4, name), out)
			if _, in := w.account(w.addrs[7]).AppLocalStates[w.id]; in || r.Txns[1].Txn.EvalDelta.GlobalDelta == nil == (name == "gold") {
				t.Fatal("clear", name)
			}
			// 40 local, the asset total, two members and 9 from scratch.
			w.holds(map[string]basics.TealValue{"n": u(40 + 1000003 + 2 + 9)})
		}
	})
}

func TestM1Scratch(t *testing.T) {
	fixture(t, "context", func(w *world, c *compiled) {
		w.ends(c, "approve", "", newContext(w))
		export, imports := method("export(uint64,byte[])uint64"), method("imports(uint64,uint64)byte[]")
		text := func(s string) []byte { return encode(t, "string", s) }
		three := func(a, b, c uint64) (uint64, uint64, uint64) { return c, a, b }
		for _, n := range []uint64{0, 3, 1000} {
			a, b, cc := three(n, n+1, n+2)
			d, e, f := three(a*b, b+cc, a+cc)
			x := a + (b+(cc+(d+(e+f))))*n
			give := w.app(1, export, word(n), text("data"))
			take := func(form, i uint64) tx.Transaction { return w.app(2, imports, word(form), word(i)) }
			r := w.ends(c, "approve", "", give, take(0, 0), take(3, 0), take(4, 0))
			logged(t, r, 0, string(word(3)), ret(t, "uint64", a+b+cc+d+e+f+x))
			logged(t, r, 1, ret(t, "string", string(word(n))+"data"+string(word(x))+string(word(4))))
			logged(t, r, 2, ret(t, "string", string(word(0)))) // never written
			logged(t, r, 3, ret(t, "string", "data"))
			w.ends(c, "trap", "GroupScratch[bytes](i, 0)", give, take(1, 0))
			w.ends(c, "trap", "GroupScratch[uint64](i, 1)", give, take(2, 0))
			for _, i := range []uint64{1, 2, 3, top} { // itself, a later call, outside
				w.ends(c, "trap", "GroupScratchRaw(i, 255)", give, take(3, i), give)
			}
			w.ends(c, "trap", "GroupScratchRaw(i, 255)", w.pay(5, 200_000), take(3, 0))
		}
		kind := method("scratchKind(uint64)uint64")
		sameLogs(t, w.ends(c, "approve", "", w.app(1, kind, word(0))), ret(t, "uint64", uint64(4)))
		w.ends(c, "trap", "ScratchGet[uint64](3)", w.app(1, kind, word(1)))
		w.ends(c, "trap", "ScratchGet[bytes](4)", w.app(1, kind, word(2)))
		sameLogs(t, w.ends(c, "approve", "", w.app(1, kind, word(3))), ret(t, "uint64", uint64(0)))
	})
}
