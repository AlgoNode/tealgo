//go:build goavm_m0

package logic

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/data/basics"
	tx "github.com/algorand/go-algorand/data/transactions"
	"github.com/algorand/go-algorand/ledger/simulation"
	"github.com/algorand/go-algorand/protocol"
)

// allowed tells whether the ledger takes this transaction of an account. It
// judges the inner transactions with the same fields.
func (w *world) allowed(a tx.Transaction) bool {
	w.t.Helper()
	res, e := w.sim.Simulate(simulation.Request{TxnGroups: [][]tx.SignedTxn{w.sign([]tx.Transaction{a})}})
	return e == nil && res.TxnGroups[0].FailureMessage == ""
}

func TestM1Literals(t *testing.T) {
	name := "literals"
	if m := os.Getenv("M1_MUTANT"); m != "" {
		name = m
	}
	fixture(t, name, func(w *world, c *compiled) {
		create := w.create(0, 0, 0, 0, "")
		create.ExtraProgramPages = 1
		w.ends(c, "approve", "", create)
		w.must("fund", w.pay(0, 100_000_000))
		self, who := w.id.Address(), w.addrs[7]
		target := w.deploy("", 0)
		coin := w.must("mint", w.mint(0, "coin")).Txns[0].Txn.ApplyData.ConfigAsset
		text := func(b []byte) []byte { return encode(t, "byte[]", b) }
		digest := func(b []byte) string { h := sha256.Sum256(b); return string(h[:]) }
		n := func(v uint64) string { return string(word(v)) }
		yes := func(b bool) []byte { return map[bool][]byte{true: {0x80}, false: {0}}[b] }
		r := rand.New(rand.NewPCG(181, 61))
		some := func(size int) []byte {
			b := make([]byte, size)
			for i := range b {
				b[i] = byte(r.Uint32())
			}
			return b
		}

		// statement returns the whole statement that starts like this, also in a
		// broken copy, so that no copy is caught by its text alone.
		statement := func(start string) string {
			t.Helper()
			i, depth := strings.Index(c.source, start), 0
			if i < 0 {
				t.Fatalf("no statement %s", start)
			}
			for j, x := range c.source[i:] {
				switch x {
				case '(':
					depth++
				case ')':
					if depth--; depth == 0 {
						return c.source[i : i+j+1]
					}
				}
			}
			t.Fatalf("%s has no end", start)
			return ""
		}

		// call runs a method. It fails at site, or its inner transactions are these.
		call := func(site, sig string, fee uint64, want []tx.Transaction, logged []string, args ...[]byte) simulation.TxnGroupResult {
			t.Helper()
			a := w.app(1, method(sig), args...)
			a.Fee.Raw = fee
			a.Accounts, a.ForeignApps, a.ForeignAssets = []basics.Address{who}, []basics.AppIndex{target}, []basics.AssetIndex{coin}
			if strings.HasPrefix(sig, "change(") || strings.HasPrefix(sig, "destroy(") {
				a.ForeignAssets = []basics.AssetIndex{basics.AssetIndex(binary.BigEndian.Uint64(args[0]))}
			}
			if site != "" {
				return w.ends(c, "trap", site, a)
			}
			res := w.ends(c, "approve", "", a)
			list := res.Txns[0].Txn.EvalDelta.InnerTxns
			if len(list) != len(want) {
				t.Fatalf("%s: %d inner transactions, want %d", sig, len(list), len(want))
			}
			for i, x := range want {
				got := list[i].Txn
				x.Sender = self
				x.FirstValid, x.LastValid, x.GenesisHash, x.GenesisID, x.Group = got.FirstValid, got.LastValid, got.GenesisHash, got.GenesisID, got.Group
				if !bytes.Equal(protocol.Encode(&got), protocol.Encode(&x)) {
					t.Fatalf("%s: member %d is\n%+v, want\n%+v", sig, i, got, x)
				}
			}
			if got := logs(res); logged != nil && !slices.Equal(got, logged) {
				t.Fatalf("%s: logs %q, want %q", sig, got, logged)
			}
			return res
		}
		appl := func(args ...string) tx.Transaction {
			a := tx.Transaction{Type: protocol.ApplicationCallTx}
			a.ApplicationID = target
			for _, s := range args {
				a.ApplicationArgs = append(a.ApplicationArgs, []byte(s))
			}
			return a
		}

		// Arguments of every size. The node limits their sum, also inside.
		const relay = "relay(uint64,byte[],byte[],address,uint64)void"
		sizes := [][2]int{{0, 0}, {0, 1}, {1, 0}, {4, 8}, {128, 127}, {1000, 900}}
		for range 30 {
			sizes = append(sizes, [2]int{r.IntN(300), r.IntN(300)})
		}
		for _, size := range sizes {
			first, second := some(size[0]), some(size[1])
			a := appl(string(first), "", string(second), n(uint64(target)), "\x00last")
			a.Accounts, a.ForeignApps, a.ForeignAssets = []basics.Address{who}, []basics.AppIndex{target}, []basics.AssetIndex{coin}
			call("", relay, 2000, []tx.Transaction{a}, []string{n(uint64(coin)), digest(first), digest(second), n(uint64(target))},
				word(uint64(target)), text(first), text(second), who[:], word(uint64(coin)))
		}
		var sixteen []string
		for i := range 16 {
			sixteen = append(sixteen, fmt.Sprintf("%x", i))
		}
		call("", "most(uint64,bool)void", 2000, []tx.Transaction{appl(sixteen...)}, []string{}, word(uint64(target)), yes(false))
		call(`"too many"`, "most(uint64,bool)void", 2000, nil, nil, word(uint64(target)), yes(true))

		// The new application answers by the method that the first argument names.
		const spawn = "spawn(uint64)(uint64,byte[])"
		for _, start := range []uint64{0, 1, 999, 1000, 1001, 1 << 63} {
			a := w.app(1, method(spawn), word(start))
			a.Fee.Raw = 2000
			if start > 1000 {
				w.ends(c, "trap", statement("itxn.Submit(itxn.ApplicationCall{Program: counter"), a)
				continue
			}
			res := w.ends(c, "approve", "", a)
			inner := res.Txns[0].Txn.EvalDelta.InnerTxns[0]
			id, answer := inner.ApplyData.ApplicationID, "\x15\x1f\x7c\x75"+n(3*start)
			sameLogs(t, res, ret(t, "(uint64,byte[])", []any{uint64(id), []byte(answer)}))
			state := w.account(self).AppParams[id].GlobalState
			if inner.Txn.ExtraProgramPages != 2 || inner.Txn.GlobalStateSchema != (basics.StateSchema{NumUint: 2, NumByteSlice: 2}) || inner.Txn.LocalStateSchema.NumUint != 1 || state["total"].Uint != start || state["name"].Bytes != "literal" {
				t.Fatalf("created %+v with %v", inner.Txn.ApplicationCallTxnFields, state)
			}
		}

		// Key registrations. An account sends the same one and shows whether the
		// ledger takes it.
		const online = "online(byte[32],byte[32],byte[64],uint64,uint64,uint64,uint64)void"
		register := statement("itxn.Submit(itxn.KeyRegistration{VoteLast")
		passed, refused := 0, 0
		eligible := false // for incentives, from the first registration that pays for it
		keys := func(vote, selection, proof []byte, first, last, dilution, fee uint64) {
			t.Helper()
			a := tx.Transaction{Type: protocol.KeyRegistrationTx}
			copy(a.VotePK[:], vote)
			copy(a.SelectionPK[:], selection)
			copy(a.StateProofPK[:], proof)
			a.VoteFirst, a.VoteLast, a.VoteKeyDilution, a.Fee.Raw = basics.Round(first), basics.Round(last), dilution, fee
			alone := a
			alone.Sender, alone.Fee.Raw = w.addrs[5], max(fee, 1000)
			args := [][]byte{vote, selection, proof, word(first), word(last), word(dilution), word(fee)}
			if !w.allowed(alone) {
				refused++
				call(register, online, 2000, nil, nil, args...)
				return
			}
			passed++
			call("", online, 2000, []tx.Transaction{a}, []string{n(last), n(first), n(fee), n(dilution)}, args...)
			ad := w.account(self)
			status := basics.Online
			if a.VotePK.IsEmpty() {
				status = basics.Offline
			}
			eligible = eligible || fee >= 2_000_000 && status == basics.Online
			if ad.Status != status || !bytes.Equal(ad.VoteID[:], vote) || !bytes.Equal(ad.SelectionID[:], selection) || !bytes.Equal(ad.StateProofID[:], proof) ||
				uint64(ad.VoteFirstValid) != first || uint64(ad.VoteLastValid) != last || ad.VoteKeyDilution != dilution || ad.IncentiveEligible != eligible {
				t.Fatalf("registered %+v", ad)
			}
		}
		offline := func() {
			t.Helper()
			a := tx.Transaction{Type: protocol.KeyRegistrationTx}
			a.Note = []byte("offline")
			call("", "offline(bool)void", 2000, []tx.Transaction{a}, []string{}, yes(false))
			if ad := w.account(self); ad.Status != basics.Offline || !ad.VoteID.IsEmpty() || ad.VoteLastValid != 0 {
				t.Fatalf("still registered %+v", ad)
			}
		}
		none, big := make([]byte, 64), ^uint64(0)
		keys(none[:32], none[:32], none, 0, 0, 0, 0)
		for _, v := range [][4]uint64{{0, 5000, 77, 0}, {1, 5000, 10000, 1_999_999}, {1, 5000, 1, 2_000_000}, {1, 5000, 2, 0}, {5000, 1, 77, 0}, {5000, 5000, 77, 0}, {0, 1, 77, 0},
			{1, 0, 77, 0}, {1, 5000, 0, 0}, {0, 0, 0, 0}, {1, big, 77, 0}, {big, big, 77, 0}, {1, 16777217, 77, 0}, {1, 16777216, 77, 0}, {0, 5000, big, 0}} {
			vote, selection, proof := some(32), some(32), some(64)
			keys(vote, selection, proof, v[0], v[1], v[2], v[3])
			keys(none[:32], selection, proof, v[0], v[1], v[2], v[3])
			keys(vote, none[:32], proof, v[0], v[1], v[2], v[3])
			keys(vote, selection, none, v[0], v[1], v[2], v[3])
			offline()
		}
		for range 60 {
			keys(some(32), some(32), some(64), r.Uint64N(uint64(w.l.Latest())+200), r.Uint64N(9000), 1+r.Uint64N(1000), r.Uint64N(3000))
		}
		if passed < 25 || refused < 25 {
			t.Fatalf("%d registrations passed and %d were refused", passed, refused)
		}

		// Assets: creation, other addresses and the end.
		const mint = "mint(uint64,uint64,bool,byte[],byte[],byte[],byte[32],address[4])uint64"
		const change, destroy = "change(uint64,address[4])void", "destroy(uint64)void"
		checked := []string{3: "Decimals: at(decimals)", 4: "UnitName: unit", 5: "Name: name", 6: "URL: url"} // when the field is set
		roles := func(p basics.AssetParams) []byte {
			return slices.Concat(p.Manager[:], p.Reserve[:], p.Freeze[:], p.Clawback[:])
		}
		picked := func() basics.Address {
			return []basics.Address{self, self, who, w.addrs[3], {}}[r.IntN(5)]
		}
		// The asset 0 is no asset, also if the call lists it.
		const zero = "Asset is zero, which would create an asset"
		call(zero, change, 2000, nil, nil, word(0), roles(basics.AssetParams{Manager: self}))
		call(zero, change, 2000, nil, nil, word(0), roles(basics.AssetParams{}))
		call(zero, destroy, 2000, nil, nil, word(0))
		made, wrong := 0, 0
		for i := range 60 {
			p := basics.AssetParams{Total: r.Uint64(), Decimals: uint32(r.IntN(20)), DefaultFrozen: i%2 == 1, UnitName: string(some(r.IntN(9))), AssetName: string(some(r.IntN(33))),
				URL: string(some(r.IntN(97))), Manager: picked(), Reserve: picked(), Freeze: picked(), Clawback: picked()}
			copy(p.MetadataHash[:], some(32))
			switch i {
			case 0:
				p = basics.AssetParams{}
			case 1:
				p.Total, p.Decimals = big, 19
			case 2:
				p.UnitName, p.AssetName, p.URL = strings.Repeat("u", 8), strings.Repeat("n", 32), strings.Repeat("l", 96)
			case 3:
				p.Decimals = 20
			case 4:
				p.UnitName = "ninechars"
			case 5:
				p.AssetName = strings.Repeat("n", 33)
			case 6:
				p.URL = strings.Repeat("u", 97)
			}
			a := tx.Transaction{Type: protocol.AssetConfigTx}
			a.AssetParams = p
			alone := a
			alone.Sender, alone.Fee.Raw = w.addrs[5], 1000
			args := [][]byte{word(p.Total), word(uint64(p.Decimals)), yes(p.DefaultFrozen), text([]byte(p.UnitName)), text([]byte(p.AssetName)), text([]byte(p.URL)), p.MetadataHash[:], roles(p)}
			if !w.allowed(alone) {
				wrong++
				call(checked[i], mint, 2000, nil, nil, args...)
				continue
			}
			made++
			res := call("", mint, 2000, []tx.Transaction{a}, nil, args...)
			id := basics.AssetIndex(returnedID(res))
			sameLogs(t, res, n(p.Total), n(uint64(p.Decimals)), ret(t, "uint64", uint64(id)))
			if got := w.account(self).AssetParams[id]; got != p {
				t.Fatalf("asset %+v, want %+v", got, p)
			}
			// Others stay as they are. Only the manager can go on.
			next := basics.AssetParams{Manager: picked(), Reserve: picked(), Freeze: picked(), Clawback: picked()}
			a.ConfigAsset, a.AssetParams = id, next
			if p.Manager != self {
				call(statement("itxn.Submit(itxn.AssetConfig{Clawback"), change, 2000, nil, nil, word(uint64(id)), roles(next))
				call(statement("itxn.Submit(itxn.AssetConfig{Asset: id"), destroy, 2000, nil, nil, word(uint64(id)))
				continue
			}
			if i%3 != 0 && next != (basics.AssetParams{}) { // without any address it would be the end
				call("", change, 2000, []tx.Transaction{a}, []string{n(uint64(id))}, word(uint64(id)), roles(next))
				// An address that was empty stays empty.
				for _, x := range [][2]*basics.Address{{&p.Manager, &next.Manager}, {&p.Reserve, &next.Reserve}, {&p.Freeze, &next.Freeze}, {&p.Clawback, &next.Clawback}} {
					if !x[0].IsZero() {
						*x[0] = *x[1]
					}
				}
				if got := w.account(self).AssetParams[id]; got != p {
					t.Fatalf("changed to %+v, want %+v", got, p)
				}
			}
			if p.Manager != self {
				continue
			}
			a.AssetParams = basics.AssetParams{}
			if i%2 == 0 { // four empty addresses mean the same
				call("", change, 2000, []tx.Transaction{a}, []string{n(uint64(id))}, word(uint64(id)), roles(a.AssetParams))
			} else {
				call("", destroy, 2000, []tx.Transaction{a}, []string{}, word(uint64(id)))
			}
			if _, there := w.account(self).AssetParams[id]; there {
				t.Fatal("not destroyed")
			}
		}
		if made < 40 || wrong != 4 {
			t.Fatalf("%d assets made, %d refused", made, wrong)
		}

		// One group of all, and as arguments of a method.
		for _, amount := range []uint64{0, 1, 5000} {
			asset, keyreg, pay := tx.Transaction{Type: protocol.AssetConfigTx}, tx.Transaction{Type: protocol.KeyRegistrationTx}, tx.Transaction{Type: protocol.PaymentTx}
			asset.AssetParams.Total, pay.Amount.Raw, pay.Receiver = amount, amount, who
			res := call("", "all(uint64,uint64,address)uint64", 5000, []tx.Transaction{asset, pay, keyreg, appl(n(amount + 1))}, nil, word(uint64(target)), word(amount), who[:])
			list := res.Txns[0].Txn.EvalDelta.InnerTxns
			sameLogs(t, res, n(amount), n(amount), n(amount+1), ret(t, "uint64", uint64(list[0].ApplyData.ConfigAsset)))
			if list[0].Txn.Group.IsZero() || list[0].Txn.Group != list[3].Txn.Group {
				t.Fatal("not one group")
			}
			call("", "typed(uint64,uint64)void", 5000, []tx.Transaction{asset, keyreg, appl("raw", n(amount)), appl(string(unhex(method("note(acfg,keyreg,txn,uint64)void"))), n(amount))},
				[]string{n(amount)}, word(uint64(target)), word(amount))
		}

		// Nobody can register an account again after this.
		a := tx.Transaction{Type: protocol.KeyRegistrationTx}
		a.Nonparticipation = true
		call("", "offline(bool)void", 2000, []tx.Transaction{a}, []string{}, yes(true))
		if w.account(self).Status != basics.NotParticipating {
			t.Fatal("still participating")
		}
		call(register, online, 2000, nil, nil, some(32), some(32), some(64), word(1), word(5000), word(77), word(0))
		call(statement("itxn.Submit(itxn.KeyRegistration{Note"), "offline(bool)void", 2000, nil, nil, yes(false))
		t.Logf("literals: %d registrations passed, %d refused, %d assets", passed, refused, made)
	})
}
