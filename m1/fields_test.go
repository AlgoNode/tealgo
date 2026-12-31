//go:build goavm_m0

package logic

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/algorand/go-algorand/agreement"
	"github.com/algorand/go-algorand/config"
	"github.com/algorand/go-algorand/crypto"
	"github.com/algorand/go-algorand/data/basics"
	"github.com/algorand/go-algorand/data/committee"
	tx "github.com/algorand/go-algorand/data/transactions"
	avm "github.com/algorand/go-algorand/data/transactions/logic"
	"github.com/algorand/go-algorand/ledger/simulation"
	"github.com/algorand/go-algorand/protocol"
	"github.com/algorand/go-algorand/util/execpool"
)

// peek runs a signed group on the current ledger without adding its block.
func (w *world) peek(group ...tx.Transaction) simulation.TxnGroupResult {
	w.t.Helper()
	res, e := w.simulate(w.sign(group))
	check(w.t, e)
	return res.TxnGroups[0]
}

// upcoming is an account as the next block sees it, with that block's rewards.
func (w *world) upcoming(a basics.Address) basics.AccountData {
	w.t.Helper()
	tick := w.pay(5, 0)
	tick.Receiver = w.addrs[5]
	res, e := w.simulate(w.sign([]tx.Transaction{tick}))
	check(w.t, e)
	raw, _, e := w.l.LookupWithoutRewards(w.l.Latest(), a)
	check(w.t, e)
	ad := w.account(a)
	ad.MicroAlgos, _, _ = basics.WithUpdatedRewards(config.Consensus[w.proto].RewardUnit, raw.Status, raw.MicroAlgos, raw.RewardedMicroAlgos, raw.RewardsBase, res.Block.Block().RewardsLevel)
	return ad
}

// propose adds one block that names its proposer, as agreement would.
func (w *world) propose(who int, group ...tx.Transaction) {
	w.t.Helper()
	res, e := w.simulate(w.sign(group))
	check(w.t, e)
	if res.Block == nil {
		w.t.Fatal(res.TxnGroups[0].FailureMessage)
	}
	pool := execpool.MakeBacklog(nil, 0, execpool.LowPriority, nil)
	defer pool.Shutdown()
	seed := committee.Seed(crypto.Hash([]byte("seed")))
	vb, e := w.l.Validate(context.Background(), res.Block.Block().WithProposer(seed, w.addrs[who], true), pool)
	check(w.t, e)
	check(w.t, w.l.AddValidatedBlock(*vb, agreement.Certificate{}))
}

func pages(program []byte) (list []any) {
	for page := range slices.Chunk(program, 4096) {
		list = append(list, page)
	}
	return
}

// transaction states what each field of one group member must read as. Values
// come from the signed transaction and its recorded effects.
func transaction(l *world, s tx.SignedTxnWithAD, at int) map[string]any {
	t, ad := s.Txn, s.ApplyData
	h, e := l.l.BlockHdr(t.FirstValid - 1)
	check(l.t, e)
	id := t.ID()
	order := []protocol.TxType{protocol.UnknownTx, protocol.PaymentTx, protocol.KeyRegistrationTx, protocol.AssetConfigTx, protocol.AssetTransferTx, protocol.AssetFreezeTx, protocol.ApplicationCallTx}
	accounts, assets, apps, args, logs := []any{t.Sender}, []any{}, []any{uint64(t.ApplicationID)}, []any{}, []any{}
	for _, a := range t.Accounts {
		accounts = append(accounts, a)
	}
	for _, a := range t.ForeignAssets {
		assets = append(assets, uint64(a))
	}
	for _, a := range t.ForeignApps {
		apps = append(apps, uint64(a))
	}
	for _, a := range t.ApplicationArgs {
		args = append(args, a)
	}
	last := []byte{}
	for _, a := range ad.EvalDelta.Logs {
		last = []byte(a)
		logs = append(logs, last)
	}
	p := t.AssetParams
	return map[string]any{
		"Sender": t.Sender, "Fee": t.Fee.Raw, "FirstValid": uint64(t.FirstValid), "FirstValidTime": uint64(h.TimeStamp), "LastValid": uint64(t.LastValid),
		"Note": t.Note, "Lease": t.Lease[:], "Receiver": t.Receiver, "Amount": t.Amount.Raw, "CloseRemainderTo": t.CloseRemainderTo,
		"VotePK": t.VotePK[:], "SelectionPK": t.SelectionPK[:], "StateProofPK": t.StateProofPK[:], "VoteFirst": uint64(t.VoteFirst), "VoteLast": uint64(t.VoteLast),
		"VoteKeyDilution": t.VoteKeyDilution, "Nonparticipation": t.Nonparticipation, "Type": []byte(t.Type), "TypeEnum": uint64(slices.Index(order, t.Type)),
		"XferAsset": uint64(t.XferAsset), "AssetAmount": t.AssetAmount, "AssetSender": t.AssetSender, "AssetReceiver": t.AssetReceiver, "AssetCloseTo": t.AssetCloseTo,
		"GroupIndex": uint64(at), "TxID": id[:], "ApplicationID": uint64(t.ApplicationID), "OnCompletion": uint64(t.OnCompletion), "RejectVersion": t.RejectVersion,
		"ApplicationArgs": args, "NumAppArgs": uint64(len(args)), "Accounts": accounts, "NumAccounts": uint64(len(t.Accounts)),
		"Assets": assets, "NumAssets": uint64(len(assets)), "Applications": apps, "NumApplications": uint64(len(t.ForeignApps)),
		"GlobalNumUint": t.GlobalStateSchema.NumUint, "GlobalNumByteSlice": t.GlobalStateSchema.NumByteSlice, "LocalNumUint": t.LocalStateSchema.NumUint, "LocalNumByteSlice": t.LocalStateSchema.NumByteSlice,
		"ExtraProgramPages": uint64(t.ExtraProgramPages), "ApprovalProgram": t.ApprovalProgram, "ClearStateProgram": t.ClearStateProgram,
		"ApprovalProgramPages": pages(t.ApprovalProgram), "NumApprovalProgramPages": uint64(len(pages(t.ApprovalProgram))),
		"ClearStateProgramPages": pages(t.ClearStateProgram), "NumClearStateProgramPages": uint64(len(pages(t.ClearStateProgram))),
		"RekeyTo": t.RekeyTo, "ConfigAsset": uint64(t.ConfigAsset), "ConfigAssetTotal": p.Total, "ConfigAssetDecimals": uint64(p.Decimals), "ConfigAssetDefaultFrozen": p.DefaultFrozen,
		"ConfigAssetUnitName": []byte(p.UnitName), "ConfigAssetName": []byte(p.AssetName), "ConfigAssetURL": []byte(p.URL), "ConfigAssetMetadataHash": p.MetadataHash[:],
		"ConfigAssetManager": p.Manager, "ConfigAssetReserve": p.Reserve, "ConfigAssetFreeze": p.Freeze, "ConfigAssetClawback": p.Clawback,
		"FreezeAsset": uint64(t.FreezeAsset), "FreezeAssetAccount": t.FreezeAccount, "FreezeAssetFrozen": t.AssetFrozen,
		"Logs": logs, "NumLogs": uint64(len(logs)), "LastLog": last, "CreatedAssetID": uint64(ad.ConfigAsset), "CreatedApplicationID": uint64(ad.ApplicationID),
	}
}

// shown is how the generated contract logs a value.
func shown(v any) string {
	switch v := v.(type) {
	case uint64:
		return string(word(v))
	case bool:
		if v {
			return "t"
		}
		return "f"
	case basics.Address:
		return string(v[:])
	}
	return string(v.([]byte))
}

func empty(v any) bool {
	return strings.Trim(shown(v), "\x00f") == ""
}

// reader checks single reads and remembers which fields ever held a value.
type reader struct {
	*world
	groups, traps int
	filled        map[string]bool
}

// ownGlobals are the global fields that have a name of their own in the source.
var ownGlobals = map[string]string{"CurrentApplicationAddress": "app.Address", "CreatorAddress": "app.Creator", "CurrentApplicationID": "app.ID",
	"CallerApplicationID": "app.CallerID", "CallerApplicationAddress": "app.CallerAddress", "ZeroAddress": "Zero()"}

// names lists a field group of the node after checking that the contract
// reads each member with the conversion for the node's own type.
func (r *reader) names(c *compiled, fields avm.FieldGroup, form string) []string {
	r.t.Helper()
	var names []string
	for _, name := range fields.Names {
		if name == "" {
			continue
		}
		spec, ok := fields.SpecByName(name)
		if !ok || spec.Version() > uint64(version) {
			r.t.Fatal("unexpected field", name)
		}
		view := map[string]string{"address": "AddressBytes", "bool": "flag", "uint64": "Itob"}[spec.Type().Name]
		if view == "" && !strings.HasSuffix(spec.Type().Name, "]byte") {
			r.t.Fatal("unexpected type", spec.Type().Name)
		}
		read := fmt.Sprintf(form, name)
		if own := ownGlobals[name]; own != "" && form == "global.%s" {
			read = own
		}
		want := fmt.Sprintf("\tcase %d:\n\t\tLog(%s(%s))\n", spec.Field(), view, read)
		if strings.Contains(form, "Param(") || strings.HasPrefix(form, "Holding(") {
			want = fmt.Sprintf("\tcase %d:\n\t\tv, ok := %s\n\t\tpair(%s(v), ok)\n", spec.Field(), read, view)
		}
		if !strings.Contains(c.source, want) {
			r.t.Fatalf("the contract does not hold %q", want)
		}
		names = append(names, name)
	}
	return names
}

func number(fields avm.FieldGroup, name string) []byte {
	spec, _ := fields.SpecByName(name)
	return word(uint64(spec.Field()))
}

// expect runs a group whose last member logs. No wanted logs mean a trap.
func (r *reader) expect(what string, want []string, group ...tx.Transaction) {
	r.t.Helper()
	res := r.peek(group...)
	r.groups++
	if want == nil {
		r.traps++
		if res.FailureMessage == "" {
			r.t.Fatalf("%s did not trap", what)
		}
		return
	}
	if res.FailureMessage != "" {
		r.t.Fatalf("%s: %s", what, res.FailureMessage)
	}
	if got := res.Txns[len(group)-1].Txn.EvalDelta.Logs; !slices.Equal(got, want) {
		r.t.Fatalf("%s: got %x, want %x", what, got, want)
	}
}

// single is the wanted log of one value. The logs of a call hold at most 1024 bytes.
func (r *reader) single(name string, v any) []string {
	if b, ok := v.([]byte); ok && len(b) > 1024 {
		return nil
	}
	r.filled[name] = r.filled[name] || !empty(v)
	return []string{shown(v)}
}

// used fails for a field that never held anything but zero, unless listed.
func (r *reader) used(names []string, zero ...string) {
	r.t.Helper()
	for _, name := range names {
		if r.filled[name] == slices.Contains(zero, name) {
			r.t.Fatalf("%s: seen with a value %v", name, r.filled[name])
		}
	}
}

func readFields(t *testing.T, use func(r *reader, c *compiled)) {
	c := built(t, "fields")
	w := open(t, "TealGo", c.pair)
	defer w.l.Close()
	create := w.create(0, 0, 0, 0, "")
	create.ExtraProgramPages = 3
	w.must("create", create)
	w.must("fund", w.pay(0, 1_000_000))
	r := &reader{w, 0, 0, map[string]bool{}}
	use(r, c)
	t.Logf("fields: %d groups, %d of them traps", r.groups, r.traps)
}

func (w *world) mint(sender int, name string) tx.Transaction {
	a := tx.Transaction{Type: protocol.AssetConfigTx}
	a.Sender, a.Fee.Raw = w.addrs[sender], 1000
	a.AssetParams = basics.AssetParams{Total: 1000003, Decimals: 6, DefaultFrozen: true, UnitName: "GLD", AssetName: name, URL: "https://example.org",
		Manager: w.addrs[1], Reserve: w.addrs[2], Freeze: w.addrs[3], Clawback: w.addrs[4]}
	copy(a.AssetParams.MetadataHash[:], "metadata of exactly 32 bytes....")
	return a
}

func (w *world) move(sender, to int, id basics.AssetIndex, amount uint64) tx.Transaction {
	a := tx.Transaction{Type: protocol.AssetTransferTx}
	a.Sender, a.Fee.Raw = w.addrs[sender], 1000
	a.XferAsset, a.AssetAmount, a.AssetReceiver = id, amount, w.addrs[to]
	return a
}

func (w *world) register(sender int, last uint64) tx.Transaction {
	a := tx.Transaction{Type: protocol.KeyRegistrationTx}
	a.Sender, a.Fee.Raw = w.addrs[sender], 2_000_000 // eligible for incentives
	crypto.RandBytes(a.VotePK[:])
	crypto.RandBytes(a.SelectionPK[:])
	crypto.RandBytes(a.StateProofPK[:])
	a.VoteFirst, a.VoteLast, a.VoteKeyDilution = 1, basics.Round(last), 77
	return a
}

// Every transaction field of every kind of member against its struct.
func TestM1TransactionFields(t *testing.T) {
	readFields(t, func(r *reader, c *compiled) {
		w := r.world
		made := w.must("mint", w.mint(0, "coin"))
		coin := made.Txns[0].Txn.ApplyData.ConfigAsset
		w.must("join", w.move(7, 7, coin, 0), w.move(8, 8, coin, 0))
		assetSel := method("asset_(uint64,uint64)void")
		subjects := func() []tx.Transaction {
			pay := w.pay(5, 12345)
			pay.CloseRemainderTo, pay.RekeyTo = w.addrs[8], w.addrs[9]
			copy(pay.Lease[:], "a lease of exactly 32 bytes.....")
			closing := w.move(7, 6, coin, 0)
			closing.AssetCloseTo = w.addrs[0]
			claw := w.move(4, 0, coin, 9)
			claw.AssetSender = w.addrs[0]
			freeze := tx.Transaction{Type: protocol.AssetFreezeTx}
			freeze.Sender, freeze.Fee.Raw = w.addrs[3], 1000
			freeze.FreezeAsset, freeze.FreezeAccount, freeze.AssetFrozen = coin, w.addrs[8], true
			leave := tx.Transaction{Type: protocol.KeyRegistrationTx}
			leave.Sender, leave.Fee.Raw, leave.Nonparticipation = w.addrs[9], 1000, true
			change := w.mint(1, "coin")
			change.ConfigAsset = coin
			change.AssetParams = basics.AssetParams{Manager: w.addrs[6]}
			call := w.app(2, assetSel, word(0), word(uint64(coin)))
			call.Accounts, call.ForeignAssets, call.ForeignApps = []basics.Address{w.addrs[6], w.addrs[1]}, []basics.AssetIndex{coin, coin + 1}, []basics.AppIndex{w.id + 1, w.id}
			call.RejectVersion = 9
			enter := w.app(1, "")
			big := w.create(1, 2, 3, 4, "")
			body := "int 1\nreturn\n" + strings.Repeat("byte \"0123456789abcdef0123456789abcdef\"\npop\n", 120)
			big.ApprovalProgram, big.ClearStateProgram, big.ExtraProgramPages = teal(t, version, body), teal(t, version, "int 1"), 3
			big.OnCompletion = tx.OptInOC
			large := w.create(0, 0, 0, 0, "")
			large.ApprovalProgram, large.ClearStateProgram, large.ExtraProgramPages = teal(t, version, "int 1"), teal(t, version, body), 3
			return []tx.Transaction{closing, w.mint(0, "bar"), pay, claw, freeze, w.register(6, 500), leave, change, call, enter, big, large}
		}
		group := subjects()
		idle := w.app(1, "")
		res := w.peek(append(slices.Clone(group), idle)...)
		if res.FailureMessage != "" {
			t.Fatal(res.FailureMessage)
		}
		scalars, arrays := r.names(c, avm.TxnScalarFields, "Group(i).%s"), r.names(c, avm.TxnArrayFields, "Group(i).%s[n]")
		if len(scalars)+len(arrays) != len(transaction(w, res.Txns[0].Txn, 0)) {
			t.Fatal("the model misses a field")
		}
		effects := []string{"NumLogs", "LastLog", "CreatedAssetID", "CreatedApplicationID", "Logs"}
		scalar, element := method("scalar(uint64,uint64)void"), method("element(uint64,uint64,uint64)void")
		run := func(sel string, args ...[]byte) []tx.Transaction {
			return append(slices.Clone(group), w.app(1, sel, args...))
		}
		self := len(group)
		for at := range group {
			for _, name := range scalars {
				read := run(scalar, number(avm.TxnFields, name), word(uint64(at)))
				seen := res
				if name == "TxID" { // it covers the group hash, which depends on the reader
					seen = w.peek(read...)
				}
				want := transaction(w, seen.Txns[at].Txn, at)
				r.expect(fmt.Sprintf("Group(%d).%s", at, name), r.single(name, want[name]), read...)
			}
			for _, name := range arrays {
				list := transaction(w, res.Txns[at].Txn, at)[name].([]any)
				for i := range len(list) + 1 {
					var want []string
					if i < len(list) {
						want = r.single(name, list[i])
					}
					r.expect(fmt.Sprintf("Group(%d).%s[%d]", at, name, i), want, run(element, number(avm.TxnFields, name), word(uint64(at)), word(uint64(i)))...)
				}
				r.expect(name+" at the top index", nil, run(element, number(avm.TxnFields, name), word(uint64(at)), word(top))...)
			}
		}
		for _, name := range scalars {
			read := run(scalar, number(avm.TxnFields, name), word(uint64(self)))
			if slices.Contains(effects, name) {
				r.expect("own "+name, nil, read...)
			} else {
				r.expect("own "+name, r.single(name, transaction(w, w.peek(read...).Txns[self].Txn, self)[name]), read...)
			}
			for _, at := range []uint64{uint64(self) + 1, top} {
				r.expect("missing "+name, nil, run(scalar, number(avm.TxnFields, name), word(at))...)
			}
		}
		for _, name := range arrays {
			r.expect("missing "+name, nil, run(element, number(avm.TxnFields, name), word(uint64(self)+1), word(0))...)
		}
		r.used(append(scalars, arrays...))
	})
}

func TestM1LedgerFields(t *testing.T) {
	readFields(t, func(r *reader, c *compiled) {
		w := r.world
		must := func(group ...tx.Transaction) tx.ApplyData {
			res := w.must("setup", group...)
			return res.Txns[0].Txn.ApplyData
		}
		coin, gone := must(w.mint(0, "coin")).ConfigAsset, must(w.mint(1, "gone")).ConfigAsset
		drop := w.mint(1, "gone")
		drop.ConfigAsset, drop.AssetParams = gone, basics.AssetParams{}
		must(drop)
		must(w.move(4, 4, coin, 0))
		must(func() tx.Transaction {
			a := w.pay(4, 0)
			a.Receiver, a.RekeyTo = w.addrs[4], w.addrs[4]
			return a
		}())
		rekey := w.pay(6, 0)
		rekey.RekeyTo = w.addrs[5]
		must(w.register(6, 5000))
		must(rekey)
		// This application fills the rare parameters, its account owns a box.
		other := w.create(3, 4, 5, 6, "")
		other.Sender = w.addrs[4]
		other.OnCompletion = tx.OptInOC
		other.ApprovalProgram = teal(t, version, `txn NumAppArgs
bz done
int 1
app_params_set AppForeignBoxReads
int 1
app_params_set AppFamilyBoxAccess
byte "box"
int 10
box_create
pop
done:
int 1`)
		other.ClearStateProgram = teal(t, version, "int 1")
		app := must(other).ApplicationID
		fund := w.pay(4, 10_000_000)
		fund.Receiver = app.Address()
		must(fund)
		fill := w.app(4, "00")
		fill.ApplicationID, fill.Boxes = app, []tx.BoxRef{{Name: []byte("box")}}
		must(fill)
		update := w.app(1, "") // not the creator, so it becomes the sponsor
		update.ApplicationID, update.OnCompletion = app, tx.UpdateApplicationOC
		update.ApprovalProgram, update.ClearStateProgram = other.ApprovalProgram, other.ClearStateProgram
		update.ExtraProgramPages = 2
		update.GlobalStateSchema = basics.StateSchema{NumUint: 7, NumByteSlice: 8}
		must(update)
		lost := w.create(0, 0, 0, 0, "")
		lost.ApprovalProgram, lost.ClearStateProgram = teal(t, version, "int 1"), teal(t, version, "int 1")
		deleted := must(lost).ApplicationID
		remove := w.app(0, "")
		remove.ApplicationID, remove.OnCompletion = deleted, tx.DeleteApplicationOC
		must(remove)
		// Voter data come from a balance round 320 rounds back.
		tick := w.pay(5, 0)
		tick.Receiver = w.addrs[5]
		for range 330 {
			must(tick)
		}
		tick.Fee.Raw = 5000
		w.propose(6, tick)

		nobody := basics.Address(crypto.Hash([]byte("nobody")))
		refer := func(sel string, args ...[]byte) tx.Transaction {
			a := w.app(2, sel, args...)
			for _, arg := range args {
				if len(arg) == 32 {
					a.Accounts = []basics.Address{basics.Address(arg)}
				}
			}
			a.ForeignAssets = []basics.AssetIndex{coin, gone}
			a.ForeignApps = []basics.AppIndex{app, deleted}
			return a
		}
		// lookups checks one field group for one subject. A nil model means that
		// the subject does not exist. always marks groups with a value anyway.
		lookups := func(sig, rawSig, form string, fields avm.FieldGroup, model map[string]any, found, always bool, args ...[]byte) {
			t.Helper()
			for _, name := range r.names(c, fields, form) {
				spec, _ := fields.SpecByName(name)
				isWord := map[string]bool{"uint64": true, "bool": true}[spec.Type().Name]
				v, known := model[name]
				if !found && !always {
					v, known = map[string]any{"uint64": uint64(0), "bool": false, "address": basics.Address{}}[spec.Type().Name], true
					if v == nil {
						v = []byte{}
					}
				}
				if !known {
					t.Fatal("the model misses", name)
				}
				in := append([][]byte{number(fields, name)}, args...)
				want := r.single(name, v)
				if want != nil {
					want = append(want, shown(found))
				}
				r.expect(fmt.Sprintf("%s of %x", fmt.Sprintf(form, name), args), want, refer(method(sig), in...))
				if rawSig == "" {
					continue
				}
				if want != nil && !found && !always {
					want[0], isWord = shown(uint64(0)), true // the AVM's own answer
				} else if on, ok := v.(bool); ok {
					want[0] = shown(map[bool]uint64{true: 1}[on])
				}
				kind := func(on bool) [][]byte { return append([][]byte{encode(t, "bool", on)}, in...) }
				r.expect(fmt.Sprintf(form, name)+" raw", want, refer(method(rawSig), kind(isWord)...))
				r.expect(fmt.Sprintf(form, name)+" raw of the other kind", nil, refer(method(rawSig), kind(!isWord)...))
			}
		}

		owner := w.account(w.addrs[0])
		asset := func(id basics.AssetIndex) map[string]any {
			p, ok := owner.AssetParams[id]
			if !ok {
				return nil
			}
			return map[string]any{"AssetTotal": p.Total, "AssetDecimals": uint64(p.Decimals), "AssetDefaultFrozen": p.DefaultFrozen, "AssetUnitName": []byte(p.UnitName),
				"AssetName": []byte(p.AssetName), "AssetURL": []byte(p.URL), "AssetMetadataHash": p.MetadataHash[:], "AssetManager": p.Manager, "AssetReserve": p.Reserve,
				"AssetFreeze": p.Freeze, "AssetClawback": p.Clawback, "AssetCreator": w.addrs[0]}
		}
		for _, id := range []basics.AssetIndex{coin, gone} {
			m := asset(id)
			lookups("asset_(uint64,uint64)void", "assetRaw(bool,uint64,uint64)void", "AssetParam(id, %s)", avm.AssetParamsFields, m, m != nil, false, word(uint64(id)))
		}
		for _, who := range []basics.Address{w.addrs[0], w.addrs[4], w.addrs[7], nobody} {
			h, ok := w.account(who).Assets[coin]
			m := map[string]any{"AssetBalance": h.Amount, "AssetFrozen": h.Frozen}
			lookups("holding(uint64,address,uint64)void", "holdingRaw(bool,uint64,address,uint64)void", "Holding(who, id, %s)", avm.AssetHoldingFields, m, ok, false, who[:], word(uint64(coin)))
		}
		for _, id := range []basics.AppIndex{app, w.id, 0, deleted} {
			real, creator := id, w.addrs[4]
			if id != app {
				creator = w.addrs[0]
			}
			if id == 0 { // the current application
				real = w.id
			}
			p, ok := w.account(creator).AppParams[real]
			m := map[string]any{"AppApprovalProgram": p.ApprovalProgram, "AppClearStateProgram": p.ClearStateProgram, "AppGlobalNumUint": p.GlobalStateSchema.NumUint,
				"AppGlobalNumByteSlice": p.GlobalStateSchema.NumByteSlice, "AppLocalNumUint": p.LocalStateSchema.NumUint, "AppLocalNumByteSlice": p.LocalStateSchema.NumByteSlice,
				"AppExtraProgramPages": uint64(p.ExtraProgramPages), "AppCreator": creator, "AppAddress": real.Address(), "AppVersion": p.Version, "AppSizeSponsor": p.SizeSponsor,
				"AppForeignBoxReads": p.ForeignBoxReads, "AppFamilyBoxAccess": p.FamilyBoxAccess}
			lookups("app_(uint64,uint64)void", "appRaw(bool,uint64,uint64)void", "AppParam(id, %s)", avm.AppParamsFields, m, ok, false, word(uint64(id)))
		}
		next := w.l.Latest() + 1
		proto := config.Consensus[w.proto]
		voters := agreement.BalanceRound(next, proto)
		for _, who := range []basics.Address{w.addrs[0], w.addrs[1], w.addrs[4], w.addrs[6], app.Address(), nobody} {
			a := w.upcoming(who)
			schema := a.TotalAppSchema
			m := map[string]any{"AcctBalance": a.MicroAlgos.Raw, "AcctMinBalance": a.MinBalance(proto.BalanceRequirements()).Raw, "AcctAuthAddr": a.AuthAddr,
				"AcctTotalNumUint": schema.NumUint, "AcctTotalNumByteSlice": schema.NumByteSlice, "AcctTotalExtraAppPages": uint64(a.TotalExtraAppPages),
				"AcctTotalAppsCreated": uint64(len(a.AppParams)), "AcctTotalAppsOptedIn": uint64(len(a.AppLocalStates)), "AcctTotalAssetsCreated": uint64(len(a.AssetParams)),
				"AcctTotalAssets": uint64(len(a.Assets)), "AcctTotalBoxes": a.TotalBoxes, "AcctTotalBoxBytes": a.TotalBoxBytes, "AcctIncentiveEligible": a.IncentiveEligible,
				"AcctLastProposed": uint64(a.LastProposed), "AcctLastHeartbeat": uint64(a.LastHeartbeat)}
			lookups("account_(uint64,address)void", "accountRaw(bool,uint64,address)void", "AccountParam(who, %s)", avm.AcctParamsFields, m, a.MicroAlgos.Raw > 0, true, who[:])
			o, e := w.l.LookupAgreement(voters, who)
			check(t, e)
			m = map[string]any{"VoterBalance": o.MicroAlgosWithRewards.Raw, "VoterIncentiveEligible": o.IncentiveEligible}
			lookups("voter(uint64,address)void", "", "VoterParam(who, %s)", avm.VoterParamsFields, m, o.MicroAlgosWithRewards.Raw > 0, true, who[:])
		}
		// Nothing below is available to the call.
		zero := number(avm.AssetParamsFields, "AssetTotal")
		stranger := w.app(2, method("asset_(uint64,uint64)void"), zero, word(uint64(coin)))
		r.expect("unavailable asset", nil, stranger)
		stranger = w.app(2, method("holding(uint64,address,uint64)void"), zero, w.addrs[4][:], word(uint64(coin)))
		stranger.ForeignAssets = []basics.AssetIndex{coin}
		r.expect("unavailable account", nil, stranger)
		stranger = w.app(2, method("app_(uint64,uint64)void"), zero, word(uint64(app)))
		r.expect("unavailable application", nil, stranger)
		stranger = w.app(2, method("account_(uint64,address)void"), zero, w.addrs[4][:])
		r.expect("unavailable account parameters", nil, stranger)
		stranger = w.app(2, method("voter(uint64,address)void"), zero, w.addrs[4][:])
		r.expect("unavailable voter", nil, stranger)

		blocks := r.names(c, avm.BlockFields, "Block(round, %s)")
		blockSel := method("blocks(uint64,uint64)void")
		for _, round := range []basics.Round{1, 5, w.l.Latest()} {
			h, e := w.l.BlockHdr(round)
			check(t, e)
			m := map[string]any{"BlkSeed": h.Seed[:], "BlkTimestamp": uint64(h.TimeStamp), "BlkProposer": h.Proposer, "BlkFeesCollected": h.FeesCollected.Raw, "BlkBonus": h.Bonus.Raw,
				"BlkBranch": h.Branch[:], "BlkFeeSink": h.FeeSink, "BlkProtocol": []byte(h.CurrentProtocol), "BlkTxnCounter": h.TxnCounter, "BlkProposerPayout": h.ProposerPayout.Raw,
				"BlkBranch512": h.Branch512[:], "BlkSha512_256TxnCommitment": h.NativeSha512_256Commitment[:], "BlkSha256TxnCommitment": h.Sha256Commitment[:], "BlkSha512TxnCommitment": h.Sha512Commitment[:]}
			if len(m) != len(blocks) {
				t.Fatal("the block model misses a field")
			}
			for _, name := range blocks {
				r.expect(name, r.single(name, m[name]), w.app(1, blockSel, number(avm.BlockFields, name), word(uint64(round))))
			}
		}
		for _, round := range []uint64{0, uint64(next), top} {
			for _, name := range blocks {
				r.expect(name+" outside the window", nil, w.app(1, blockSel, number(avm.BlockFields, name), word(round)))
			}
		}

		// Globals are read directly and through a caller, which forwards two arguments.
		relay := w.create(0, 0, 0, 0, "")
		relay.ApprovalProgram = teal(t, version, `txn NumAppArgs
bz done
itxn_begin
int appl
itxn_field TypeEnum
int 0
itxn_field Fee
txna Applications 1
itxn_field ApplicationID
txna ApplicationArgs 0
itxn_field ApplicationArgs
txna ApplicationArgs 1
itxn_field ApplicationArgs
itxn_submit
done:
int 1`)
		relay.ClearStateProgram = teal(t, version, "int 1")
		caller := must(relay).ApplicationID
		globals := r.names(c, avm.GlobalFields, "global.%s")
		sel := method("globals(uint64)void")
		h, e := w.l.BlockHdr(w.l.Latest())
		check(t, e)
		m := map[string]any{"MinTxnFee": proto.MinTxnFee, "MinBalance": proto.MinBalance, "MaxTxnLife": proto.MaxTxnLife, "ZeroAddress": basics.Address{}, "GroupSize": uint64(3),
			"LogicSigVersion": proto.LogicSigVersion, "Round": uint64(h.Round) + 1, "LatestTimestamp": uint64(h.TimeStamp), "CurrentApplicationID": uint64(w.id), "CreatorAddress": w.addrs[0],
			"CurrentApplicationAddress": w.id.Address(), "CallerApplicationID": uint64(0), "CallerApplicationAddress": basics.Address{}, "AssetCreateMinBalance": proto.MinBalance,
			"AssetOptInMinBalance": proto.MinBalance, "GenesisHash": gh[:], "PayoutsEnabled": proto.Payouts.Enabled, "PayoutsGoOnlineFee": proto.Payouts.GoOnlineFee,
			"PayoutsPercent": proto.Payouts.Percent, "PayoutsMinBalance": proto.Payouts.MinBalance, "PayoutsMaxBalance": proto.Payouts.MaxBalance}
		for _, name := range globals {
			f := number(avm.GlobalFields, name)
			group := []tx.Transaction{w.pay(3, 1), w.pay(4, 1), w.app(1, sel, f)}
			res := w.peek(group...)
			if res.FailureMessage != "" {
				t.Fatal(name, res.FailureMessage)
			}
			switch name {
			case "GroupID":
				id := res.Txns[2].Txn.Txn.Group
				if got := logs3(res); got != string(id[:]) || id.IsZero() {
					t.Fatalf("GroupID %x", got)
				}
				r.filled[name] = true
				r.expect("GroupID alone", []string{string(make([]byte, 32))}, w.app(1, sel, f))
				continue
			case "OpcodeBudget":
				// One call starts with 700 units and has spent some of them.
				if got := bytes.Compare([]byte(logs3(res)), word(700)); got >= 0 || logs3(res) < string(word(300)) {
					t.Fatalf("budget %x", logs3(res))
				}
				r.filled[name] = true
				continue
			}
			r.expect(name, r.single(name, m[name]), group...)
			if !strings.HasPrefix(name, "Caller") {
				continue
			}
			call := w.app(1, sel, f)
			call.ApplicationID, call.ForeignApps, call.Fee.Raw = caller, []basics.AppIndex{w.id}, 2000
			res = w.peek(call)
			if res.FailureMessage != "" {
				t.Fatal(name, res.FailureMessage)
			}
			inner := res.Txns[0].Txn.EvalDelta.InnerTxns[0].EvalDelta.Logs
			at := caller.Address()
			want := map[string]string{"CallerApplicationID": string(word(uint64(caller))), "CallerApplicationAddress": string(at[:])}[name]
			if len(inner) != 1 || inner[0] != want {
				t.Fatalf("%s: %x", name, inner)
			}
			r.filled[name] = true
		}
		var all []string
		for _, g := range []avm.FieldGroup{avm.AssetHoldingFields, avm.AssetParamsFields, avm.AppParamsFields, avm.AcctParamsFields, avm.VoterParamsFields, avm.BlockFields, avm.GlobalFields} {
			all = append(all, slices.DeleteFunc(slices.Clone(g.Names), func(s string) bool { return s == "" })...)
		}
		r.used(all, "ZeroAddress")
	})
}

func logs3(r simulation.TxnGroupResult) string { return r.Txns[2].Txn.EvalDelta.Logs[0] }
