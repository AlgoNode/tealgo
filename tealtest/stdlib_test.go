package tealtest_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/encoding/msgpack"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// The tests TestStdlib call the packages accounts, asa, bin, bits, crypto, fixed,
// globals, group, guard, math, scratch, send and tx through the contract
// stdlib/testdata/exercise.go, and lsig through signer.go. The other packages have
// tests of their own.
//
// Expected values come from transactions, the ledger and Go arithmetic of the
// test, never from the contract. Each complaint starts with WRONG and names the
// library function. stdlib/mutants.sh plants a defect in that function and looks
// for the name.

// exam is a node with one contract on it. Its accounts have numbers.
type exam struct {
	t       *testing.T
	node    *tealtest.Node
	version int
	app     *tealtest.App
	id      types.AppIndex
	addrs   []types.Address
	keys    []ed25519.PrivateKey
	count   *int
}

// examine runs a test for both targets on a private node each. The account 0
// deploys the contract and gives it some money.
func examine(t *testing.T, name string, money types.MicroAlgos, use func(t *testing.T, l exam)) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			l := exam{t: t, node: tealtest.StartAVM(t, version), version: version, count: new(int)}
			for range 10 {
				a := l.node.Account(t, 1_000_000_000)
				l.addrs, l.keys = append(l.addrs, a.Address), append(l.keys, a.PrivateKey)
			}
			l.app = l.deploy("../stdlib/testdata/" + name + ".go")
			l.id = types.AppIndex(l.app.ID)
			l.must("fund", l.pay(0, money))
			use(t, l)
			t.Logf("%d groups", *l.count)
		})
	}
}

func stdlib(t *testing.T, money types.MicroAlgos, use func(t *testing.T, l exam)) {
	examine(t, "exercise", money, use)
}

func (l exam) deploy(path string) *tealtest.App {
	l.t.Helper()
	c := tealtest.BuildWith(l.t, path, compiler.Options{AVM: l.version})
	return must[*tealtest.App](l.t)(l.node.Create(c, crypto.Account{Address: l.addrs[0], PrivateKey: l.keys[0]}, ""))
}

func (l exam) check(err error) {
	l.t.Helper()
	if err != nil {
		l.t.Fatal(err)
	}
}

func (l exam) wrong(name, format string, args ...any) {
	l.t.Helper()
	l.t.Errorf("WRONG %s: %s", name, fmt.Sprintf(format, args...))
}

func (l exam) self() types.Address { return l.app.Address() }
func (l exam) latest() types.Round { return types.Round(l.node.Round(l.t)) }

func word(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n) }
func blob(b []byte) []byte { return append(binary.BigEndian.AppendUint16(nil, uint16(len(b))), b...) }

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// method is the selector of a signature, without code of the compiler.
func method(signature string) []byte {
	sum := sha512.Sum512_256([]byte(signature))
	return sum[:4]
}

func (l exam) encode(kind string, v any) []byte {
	l.t.Helper()
	return must[[]byte](l.t)(must[abi.Type](l.t)(abi.TypeOf(kind)).Encode(v))
}

// The transactions of the test. Each has the lowest fee.
func (l exam) tx(kind types.TxType, sender int) types.Transaction {
	return types.Transaction{Type: kind, Header: types.Header{Sender: l.addrs[sender], Fee: 1000}}
}

func (l exam) bare(sender int) types.Transaction {
	a := l.tx(types.ApplicationCallTx, sender)
	a.ApplicationID = l.id
	return a
}

func (l exam) call(sig string, args ...[]byte) types.Transaction {
	a := l.bare(1)
	a.ApplicationArgs = append([][]byte{method(sig)}, args...)
	return a
}

func (l exam) pay(sender int, amount types.MicroAlgos) types.Transaction {
	a := l.tx(types.PaymentTx, sender)
	a.Receiver, a.Amount = l.self(), amount
	return a
}

func (l exam) mint(sender int, name string) types.Transaction {
	a := l.tx(types.AssetConfigTx, sender)
	a.AssetParams = types.AssetParams{Total: 1000003, Decimals: 6, DefaultFrozen: true, UnitName: "GLD", AssetName: name, URL: "https://example.org",
		Manager: l.addrs[1], Reserve: l.addrs[2], Freeze: l.addrs[3], Clawback: l.addrs[4]}
	copy(a.AssetParams.MetadataHash[:], "metadata of exactly 32 bytes....")
	return a
}

func (l exam) move(sender, to int, id types.AssetIndex, amount uint64) types.Transaction {
	a := l.tx(types.AssetTransferTx, sender)
	a.XferAsset, a.AssetAmount, a.AssetReceiver = id, amount, l.addrs[to]
	return a
}

// calls adds that many calls of the bare method before a group, for budget.
func (l exam) calls(n int, group ...types.Transaction) []types.Transaction {
	var out []types.Transaction
	for i := range n {
		out = append(out, l.bare(2+i%4))
	}
	return append(out, group...)
}

// signature is the program of a contract account with its two arguments. A
// transaction without them is signed by the key of its sender.
type signature struct {
	program []byte
	args    [][]byte
}

// simulate gives the group its hash and the signatures. An error is one of the
// node, before any program of an application runs.
func (l exam) simulate(group []types.Transaction, by *signature) (models.SimulateTransactionGroupResult, []byte, error) {
	l.t.Helper()
	*l.count++
	hash := must[types.SuggestedParams](l.t)(l.node.Algod.SuggestedParams().Do(context.Background())).GenesisHash
	for i := range group {
		a := &group[i]
		copy(a.GenesisHash[:], hash)
		if a.Group = (types.Digest{}); a.FirstValid == 0 {
			a.FirstValid, a.LastValid = l.latest()+1, l.latest()+101
		}
	}
	if len(group) > 1 {
		id := must[types.Digest](l.t)(crypto.ComputeGroupID(group))
		for i := range group {
			group[i].Group = id
		}
	}
	var request models.SimulateRequestTransactionGroup
	var raw []byte
	for i, a := range group {
		var s types.SignedTxn
		if by != nil {
			s = types.SignedTxn{Txn: a, Lsig: types.LogicSig{Logic: by.program, Args: by.args[2*i : 2*i+2]}}
			raw = append(raw, msgpack.Encode(&s)...)
		} else {
			_, b, err := crypto.SignTransaction(l.keys[slices.Index(l.addrs, a.Sender)], a)
			l.check(err)
			l.check(msgpack.Decode(b, &s))
			raw = append(raw, b...)
		}
		request.Txns = append(request.Txns, s)
	}
	r, err := l.node.Algod.SimulateTransaction(models.SimulateRequest{TxnGroups: []models.SimulateRequestTransactionGroup{request}}).Do(context.Background())
	if err != nil {
		return models.SimulateTransactionGroupResult{}, nil, err
	}
	return r.TxnGroups[0], raw, nil
}

// once simulates a group whose members keep their validity, note and lease.
// The ledger stays as it is, so a member can close or rekey its account.
func (l exam) once(name string, group []types.Transaction) models.SimulateTransactionGroupResult {
	l.t.Helper()
	r, _, err := l.simulate(group, nil)
	if err != nil {
		l.t.Fatal(name, err)
	}
	return r
}

// run simulates a group and sends it if it passes, so the ledger moves on.
func (l exam) run(name string, group ...types.Transaction) models.SimulateTransactionGroupResult {
	l.t.Helper()
	for i := range group {
		a := &group[i]
		a.FirstValid, a.LastValid, a.Note = 0, 0, fmt.Appendf(nil, "%d/%d", *l.count, i)
	}
	r, raw, err := l.simulate(group, nil)
	if err == nil && r.FailureMessage == "" {
		_, err = l.node.Algod.SendRawTransaction(raw).Do(context.Background())
	}
	if err != nil {
		l.t.Fatal(name, err)
	}
	return r
}

func (l exam) must(name string, group ...types.Transaction) models.SimulateTransactionGroupResult {
	l.t.Helper()
	r := l.run(name, group...)
	if r.FailureMessage != "" {
		l.t.Fatal(name, r.FailureMessage)
	}
	return r
}

// minted is the number of the asset that the first member of a group made.
func minted(r models.SimulateTransactionGroupResult) types.AssetIndex {
	return types.AssetIndex(r.TxnResults[0].TxnResult.AssetIndex)
}

// neighbour is another application.
func (l exam) neighbour() types.AppIndex {
	l.t.Helper()
	return types.AppIndex(l.deploy("testdata/neighbour.go").ID)
}

func (l exam) account(who types.Address) models.Account {
	l.t.Helper()
	return must[models.Account](l.t)(l.node.Algod.AccountInformation(who.String()).Do(context.Background()))
}

// holds returns the units of an asset, and whether they are frozen and there is
// a holding at all.
func (l exam) holds(who types.Address, id types.AssetIndex) (units uint64, frozen, ok bool) {
	l.t.Helper()
	for _, h := range l.account(who).Assets {
		if h.AssetId == uint64(id) {
			return h.Amount, h.IsFrozen, true
		}
	}
	return 0, false, false
}

func (l exam) units(who types.Address, id types.AssetIndex) uint64 {
	l.t.Helper()
	n, _, _ := l.holds(who, id)
	return n
}

// same compares the results of one call. A byte[] has the wire form of a string.
func (l exam) same(names, kind string, want []any, r models.SimulateTransactionGroupResult, member int) {
	l.t.Helper()
	if r.FailureMessage != "" {
		l.wrong(names, "no result: %s", r.FailureMessage)
		return
	}
	l.logged(names, kind, want, r.TxnResults[member].TxnResult.Logs)
}

func (l exam) logged(names, kind string, want []any, logs [][]byte) {
	l.t.Helper()
	name := strings.Fields(names)
	if len(logs) != 1 || !bytes.HasPrefix(logs[0], []byte("\x15\x1f\x7c\x75")) {
		l.wrong(names, "no result: %x", logs)
		return
	}
	v, err := must[abi.Type](l.t)(abi.TypeOf(kind)).Decode(logs[0][4:])
	if err != nil {
		l.wrong(names, "%x: %v", logs[0], err)
		return
	}
	got, ok := v.([]any)
	if !ok || kind[0] != '(' {
		got = []any{v}
	}
	if len(got) != len(name) || len(want) != len(name) {
		l.t.Fatalf("%s: %d names, %d results, %d expected", names, len(name), len(got), len(want))
	}
	for i := range name {
		if a, b := fmt.Sprintf("%x", got[i]), fmt.Sprintf("%x", want[i]); a != b {
			l.wrong(name[i], "result %s, want %s", a, b)
		}
	}
}

// answers runs a group. Its last member calls the contract.
func (l exam) answers(names, kind string, want []any, group ...types.Transaction) {
	l.t.Helper()
	l.same(names, kind, want, l.run(names, group...), len(group)-1)
}

// refuses expects that the contract fails at this operation or assertion, not at
// another one. An assertion has its message, any other operation its source.
func (l exam) refuses(name, site string, group ...types.Transaction) {
	l.t.Helper()
	text := l.run(name, group...).FailureMessage
	var f *tealtest.Failure
	if text == "" {
		l.wrong(name, "passes, want a failure at %q", site)
	} else if !errors.As(l.node.Explain(errors.New(text)), &f) || f.App != uint64(l.id) || strings.Contains(text, "budget exceeded") {
		l.wrong(name, "want a failure at %q: %s", site, text)
	} else if source := strings.Join(strings.Fields(f.Source), " "); f.Message != site && source != site {
		l.wrong(name, "fails at %q %q, want %q: %s", source, f.Message, site, text)
	}
}

// passes expects that a member group meets all checks. It leaves no trace.
func (l exam) passes(name string, group ...types.Transaction) {
	l.t.Helper()
	if r := l.once(name, group); r.FailureMessage != "" {
		l.wrong(name, "%s", r.FailureMessage)
	}
}

// each runs calls of one function in groups and compares every answer.
func (l exam) each(name string, want []uint64, calls []types.Transaction) {
	l.t.Helper()
	for from := 0; from < len(calls); from += 16 {
		group := calls[from:min(from+16, len(calls))]
		r := l.run(name, group...)
		for i := range group {
			l.same(name, "uint64", []any{want[from+i]}, r, i)
		}
	}
}

// inner expects one inner transaction with exactly these fields. Without a fee
// in them the caller must pay for it: the contract never does.
func (l exam) inner(name string, want, call types.Transaction) models.SimulateTransactionGroupResult {
	l.t.Helper()
	short, site := call, "InnerSubmit()"
	if short.Fee = 1000; submits[name] != "" {
		site = submits[name]
	}
	if want.Fee == 0 {
		l.refuses(name, site, short)
	}
	r := l.run(name, call)
	if r.FailureMessage != "" {
		l.wrong(name, "%s", r.FailureMessage)
		return r
	}
	list := r.TxnResults[0].TxnResult.InnerTxns
	if len(list) != 1 {
		l.wrong(name, "%d inner transactions", len(list))
		return r
	}
	got := list[0].Transaction.Txn
	got.FirstValid, got.LastValid, got.GenesisHash = 0, 0, types.Digest{}
	want.Sender = l.self()
	if !reflect.DeepEqual(got, want) {
		l.wrong(name, "inner transaction %+v, want %+v", got, want)
	}
	return r
}

// vault is the contract account of a signature program, with some money.
type vault struct {
	exam
	program []byte
	address types.Address
}

func (l exam) vault(name string) vault {
	l.t.Helper()
	program := tealtest.BuildWith(l.t, "../stdlib/testdata/"+name+".go", compiler.Options{AVM: l.version}).Files["program.bin"]
	v := vault{l, program, crypto.LogicSigAddress(types.LogicSig{Logic: program})}
	l.node.Pay(l.t, v.address, 5_000_000)
	return v
}

// decides signs every member of a group with the program and its two arguments,
// and expects that the program accepts them all, or refuses one.
func (v vault) decides(name string, args [][]byte, group []types.Transaction, ok bool) {
	v.t.Helper()
	for i := range group {
		group[i].Sender = v.address
	}
	r, _, err := v.simulate(group, &signature{v.program, args})
	v.check(err)
	if text := r.FailureMessage; text != "" && !strings.Contains(text, "rejected by logic") {
		v.t.Fatal(name, text) // no fault of the program
	}
	if (r.FailureMessage == "") != ok {
		v.t.Errorf("WRONG %s: signature accepts %x: %t", name, args, !ok)
	}
}

const (
	optIn    = "itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})"
	destroys = "itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0})"
	// The harness gives the source of a failure on one line.
	creates = "itxn.Submit(itxn.AssetConfig{ Total: total, Decimals: uint64(decimals), Name: bytes(name), UnitName: bytes(symbol), " +
		"DefaultFrozen: frozen, Manager: self, Reserve: self, Freeze: self, Clawback: self, Fee: 0, })"
)

// submits names the statement of the functions that write a literal.
var submits = map[string]string{"asa.OptIn": optIn, "asa.Destroy": destroys, "asa.Create": creates, "asa.CreateWithDefaultFrozen": creates,
	"send.Payment": "itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: fee})",
	"send.Asset":   "itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: to, Amount: amount, Fee: fee})"}

func kindOf(a types.Transaction) uint64 {
	return map[types.TxType]uint64{"pay": 1, "keyreg": 2, "acfg": 3, "axfer": 4, "afrz": 5, "appl": 6}[a.Type]
}

func TestStdlibGroup(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		const names = "group.TxnSender group.TxnReceiver group.TxnAmount group.TxnAssetReceiver group.TxnAssetAmount group.TxnAssetID group.TxnApplicationID group.TxnFee group.TxnTypeEnum group.TxnRekeyTo group.TxnCloseRemainderTo group.TxnAssetCloseTo group.Size"
		const kind = "(address,address,uint64,address,uint64,uint64,uint64,uint64,uint64,address,address,address,uint64)"
		member := func(i int) types.Transaction { return l.call("member(uint64)"+kind, word(uint64(i))) }
		look := func(i int, group []types.Transaction) {
			r := l.once("group", group)
			a := group[i]
			l.same(names, kind, []any{a.Sender[:], a.Receiver[:], a.Amount, a.AssetReceiver[:], a.AssetAmount, uint64(a.XferAsset),
				uint64(a.ApplicationID), a.Fee, kindOf(a), a.RekeyTo[:], a.CloseRemainderTo[:], a.AssetCloseTo[:], uint64(len(group))},
				r, len(group)-1)
		}
		mint := l.mint(0, "coin")
		mint.AssetParams.DefaultFrozen = false
		id := minted(l.must("mint", mint))
		for _, i := range []int{6, 7, 8} {
			l.must("join", l.move(i, i, id, 0))
		}
		l.must("issue", l.move(0, 6, id, 500))
		other := l.tx(types.ApplicationCallTx, 0)
		other.ApplicationID = l.neighbour()
		// No two fields of a member have the same value.
		pay := l.pay(2, 1_234_567)
		pay.Receiver, pay.CloseRemainderTo, pay.RekeyTo, pay.Fee = l.addrs[3], l.addrs[4], l.addrs[5], 1111
		move := l.move(6, 7, id, 17)
		move.AssetCloseTo, move.RekeyTo, move.Fee = l.addrs[8], l.addrs[9], 1222
		config := l.tx(types.AssetConfigTx, 1)
		config.Fee, config.ConfigAsset, config.AssetParams = 1333, id, mint.AssetParams
		freeze := l.tx(types.AssetFreezeTx, 3)
		freeze.Fee, freeze.FreezeAsset, freeze.FreezeAccount, freeze.AssetFrozen = 1444, id, l.addrs[7], true
		offline := l.tx(types.KeyRegistrationTx, 4)
		offline.Fee = 1555
		other.Fee, other.RekeyTo = 1666, l.addrs[8]
		for i := range 7 {
			self := member(i)
			self.Fee = 1777
			look(i, []types.Transaction{pay, move, config, freeze, offline, other, self})
		}
		look(0, []types.Transaction{member(0)})
		full := l.calls(15, member(9))
		for i := range full {
			full[i].Note = []byte{byte(i)}
		}
		look(9, full)
		l.refuses("group.TxnSender", "Group(i).Sender", member(1))
		l.refuses("group.TxnSender", "Group(i).Sender", pay, l.call("member(uint64)"+kind, word(1<<32)))
	})
}

func TestStdlibTx(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		const names = "tx.Sender tx.Fee tx.FirstValid tx.LastValid tx.Note tx.Lease tx.TypeEnum tx.GroupIndex tx.ID tx.RekeyTo tx.CloseRemainderTo tx.AssetCloseTo tx.ApplicationID tx.OnCompletion tx.NumAppArgs"
		const kind = "(address,uint64,uint64,uint64,string,string,uint64,uint64,string,address,address,address,uint64,uint64,uint64)"
		sig := "current(uint64,byte[])" + strings.ReplaceAll(kind, "string", "byte[]")
		id := minted(l.must("mint", l.mint(0, "coin")))
		l.must("join", l.move(6, 6, id, 0))
		l.must("join", l.move(8, 8, id, 0))
		// The members around the call have other values in every field.
		pay := l.pay(2, 5)
		pay.CloseRemainderTo, pay.RekeyTo, pay.Fee, pay.Note, pay.Lease = l.addrs[4], l.addrs[5], 1111, []byte("pay"), sha256.Sum256([]byte("pay"))
		move := l.move(6, 6, id, 0)
		move.AssetCloseTo, move.Fee = l.addrs[8], 1222
		for _, on := range []types.OnCompletion{types.NoOpOC, types.OptInOC} {
			for at := range 3 {
				a := l.call(sig, word(3), blob([]byte("argument")))
				a.OnCompletion, a.Fee, a.Note = on, 1777, []byte("a note of the call")
				a.FirstValid, a.LastValid = l.latest()-1, l.latest()+50 // the round differs from both
				a.Lease, a.RekeyTo = sha256.Sum256([]byte("lease")), l.addrs[7]
				group := slices.Insert([]types.Transaction{pay, move}, at, a)
				if on == types.OptInOC && at == 0 {
					group = group[:1]
				}
				r := l.once("current", group)
				a = group[at]
				sum, zero := crypto.TransactionID(a), make([]byte, 32) // a call cannot close an account
				l.same(names, kind, []any{a.Sender[:], a.Fee, uint64(a.FirstValid), uint64(a.LastValid), a.Note, a.Lease[:], kindOf(a), uint64(at), sum[:],
					a.RekeyTo[:], zero, zero, uint64(l.id), uint64(on), uint64(len(a.ApplicationArgs))}, r, at)
			}
		}
		const argument = "argument(uint64,byte[])byte[]"
		for i, want := range [][]byte{method(argument), word(1), blob([]byte("text"))} {
			l.answers("tx.AppArg", "string", []any{want}, l.call(argument, word(uint64(i)), blob([]byte("text"))))
			if i == 1 && !bytes.Equal(want, word(uint64(i))) {
				t.Fatal("the argument is its own index")
			}
		}
		l.refuses("tx.AppArg", "txn.ApplicationArgs[i]", l.call(argument, word(3), blob(nil)))
		closes(l)
	})
}

// closes calls the program of a contract account that closes itself.
func closes(l exam) {
	v := l.vault("signature")
	id := minted(l.must("mint", l.mint(0, "coin")))
	l.must("join", l.move(8, 8, id, 0))
	pay, move := l.pay(1, 5), l.move(1, 1, id, 0)
	pay.CloseRemainderTo, move.AssetCloseTo = l.addrs[4], l.addrs[8]
	pay.Receiver, move.AssetReceiver = l.addrs[3], v.address
	zero := make([]byte, 32)
	join := l.move(1, 1, id, 0)
	join.AssetReceiver = v.address
	four, eight := l.addrs[4][:], l.addrs[8][:]
	v.decides("tx.CloseRemainderTo", [][]byte{four, zero}, []types.Transaction{pay}, true)
	v.decides("tx.CloseRemainderTo", [][]byte{zero, zero}, []types.Transaction{pay}, false)
	v.decides("tx.CloseRemainderTo", [][]byte{zero, four}, []types.Transaction{pay}, false)
	v.decides("tx.AssetCloseTo", [][]byte{zero, zero, zero, eight}, []types.Transaction{join, move}, true)
	v.decides("tx.AssetCloseTo", [][]byte{zero, zero, zero, zero}, []types.Transaction{join, move}, false)
	v.decides("tx.AssetCloseTo", [][]byte{zero, zero, eight, zero}, []types.Transaction{join, move}, false)
}

func TestStdlibGlobals(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		const names = "globals.CurrentApplicationID globals.CurrentApplicationAddress globals.CreatorAddress globals.GroupID globals.LatestTimestamp globals.Round globals.CallerApplicationID"
		const kind = "(uint64,address,address,string,uint64,uint64,uint64)"
		sig := "environment()" + strings.ReplaceAll(kind, "string", "byte[]")
		self, creator := l.self(), l.addrs[0]
		want := func(group types.Digest, caller types.AppIndex) []any {
			return []any{uint64(l.id), self[:], creator[:], group[:], l.node.Now(t), uint64(l.latest()) + 1, uint64(caller)}
		}
		l.node.Until(t, l.node.Now(t)+12_345) // the time follows no other counter
		for _, others := range []int{0, 3} {
			group := l.calls(others, l.call(sig))
			for i := range group {
				group[i].Note = []byte{byte(i)}
				group[i].FirstValid, group[i].LastValid = l.latest()-1, l.latest()+7
			}
			r := l.once("environment", group)
			l.same(names, kind, want(group[others].Group, 0), r, others)
		}
		// The same call by another application.
		outer := l.call("pass(uint64,byte[])void", word(uint64(l.id)), blob(method(sig)))
		outer.ApplicationID, outer.ForeignApps, outer.Fee = l.neighbour(), []types.AppIndex{l.id}, 2000
		answer := want(types.Digest{}, outer.ApplicationID)
		l.logged(names, kind, answer, l.must("caller", outer).TxnResults[0].TxnResult.InnerTxns[0].Logs)

		// The pooled budget less what ran before the read. A second read follows
		// without the library and has one unit less, the cost of the first.
		for _, others := range []int{0, 2} {
			group := l.calls(others, l.call("budget()(uint64,uint64)"))
			r := l.must("globals.OpcodeBudget", group...)
			rest := uint64(700 * len(group))
			for _, x := range r.TxnResults[:others] {
				rest -= x.AppBudgetConsumed
			}
			var read, second uint64
			if logs := r.TxnResults[others].TxnResult.Logs; len(logs) == 1 && len(logs[0]) == 20 {
				read, second = binary.BigEndian.Uint64(logs[0][4:]), binary.BigEndian.Uint64(logs[0][12:])
			}
			if read != second+1 || read >= rest || read <= rest-r.TxnResults[others].AppBudgetConsumed {
				l.wrong("globals.OpcodeBudget", "%d, then %d, at most %d", read, second, rest)
			}
		}
	})
}

// alias is how AVM.sol writes an application as an account.
func alias(id types.AppIndex) []byte { return append(make([]byte, 24), word(uint64(id))...) }

const noApp = "account application does not exist"

func TestStdlibAccounts(t *testing.T) {
	stdlib(t, 654_321, func(t *testing.T, l exam) {
		// Below one Algo no rewards change these balances.
		zero, plain, near := types.Address{}, types.Address(sha256.Sum256([]byte("plain"))), types.Address(alias(l.id))
		near[23] = 1 // one byte more than the prefix, so an ordinary address
		self, holder := l.self(), l.addrs[7]
		for i, to := range []types.Address{zero, plain, near} {
			gift := l.pay(0, 200_001+types.MicroAlgos(i))
			gift.Receiver = to
			l.must("gift", gift)
		}
		for range 3 {
			id := minted(l.must("mint", l.mint(0, "coin")))
			l.must("join", l.move(7, 7, id, 0))
		}
		ask := func(sig string, who []byte) types.Transaction {
			a := l.call(sig, who)
			a.Accounts = []types.Address{zero, plain, near, holder}
			a.ForeignApps = []types.AppIndex{l.id + 1000}
			return a
		}
		for _, c := range []struct{ who, resolved []byte }{
			{zero[:], zero[:]}, {plain[:], plain[:]}, {near[:], near[:]}, {self[:], self[:]}, {alias(l.id), self[:]},
		} {
			l.answers("accounts.Resolve", "address", []any{c.resolved}, ask("resolve(address)address", c.who))
		}
		for _, c := range []struct {
			who  []byte
			want uint64
		}{
			{zero[:], 200_001}, {plain[:], 200_002}, {near[:], 200_003}, {self[:], 654_321}, {alias(l.id), 654_321},
		} {
			l.answers("accounts.Balance", "uint64", []any{c.want}, ask("balance(address)uint64", c.who))
		}
		coin := minted(l.must("mint", l.mint(0, "coin")))
		join := l.call("opt(uint64)void", word(uint64(coin)))
		join.Fee, join.ForeignAssets = 2000, []types.AssetIndex{coin}
		l.must("opt", join)
		for _, c := range []struct {
			who  []byte
			want uint64
		}{
			{plain[:], 100_000}, {holder[:], 400_000}, {self[:], 200_000}, {alias(l.id), 200_000},
		} {
			l.answers("accounts.MinBalance", "uint64", []any{c.want}, ask("least(address)uint64", c.who))
		}
		for name, sig := range map[string]string{"accounts.Resolve": "resolve(address)address", "accounts.Balance": "balance(address)uint64", "accounts.MinBalance": "least(address)uint64"} {
			l.refuses(name, noApp, ask(sig, alias(l.id+1000)))
			l.refuses(name, "AppParam(ExtractUint64(raw, 24), AppAddress)", ask(sig, alias(l.id+2000))) // not available
		}
		away := l.addrs[8]
		l.refuses("accounts.Balance", "avm.Balance(Resolve(who))", ask("balance(address)uint64", away[:]))
		l.refuses("accounts.MinBalance", "avm.MinBalance(Resolve(who))", ask("least(address)uint64", away[:]))
	})
}

func TestStdlibAsa(t *testing.T) {
	stdlib(t, 10_000_000, func(t *testing.T, l exam) {
		self, who, third := l.self(), l.addrs[7], l.addrs[8]
		on := map[bool][]byte{false: {0}, true: {128}}
		text := func(s string) []byte { return l.encode("string", s) }
		missing := types.AssetIndex(1 << 40)
		call := func(id types.AssetIndex, sig string, args ...[]byte) types.Transaction {
			if id != 0 {
				args = append([][]byte{word(uint64(id))}, args...)
			}
			a := l.call(sig, args...)
			a.Fee, a.Accounts, a.ForeignApps = 2000, []types.Address{who, third}, []types.AppIndex{l.id + 1000}
			if id != 0 {
				a.ForeignAssets = []types.AssetIndex{id}
			}
			return a
		}
		none := alias(l.id + 1000)

		// Creation.
		var ids []types.AssetIndex
		for i, frozen := range []bool{false, false, true} {
			p := types.AssetParams{Total: 1001 + uint64(i), Decimals: 3 + uint32(i), DefaultFrozen: frozen, AssetName: fmt.Sprint("gold coin ", i), UnitName: fmt.Sprint("AU", i),
				Manager: self, Reserve: self, Freeze: self, Clawback: self}
			args := [][]byte{word(p.Total), {byte(p.Decimals)}, text(p.AssetName), text(p.UnitName)}
			name, sig := "asa.Create", "mint(uint64,uint8,string,string)uint64"
			if i > 0 {
				name, sig, args = "asa.CreateWithDefaultFrozen", "mintFrozen(uint64,uint8,string,string,bool)uint64", append(args, on[frozen])
			}
			want := types.Transaction{Type: types.AssetConfigTx}
			want.AssetParams = p
			r := l.inner(name, want, call(0, sig, args...))
			if r.FailureMessage != "" {
				continue
			}
			made := types.AssetIndex(r.TxnResults[0].TxnResult.InnerTxns[0].AssetIndex)
			l.same(name, "uint64", []any{uint64(made)}, r, 0)
			if a := must[models.Asset](t)(l.node.Algod.GetAssetByID(uint64(made)).Do(context.Background())).Params; a.Total != p.Total || a.Decimals != uint64(p.Decimals) ||
				a.DefaultFrozen != frozen || a.Name != p.AssetName || a.UnitName != p.UnitName || a.Creator != self.String() ||
				a.Manager != self.String() || a.Reserve != self.String() || a.Freeze != self.String() || a.Clawback != self.String() {
				l.wrong(name, "asset %+v", a)
			}
			ids = append(ids, made)
		}
		if len(ids) != 3 {
			t.FailNow()
		}
		l.refuses("asa.Create", "Decimals: uint64(decimals)", call(0, "mint(uint64,uint8,string,string)uint64", word(1), []byte{20}, text("n"), text("u")))
		l.refuses("asa.Create", "UnitName: bytes(symbol)", call(0, "mint(uint64,uint8,string,string)uint64", word(1), []byte{0}, text("n"), text("nine char")))

		// An asset of somebody else. It has other values in every parameter.
		mint := l.mint(0, "other")
		mint.AssetParams.DefaultFrozen = false
		other := minted(l.must("other", mint))

		// Parameters.
		const info = "(uint64,uint8,string,string)"
		const reads = "asa.TotalSupply asa.Decimals asa.UnitName asa.Name"
		for i, id := range ids {
			l.answers(reads, info, []any{1001 + uint64(i), uint8(3 + i), fmt.Sprint("AU", i), fmt.Sprint("gold coin ", i)}, call(id, "info(uint64)"+info))
		}
		l.answers(reads, info, []any{uint64(1000003), uint8(6), "GLD", "other"}, call(other, "info(uint64)"+info))
		l.answers(reads, info, []any{uint64(0), uint8(0), "", ""}, call(missing, "info(uint64)"+info))
		unavailable := call(other, "info(uint64)"+info)
		unavailable.ForeignAssets = nil
		l.refuses("asa.TotalSupply", "AssetParam(id, AssetTotal)", unavailable)

		// Opting in.
		join := func(id types.AssetIndex) types.Transaction {
			a := types.Transaction{Type: types.AssetTransferTx}
			a.XferAsset, a.AssetReceiver = id, self
			return a
		}
		l.inner("asa.OptIn", join(other), call(other, "opt(uint64)void"))
		if n, _, ok := l.holds(self, other); !ok || n != 0 {
			l.wrong("asa.OptIn", "%d units, holding %t", n, ok)
		}
		l.refuses("asa.OptIn", optIn, call(missing, "opt(uint64)void"))

		// Balances. Every holder has another amount.
		for _, id := range append(ids[:3:3], other) {
			l.must("join", l.move(7, 7, id, 0))
			l.must("join", l.move(8, 8, id, 0))
		}
		issue := l.move(0, 0, other, 33)
		issue.AssetReceiver = self
		l.must("issue", issue, l.move(0, 7, other, 44))
		holding := func(id types.AssetIndex, holder []byte, want uint64) {
			t.Helper()
			l.answers("asa.Balance", "uint64", []any{want}, call(id, "holding(uint64,address)uint64", holder))
		}
		holding(other, self[:], 33)
		holding(other, alias(l.id), 33)
		holding(other, who[:], 44)
		holding(other, third[:], 0)
		holding(ids[1], alias(l.id), 1002)
		holding(ids[1], who[:], 0)
		holding(missing, who[:], 0)
		l.refuses("asa.Balance", noApp, call(other, "holding(uint64,address)uint64", none))
		away := l.addrs[6]
		l.refuses("asa.Balance", "Holding(accounts.Resolve(holder), id, AssetBalance)", call(other, "holding(uint64,address)uint64", away[:]))

		// Freezing, also the escrow by its alias.
		freeze := func(id types.AssetIndex, holder []byte, state bool) types.Transaction {
			return call(id, "freeze(uint64,address,bool)void", holder, on[state])
		}
		for _, c := range []struct {
			holder []byte
			at     types.Address
			state  bool
		}{{who[:], who, true}, {who[:], who, false}, {alias(l.id), self, true}, {self[:], self, false}, {alias(l.id), self, true}, {third[:], third, true}} {
			want := types.Transaction{Type: types.AssetFreezeTx}
			want.FreezeAsset, want.FreezeAccount, want.AssetFrozen = ids[0], c.at, c.state
			l.inner("asa.Freeze", want, freeze(ids[0], c.holder, c.state))
			if _, frozen, _ := l.holds(c.at, ids[0]); frozen != c.state {
				l.wrong("asa.Freeze", "%v is frozen: %t", c.at, !c.state)
			}
		}
		l.refuses("asa.Freeze", "InnerSubmit()", freeze(other, who[:], true)) // account 3 has the right
		l.refuses("asa.Freeze", "InnerSubmit()", freeze(missing, who[:], true))
		l.refuses("asa.Freeze", noApp, freeze(ids[0], none, true))

		// Transfers. Three holdings of ids[0] are frozen or were, clawback works all the same.
		send := func(id types.AssetIndex, from, to []byte, n uint64) types.Transaction {
			return call(id, "transfer(uint64,address,address,uint64)void", from, to, word(n))
		}
		have := map[types.Address]uint64{self: 1001}
		for _, c := range []struct {
			from, to         []byte
			sender, receiver types.Address
			n                uint64
		}{
			{alias(l.id), who[:], self, who, 50}, {self[:], who[:], self, who, 7}, {who[:], third[:], who, third, 11},
			{third[:], alias(l.id), third, self, 4}, {who[:], self[:], who, self, 2},
		} {
			want := join(ids[0])
			want.AssetSender, want.AssetReceiver, want.AssetAmount = c.sender, c.receiver, c.n
			l.inner("asa.Transfer", want, send(ids[0], c.from, c.to, c.n))
			have[c.sender] -= c.n
			have[c.receiver] += c.n
			for a, n := range have {
				if got := l.units(a, ids[0]); got != n {
					l.wrong("asa.Transfer", "%v holds %d, want %d", a, got, n)
				}
			}
		}
		for _, from := range [][]byte{self[:], alias(l.id)} {
			want := join(other)
			want.AssetReceiver, want.AssetAmount = who, 9 // an ordinary send names no other sender
			l.inner("asa.Transfer", want, send(other, from, who[:], 9))
		}
		// Of the four roles only the clawback decides.
		mint.AssetParams.Clawback, mint.AssetParams.AssetName = self, "clawed"
		clawed := minted(l.must("clawed", mint))
		l.must("join", l.move(7, 7, clawed, 0), l.move(0, 7, clawed, 3))
		l.must("join", l.move(8, 8, clawed, 0))
		take := join(clawed)
		take.AssetSender, take.AssetReceiver, take.AssetAmount = who, third, 3
		l.inner("asa.Transfer", take, send(clawed, who[:], third[:], 3))
		if a, b := l.units(self, other), l.units(who, other); a != 33-18 || b != 44+18 {
			l.wrong("asa.Transfer", "ordinary sends leave %d and %d", a, b)
		}
		l.refuses("asa.Transfer", "transfer requires application sender", send(other, who[:], self[:], 1))
		l.refuses("asa.Transfer", "missing asset", send(missing, self[:], who[:], 1))
		l.refuses("asa.Transfer", noApp, send(ids[0], none, who[:], 1))
		l.refuses("asa.Transfer", noApp, send(ids[0], self[:], none, 1))
		l.refuses("asa.Transfer", "InnerSubmit()", send(ids[0], who[:], self[:], 1000))

		// Destruction.
		destroy := func(id types.AssetIndex) types.Transaction { return call(id, "destroy(uint64)void") }
		l.refuses("asa.Destroy", destroys, destroy(ids[0])) // units are elsewhere
		l.refuses("asa.Destroy", destroys, destroy(other))  // account 1 is the manager
		l.refuses("asa.Destroy", destroys, destroy(missing))
		zero := call(0, "destroy(uint64)void", word(0)) // AVM.sol makes an asset here
		zero.ForeignAssets = []types.AssetIndex{0}
		l.refuses("asa.Destroy", "Asset is zero, which would create an asset", zero)
		want := types.Transaction{Type: types.AssetConfigTx}
		want.ConfigAsset = ids[2]
		l.inner("asa.Destroy", want, destroy(ids[2]))
		if _, err := l.node.Algod.GetAssetByID(uint64(ids[2])).Do(context.Background()); err == nil {
			l.wrong("asa.Destroy", "the asset is still there")
		}
		l.answers(reads, info, []any{uint64(0), uint8(0), "", ""}, call(ids[2], "info(uint64)"+info))
	})
}

func TestStdlibCrypto(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		for _, n := range []int{0, 5, 127, 200} {
			data := bytes.Repeat([]byte{7}, n)
			a, b := sha512.Sum512_256(data), sha3.Sum256(data)
			l.answers("crypto.SHA512_256 crypto.SHA3_256", "(string,string)", []any{a[:], b[:]}, l.call("hashes(byte[])(byte[],byte[])", blob(data)))
		}
		flip := func(b []byte, at int) []byte { b = bytes.Clone(b); b[at] ^= 1; return b }
		verify := func(which uint64, a, b, c []byte) []types.Transaction {
			test := l.call("verify(uint64,byte[],byte[],byte[])bool", word(which), blob(a), blob(b), blob(c))
			test.Fee = 10_000 // its arguments are large
			return l.calls(3, test)
		}
		data := []byte("a message with more than thirty-two bytes")
		sk, next := ed25519.NewKeyFromSeed(make([]byte, 32)), ed25519.NewKeyFromSeed(bytes.Repeat([]byte{1}, 32))
		// A signature of the data and its key, then the key of another seed.
		falcon := strings.Fields(string(must[[]byte](t)(os.ReadFile("testdata/falcon.txt"))))
		for which, c := range []struct {
			name, site       string
			sig, key, second []byte
		}{
			{"crypto.Ed25519VerifyBare", "VerifyEd25519Bare(data, signature, key)", ed25519.Sign(sk, data), sk.Public().(ed25519.PublicKey), next.Public().(ed25519.PublicKey)},
			{"crypto.FalconVerify", "VerifyFalcon(FalconDet1024, data, signature, key)", unhex(falcon[0]), unhex(falcon[1]), unhex(falcon[2])},
		} {
			at := uint64(which)
			l.answers(c.name, "bool", []any{true}, verify(at, data, c.sig, c.key)...)
			l.answers(c.name, "bool", []any{false}, verify(at, flip(data, 3), c.sig, c.key)...)
			l.answers(c.name, "bool", []any{false}, verify(at, data, flip(c.sig, 40), c.key)...)
			l.answers(c.name, "bool", []any{false}, verify(at, data, c.sig, c.second)...)
			l.refuses(c.name, c.site, verify(at, data, c.sig, c.key[1:])...)
		}
		// The first two examples of IETF ECVRF draft 03, appendix A.4, with their outputs.
		for _, v := range [][4]string{
			{"", "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a",
				"b6b4699f87d56126c9117a7da55bd0085246f4c56dbc95d20172612e9d38e8d7ca65e573a126ed88d4e30a46f80a666854d675cf3ba81de0de043c3774f061560f55edc256a787afe701677c0f602900",
				"5b49b554d05c0cd5a5325376b3387de59d924fd1e13ded44648ab33c21349a603f25b84ec5ed887995b33da5e3bfcb87cd2f64521c4c62cf825cffabbe5d31cc"},
			{"72", "3d4017c3e843895a92b70aa74d1b7ebc9c982ccf2ec4968cc0cd55f12af4660c",
				"ae5b66bdf04b4c010bfe32b2fc126ead2107b697634f6f7337b9bff8785ee111200095ece87dde4dbe87343f6df3b107d91798c8a7eb1245d3bb9c5aafb093358c13e6ae1111a55717e895fd15f99f07",
				"94f4487e1b2fec954309ef1289ecb2e15043a2461ecc7b2ae7d4470607ef82eb1cfa97d84991fe4a7bfdfd715606bc27e2967a6c557cfb5875879b671740b7d8"},
		} {
			data, key, pi, beta := unhex(v[0]), unhex(v[1]), unhex(v[2]), unhex(v[3])
			vrf := func(a, b, c []byte) []types.Transaction {
				return l.calls(10, l.call("vrf(byte[],byte[],byte[])(byte[],bool)", blob(a), blob(b), blob(c)))
			}
			l.answers("crypto.VRFVerify crypto.VRFVerify", "(string,bool)", []any{beta, true}, vrf(data, pi, key)...)
			l.answers("crypto.VRFVerify crypto.VRFVerify", "(string,bool)", []any{make([]byte, 64), false}, vrf(append(data, 1), pi, key)...)
			l.answers("crypto.VRFVerify crypto.VRFVerify", "(string,bool)", []any{make([]byte, 64), false}, vrf(data, flip(pi, 40), key)...)
			l.refuses("crypto.VRFVerify", "VerifyVRF(VrfAlgorand, message, proof, key)", vrf(data, pi[1:], key)...)
			l.refuses("crypto.VRFVerify", "VerifyVRF(VrfAlgorand, message, proof, key)", vrf(data, pi, key[1:])...)
		}
	})
}

func TestStdlibScratch(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		number := func(sig string, n uint64) types.Transaction { return l.call(sig+"(uint64)byte[]", word(n)) }
		ten := func(base uint64) (out []byte) {
			for i := range uint64(10) {
				out = append(out, word(base+i)...)
			}
			return out
		}
		beside := l.neighbour()
		for _, c := range []struct{ fill, peek, store, own, load, raw string }{
			{"fill", "peek", "scratch.Store", "scratch.LoadSelf", "scratch.Load", "slots"},
			{"fillBytes", "peekBytes", "scratch.StoreBytes", "scratch.LoadBytesSelf", "scratch.LoadBytes", "texts"},
		} {
			// What another application finds in the slots does not depend on the loads.
			look := number(c.raw, 3)
			look.ApplicationID = beside
			r := l.run(c.own, l.calls(3, number(c.fill, 1000), look)...)
			l.same(c.own, "string", []any{ten(1000)}, r, 3)
			l.same(c.store, "string", []any{ten(1000)}, r, 4)
			for at := range uint64(3) {
				l.answers(c.load, "string", []any{ten(100 * (at + 1))},
					number(c.fill, 100), number(c.fill, 200), number(c.fill, 300), l.bare(2), l.bare(3), number(c.peek, at))
			}
		}
		const store, self, load, storeBytes, selfBytes, loadBytes, asBytes, asWord = 0, 1, 2, 3, 4, 5, 6, 7
		slot := func(op, at, n uint64) types.Transaction {
			return l.call("slot(uint64,uint64,uint64)byte[]", word(op), word(at), word(n))
		}
		words, texts := number("fill", 1), number("fillBytes", 1)
		for op, name := range []string{"scratch.Store", "scratch.LoadSelf", "scratch.Load", "scratch.StoreBytes", "scratch.LoadBytesSelf", "scratch.LoadBytes"} {
			for _, n := range []uint64{0, 10, 21, 256 + 11} {
				first := words
				if op >= storeBytes {
					first = texts
				}
				l.refuses(name, "Trap()", first, slot(uint64(op), 0, n))
			}
		}
		// An empty slot holds the number zero, which is no byte string.
		l.answers("scratch.LoadSelf", "string", []any{word(0)}, slot(self, 0, 14))
		l.refuses("scratch.LoadBytesSelf", "ScratchGet[T](14)", slot(selfBytes, 0, 14))
		l.refuses("scratch.LoadBytesSelf", "ScratchGet[T](15)", slot(asBytes, 0, 15))
		l.refuses("scratch.LoadSelf", "ScratchGet[T](16)", slot(asWord, 0, 16))
		l.refuses("scratch.LoadBytes", "GroupScratch[T](i, 17)", words, slot(loadBytes, 0, 17))
		l.refuses("scratch.Load", "GroupScratch[T](i, 18)", texts, slot(load, 0, 18))
		// Only an earlier application call has slots to read.
		for op, site := range map[uint64]string{load: "GroupScratch[T](i, 19)", loadBytes: "GroupScratch[T](i, 19)"} {
			name := map[uint64]string{load: "scratch.Load", loadBytes: "scratch.LoadBytes"}[op]
			l.refuses(name, site, l.pay(2, 1), slot(op, 0, 19))
			l.refuses(name, site, l.bare(2), slot(op, 1, 19))
			l.refuses(name, site, l.bare(2), slot(op, 2, 19))
			l.refuses(name, site, slot(op, 1, 19), words)
		}
	})
}

func TestStdlibBin(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		data := make([]byte, 40)
		for i := range data {
			data[i] = byte(201 + 7*i)
		}
		for width, name := range map[int]string{2: "bin.ExtractUint16", 4: "bin.ExtractUint32", 8: "bin.ExtractUint64"} {
			read := func(at uint64) types.Transaction {
				return l.call("word(uint64,byte[],uint64)uint64", word(uint64(width)), blob(data), word(at))
			}
			var want []uint64
			var calls []types.Transaction
			for _, at := range []int{0, 1, 9, len(data) - width} {
				part := append(make([]byte, 8-width), data[at:at+width]...)
				want, calls = append(want, binary.BigEndian.Uint64(part)), append(calls, read(uint64(at)))
			}
			l.each(name, want, calls)
			site := fmt.Sprintf("avm.ExtractUint%d(data, at)", 8*width)
			for _, at := range []uint64{uint64(len(data) - width + 1), uint64(len(data)), ^uint64(0)} {
				l.refuses(name, site, read(at))
			}
		}
		for side, name := range map[byte]string{128: "bin.PadLeft", 0: "bin.PadRight"} {
			pad := func(x string, n uint64) types.Transaction {
				return l.call("pad(bool,byte[],uint64)byte[]", []byte{side}, blob([]byte(x)), word(n))
			}
			for _, c := range []struct {
				text  string
				width int
			}{{"", 0}, {"", 3}, {"xyz", 3}, {"xyz", 4}, {"xyz", 1000}} {
				zeros := strings.Repeat("\x00", c.width-len(c.text))
				want := c.text + zeros
				if side == 128 {
					want = zeros + c.text
				}
				l.answers(name, "string", []any{want}, pad(c.text, uint64(c.width)))
			}
			l.refuses(name, "width-len(data)", pad("xyz", 2))
			l.refuses(name, "width-len(data)", pad("x", 0))
			l.refuses(name, "ZeroBytes(width-len(data))", pad("", 4097))
		}
	})
}

func TestStdlibBits(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		var want []uint64
		var calls []types.Transaction
		add := func(x *big.Int) {
			want = append(want, uint64(x.BitLen()))
			calls = append(calls, l.call("bit(uint256)uint64", x.FillBytes(make([]byte, 32))))
		}
		one := big.NewInt(1)
		for _, k := range []uint{0, 1, 7, 8, 9, 63, 64, 65, 127, 128, 247, 248, 254, 255, 256} {
			power := new(big.Int).Lsh(one, k)
			add(new(big.Int).Sub(power, one))
			if k < 256 {
				add(power)
			}
		}
		l.each("bits.BitLength", want, calls)
	})
}

// The functions of the ARC4 library are built in, and so are the constants that
// the compiler calculates.
func TestStdlibCodec(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		const number, record = "codec(byte[])byte[]", "record(byte[])(uint64,string,uint16,byte[])"
		for _, n := range []uint64{0, 17, ^uint64(0)} {
			l.answers("Encode", "string", []any{word(n)}, l.call(number, blob(word(n))))
		}
		for _, bad := range [][]byte{nil, {1}, word(1)[1:], append(word(1), 0)} {
			l.refuses("Decode", "Decode[uint64](x)", l.call(number, blob(bad)))
		}
		for _, text := range []string{"", "some text"} {
			wire := l.encode("(uint64,string,uint16)", []any{uint64(1<<40 + 3), text, uint16(515)})
			l.answers("Decode Decode Decode Encode", "(uint64,string,uint16,string)", []any{uint64(1<<40 + 3), text, uint16(515), wire}, l.call(record, blob(wire)))
			gap := append(append(bytes.Clone(wire[:12]), 0), wire[12:]...)
			gap[9]++ // a valid offset, but not the canonical one
			for _, bad := range [][]byte{wire[:len(wire)-1], append(bytes.Clone(wire), 0), gap} {
				l.refuses("Decode", "Decode[entry](x)", l.call(record, blob(bad)))
			}
		}

		// Logs of a method: the prefix, then the same encodings.
		const reply, replies = "reply(byte[])uint64", "replies(byte[])(uint64,string,uint16)"
		const prefix, noResult = "\x15\x1f\x7c\x75", "the log is no result of a method"
		log := func(start string, rest []byte) []byte { return blob(append([]byte(start), rest...)) }
		wire := l.encode("(uint64,string,uint16)", []any{uint64(9), "nine", uint16(99)})
		l.answers("DecodeLog", "uint64", []any{uint64(1<<50 + 1)}, l.call(reply, log(prefix, word(1<<50+1))))
		l.answers("DecodeLog DecodeLog DecodeLog", "(uint64,string,uint16)", []any{uint64(9), "nine", uint16(99)}, l.call(replies, log(prefix, wire)))
		for _, bad := range []string{"", "\x15", prefix[:3], "\x15\x1f\x7c\x74", "\x05\x1f\x7c\x75", "\x00\x00\x00\x00"} {
			l.refuses("DecodeLog", noResult, l.call(reply, log(bad, nil)))
			if len(bad) == 4 {
				l.refuses("DecodeLog", noResult, l.call(reply, log(bad, word(1))))
			}
		}
		for _, bad := range [][]byte{nil, word(1)[1:], append(word(1), 0)} {
			l.refuses("DecodeLog", "DecodeLog[uint64](log)", l.call(reply, log(prefix, bad)))
		}
		l.refuses("DecodeLog", "Decode[entry](x)", // the check of a record is shared code
			l.call(replies, log(prefix, append(bytes.Clone(wire), 0))))

		// Sizes, selectors and literals, with the codecs of Go and of avm-abi.
		var sizes []any
		for _, kind := range []string{"bool", "(bool,bool,address,bool[9],ufixed64x6)", "(bool,bool,address,bool[9],ufixed64x6)[3]", "uint64[4000]"} {
			sizes = append(sizes, uint64(must[int](t)(must[abi.Type](t)(abi.TypeOf(kind)).ByteLen())))
		}
		l.answers("SizeOf SizeOf SizeOf SizeOf", "(uint64,uint64,uint64,uint64)", sizes, l.call("sizes()(uint64,uint64,uint64,uint64)"))
		text := []byte{0, 255, 127, 128}
		l.answers("Selector Selector Selector FromHex FromBase32 FromBase64", "(string,string,string,string,string,string)",
			[]any{method(record), method("set(uint64[],pay,account)bool"), method(record), text, text, text},
			l.call("constants()(byte[],byte[],byte[],byte[],byte[],byte[])"))
	})
}

// mathModel answers in unlimited integers. ok is false where the function traps.
func mathModel(op int, x, y, z uint64) (uint64, bool) {
	n := func(v uint64) *big.Int { return new(big.Int).SetUint64(v) }
	a, b, d, one := n(x), n(y), n(z), big.NewInt(1)
	pick := func(sign int, a, b *big.Int) *big.Int {
		if a.Cmp(b) == sign {
			return a
		}
		return b
	}
	up := func(a, d *big.Int) *big.Int { // the least q with q*d >= a
		q, r := new(big.Int).QuoRem(a, d, new(big.Int))
		if r.Sign() != 0 {
			q.Add(q, one)
		}
		return q
	}
	var out *big.Int
	switch op {
	case 0:
		out = pick(-1, a, b)
	case 1:
		out = pick(1, a, b)
	case 2:
		if b.Cmp(d) > 0 {
			return 0, false
		}
		out = pick(-1, pick(1, a, b), d)
	case 3:
		out = new(big.Int).Abs(new(big.Int).Sub(a, b))
	case 4:
		out = new(big.Int).Rsh(new(big.Int).Add(a, b), 1)
	case 5:
		if y == 0 {
			return 0, false
		}
		out = up(a, b)
	case 6, 7:
		if z == 0 {
			return 0, false
		}
		if a.Mul(a, b); op == 6 {
			out = up(a, d)
		} else { // floor(ab/d + 1/2)
			a.Lsh(a, 1).Add(a, d)
			out = a.Quo(a, d.Lsh(d, 1))
		}
	case 8:
		if x > 19 { // 10^20 is the first that does not fit
			return 0, false
		}
		out = new(big.Int).Exp(big.NewInt(10), a, nil)
	case 9:
		if x == 0 {
			return 0, false
		}
		out = big.NewInt(int64(a.BitLen() - 1))
	case 10:
		if out = new(big.Int).Sqrt(a); new(big.Int).Mul(out, out).Cmp(a) < 0 {
			out.Add(out, one)
		}
	default:
		out = new(big.Int).GCD(nil, nil, a, b)
	}
	return out.Uint64(), out.IsUint64()
}

var mathNames = []string{"math.Min", "math.Max", "math.Clamp", "math.AbsDiff", "math.Average", "math.DivCeil", "math.MulDivCeil", "math.MulDivRound", "math.Pow10", "math.Log2", "math.SqrtCeil", "math.GCD"}

func TestStdlibMath(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		calc := func(op int, a, b, d uint64) types.Transaction {
			return l.call("calc(uint64,uint64,uint64,uint64)uint64", word(uint64(op)), word(a), word(b), word(d))
		}
		const top, half = ^uint64(0), 1 << 32
		edges := []uint64{0, 1, 2, 5, 6, half - 1, half, half + 1, 1<<63 - 1, 1 << 63, top - 1, top}
		var cases [12][][3]uint64
		for _, a := range edges {
			for _, op := range []int{8, 9, 10} {
				cases[op] = append(cases[op], [3]uint64{a})
			}
			for _, b := range edges {
				for _, op := range []int{0, 1, 3, 4, 5} {
					if op != 5 || b != 0 {
						cases[op] = append(cases[op], [3]uint64{a, b})
					}
				}
			}
		}
		for x := range uint64(6) {
			for _, bounds := range [][2]uint64{{1, 4}, {3, 3}} {
				cases[2] = append(cases[2], [3]uint64{x, bounds[0], bounds[1]})
			}
		}
		cases[2] = append(cases[2], [3]uint64{0, 0, top}, [3]uint64{top, 0, top}, [3]uint64{top, 7, top - 1})
		for a := range uint64(8) { // every remainder of small divisors, with ties
			for _, d := range []uint64{1, 2, 5, 6} {
				cases[6] = append(cases[6], [3]uint64{a, 3, d})
				cases[7] = append(cases[7], [3]uint64{a, 3, d})
			}
		}
		for _, op := range []int{6, 7} {
			cases[op] = append(cases[op], [3]uint64{top, top, top}, [3]uint64{top, 1, 2}, [3]uint64{top - 1, 1, top}, [3]uint64{1 << 63, 1, top}, [3]uint64{1<<63 - 1, 1, top}, [3]uint64{0, top, 1})
		}
		for n := range uint64(20) {
			cases[8] = append(cases[8], [3]uint64{n})
			cases[9] = append(cases[9], [3]uint64{1<<(3*n) - 1 + n%2})
		}
		for _, r := range []uint64{2, 3, 4, 1 << 16, half - 1} {
			cases[10] = append(cases[10], [3]uint64{r*r - 1}, [3]uint64{r * r}, [3]uint64{r*r + 1})
		}
		cases[11] = [][3]uint64{{0, 0}, {0, 9}, {9, 0}, {84, 30}, {30, 84}, {17, 5}, {top, 5}, {top, top}, {1 << 63, 1 << 40}}
		rng := rand.New(rand.NewSource(42))
		for range 48 {
			a, b, d := rng.Uint64(), rng.Uint64(), rng.Uint64()|1
			cases[6], cases[7] = append(cases[6], [3]uint64{a, b, d}), append(cases[7], [3]uint64{a, b, d})
			cases[11] = append(cases[11], [3]uint64{a % 1000 * (d % 1000), b % 1000 * (d % 1000)})
		}
		traps := 0
		for op, list := range cases {
			var want []uint64
			var calls []types.Transaction
			for _, x := range list {
				call := calc(op, x[0], x[1], x[2])
				if n, ok := mathModel(op, x[0], x[1], x[2]); ok {
					want, calls = append(want, n), append(calls, call)
				} else if traps++; op == 8 {
					l.refuses(mathNames[op], "Pow(10, n)", call)
				} else if op == 9 {
					l.refuses(mathNames[op], "BitLen(n) - 1", call)
				} else {
					l.refuses(mathNames[op], "MulDiv(a, b, d)", call)
				}
			}
			l.each(mathNames[op], want, calls)
		}
		t.Logf("%d calls trap in the model", traps)
		for _, c := range []struct {
			op      int
			a, b, d uint64
			site    string
		}{
			{2, 1, 4, 2, "inverted interval"}, {2, top, 1, 0, "inverted interval"},
			{5, 1, 0, 0, "a / d"}, {5, 0, 0, 0, "a / d"},
			{6, 0, 1, 0, "MulDiv(a, b, d)"}, {7, 0, 1, 0, "MulDiv(a, b, d)"},
			{6, top, top, 1, "MulDiv(a, b, d)"}, {7, top, top, 1, "MulDiv(a, b, d)"},
			// The quotient still fits, its successor does not.
			{6, (5<<64 - 1) / 6, 6, 5, "q + 1"}, {7, (5<<64 - 1) / 6, 6, 5, "q + 1"},
		} {
			if _, ok := mathModel(c.op, c.a, c.b, c.d); ok {
				t.Fatal("the model has an answer", c)
			}
			l.refuses(mathNames[c.op], c.site, calc(c.op, c.a, c.b, c.d))
		}
		// Consecutive Fibonacci numbers take the longest path.
		l.answers("math.GCD", "uint64", []any{uint64(1)}, l.calls(4, calc(11, 7540113804746346429, 12200160415121876738, 0))...)
	})
}

func TestStdlibGuard(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		const rekey, payment, transfer = 0, 1, 2
		const kind, sender, receiver, asset, amount = "wrong kind of transaction", "wrong sender", "wrong receiver", "wrong asset", "wrong amount"
		const closes, clawback, rekeys = "closes the account or holding", "is a clawback", "rekeys the sender"
		mint := l.mint(0, "coin")
		mint.AssetParams.DefaultFrozen, mint.AssetParams.Clawback = false, l.addrs[6]
		id := minted(l.must("mint", mint))
		other := minted(l.must("other", mint))
		for _, i := range []int{6, 7, 8} {
			l.must("join", l.move(i, i, id, 0), l.move(i, i, other, 0))
		}
		l.must("issue", l.move(0, 6, id, 500), l.move(0, 7, id, 500), l.move(0, 6, other, 500))
		zero := types.Address{}
		guard := func(which, i uint64, from, to types.Address, id types.AssetIndex, n uint64) types.Transaction {
			return l.call("check(uint64,uint64,address,address,uint64,uint64)void", word(which), word(i), from[:], to[:], word(uint64(id)), word(n))
		}
		type change func(a *types.Transaction)
		with := func(a types.Transaction, changes ...change) types.Transaction {
			for _, c := range changes {
				c(&a)
			}
			return a
		}
		rekeyed := func(a *types.Transaction) { a.RekeyTo = l.addrs[9] }
		noted := func(a *types.Transaction) { a.Note, a.Fee = []byte("any note"), 2345 }

		pay := l.pay(2, 1234)
		pay.Receiver = l.addrs[3]
		move := l.move(6, 7, id, 17)
		from, to := l.addrs[2], l.addrs[3]
		call := l.bare(4)
		offline := l.tx(types.KeyRegistrationTx, 5)

		// The member can stand before or after the call, or be the call.
		any := guard(rekey, 0, zero, zero, 0, 0)
		for _, a := range []types.Transaction{pay, move, call, offline} {
			l.passes("guard.NoRekey", a, any)
			l.passes("guard.NoRekey", guard(rekey, 1, zero, zero, 0, 0), with(a, noted))
			l.passes("guard.NoRekey", with(a, rekeyed), guard(rekey, 1, zero, zero, 0, 0)) // of another member
			l.refuses("guard.NoRekey", rekeys, with(a, rekeyed), any)
		}
		l.passes("guard.NoRekey", any)
		l.refuses("guard.NoRekey", rekeys, with(any, rekeyed))
		l.refuses("guard.NoRekey", "member.RekeyTo", guard(rekey, 1, zero, zero, 0, 0))

		paid := guard(payment, 0, from, to, 0, 1234)
		l.passes("guard.Payment", pay, paid)
		l.passes("guard.Payment", with(pay, noted), paid)
		l.passes("guard.Payment", guard(payment, 1, from, to, 0, 1234), pay)
		l.passes("guard.Payment", l.pay(3, 9), pay, guard(payment, 1, from, to, 0, 1234))
		self := with(pay, func(a *types.Transaction) { a.Receiver, a.Amount = from, 0 })
		l.passes("guard.Payment", self, guard(payment, 0, from, from, 0, 0))
		empty := with(pay, func(a *types.Transaction) { a.Receiver, a.Amount = zero, 0 })
		l.passes("guard.Payment", empty, guard(payment, 0, from, zero, 0, 0))
		for _, a := range []types.Transaction{move, call, offline} { // which have a receiver and amount of zero
			l.refuses("guard.Payment", kind, a, guard(payment, 0, a.Sender, zero, 0, 0))
		}
		l.refuses("guard.Payment", sender, pay, guard(payment, 0, to, to, 0, 1234))
		l.refuses("guard.Payment", receiver, pay, guard(payment, 0, from, from, 0, 1234))
		l.refuses("guard.Payment", amount, pay, guard(payment, 0, from, to, 0, 1233))
		l.refuses("guard.Payment", amount, pay, guard(payment, 0, from, to, 0, 1235))
		l.refuses("guard.Payment", closes, with(pay, func(a *types.Transaction) { a.CloseRemainderTo = l.addrs[4] }), paid)
		l.refuses("guard.Payment", rekeys, with(pay, rekeyed), paid)
		l.refuses("guard.Payment", "member.TypeEnum", guard(payment, 1, from, to, 0, 1234))
		// Of several faults the first in the documented order is reported.
		worst := with(pay, rekeyed, func(a *types.Transaction) { a.CloseRemainderTo = l.addrs[4] })
		l.refuses("guard.Payment", sender, worst, guard(payment, 0, to, from, 0, 1))
		l.refuses("guard.Payment", receiver, worst, guard(payment, 0, from, from, 0, 1))
		l.refuses("guard.Payment", amount, worst, guard(payment, 0, from, to, 0, 1))
		l.refuses("guard.Payment", closes, worst, paid)
		l.refuses("guard.Payment", sender, l.pay(3, 1234), pay, guard(payment, 0, from, to, 0, 1234)) // the other one fits

		holder, next := l.addrs[6], l.addrs[7]
		moved := guard(transfer, 0, holder, next, id, 17)
		l.passes("guard.AssetTransfer", move, moved)
		l.passes("guard.AssetTransfer", with(move, noted), moved)
		l.passes("guard.AssetTransfer", guard(transfer, 1, holder, next, id, 17), move)
		l.passes("guard.AssetTransfer", l.move(7, 6, id, 1), move, guard(transfer, 1, holder, next, id, 17))
		l.passes("guard.AssetTransfer", l.move(6, 6, id, 0), guard(transfer, 0, holder, holder, id, 0))
		for _, a := range []types.Transaction{pay, call, offline} {
			l.refuses("guard.AssetTransfer", kind, a, guard(transfer, 0, a.Sender, zero, 0, 0))
		}
		l.refuses("guard.AssetTransfer", sender, move, guard(transfer, 0, next, next, id, 17))
		l.refuses("guard.AssetTransfer", receiver, move, guard(transfer, 0, holder, holder, id, 17))
		l.refuses("guard.AssetTransfer", asset, move, guard(transfer, 0, holder, next, other, 17))
		l.refuses("guard.AssetTransfer", amount, move, guard(transfer, 0, holder, next, id, 16))
		l.refuses("guard.AssetTransfer", amount, move, guard(transfer, 0, holder, next, id, 18))
		l.refuses("guard.AssetTransfer", closes, with(move, func(a *types.Transaction) { a.AssetCloseTo = l.addrs[8] }), moved)
		l.refuses("guard.AssetTransfer", rekeys, with(move, rekeyed), moved)
		claw := with(move, func(a *types.Transaction) { a.AssetSender = l.addrs[7] })
		l.refuses("guard.AssetTransfer", clawback, claw, moved) // account 6 has the right to do it
		l.refuses("guard.AssetTransfer", "member.TypeEnum", guard(transfer, 1, holder, next, id, 17))
		worst = with(move, rekeyed, func(a *types.Transaction) { a.AssetCloseTo = l.addrs[8] })
		l.refuses("guard.AssetTransfer", clawback, claw, guard(transfer, 0, next, holder, other, 1))
		l.refuses("guard.AssetTransfer", sender, worst, guard(transfer, 0, next, holder, other, 1))
		l.refuses("guard.AssetTransfer", receiver, worst, guard(transfer, 0, holder, holder, other, 1))
		l.refuses("guard.AssetTransfer", asset, worst, guard(transfer, 0, holder, next, other, 1))
		l.refuses("guard.AssetTransfer", amount, worst, guard(transfer, 0, holder, next, id, 1))
		l.refuses("guard.AssetTransfer", closes, worst, moved)
		walletRules(l)
	})
}

// walletRules calls the program of a contract account that checks its own
// payment with the library.
func walletRules(l exam) {
	v := l.vault("wallet")
	id := minted(l.must("mint", l.mint(0, "coin")))
	to, third := l.addrs[3], l.addrs[4]
	pay := func(changes ...func(a *types.Transaction)) types.Transaction {
		a := l.pay(1, 700)
		a.Receiver = to
		for _, change := range changes {
			change(&a)
		}
		return a
	}
	fits := [][]byte{to[:], word(700)}
	join := l.move(1, 1, id, 0)
	join.AssetReceiver = v.address
	v.decides("guard.Payment", fits, []types.Transaction{pay()}, true)
	v.decides("guard.Payment", append(fits, third[:], word(1)), []types.Transaction{pay(), pay(func(a *types.Transaction) { a.Receiver, a.Amount = third, 1 })}, true)
	v.decides("guard.Payment", append(fits, fits...), []types.Transaction{pay(), pay(func(a *types.Transaction) { a.Receiver, a.Amount = third, 1 })}, false)
	v.decides("guard.Payment", [][]byte{third[:], word(700)}, []types.Transaction{pay()}, false)
	v.decides("guard.Payment", [][]byte{to[:], word(701)}, []types.Transaction{pay()}, false)
	v.decides("guard.Payment", fits, []types.Transaction{pay(func(a *types.Transaction) { a.CloseRemainderTo = third })}, false)
	v.decides("guard.Payment", append(fits, fits...), []types.Transaction{pay(), pay(func(a *types.Transaction) { a.Note, a.CloseRemainderTo = []byte("2"), third })}, false)
	v.decides("guard.NoRekey", fits, []types.Transaction{pay(func(a *types.Transaction) { a.RekeyTo = third })}, false)
	v.decides("guard.NoRekey", append(fits, fits...), []types.Transaction{pay(), pay(func(a *types.Transaction) { a.Note, a.RekeyTo = []byte("2"), third })}, false)
	v.decides("tx.Fee", fits, []types.Transaction{pay(func(a *types.Transaction) { a.Fee = 1001 })}, false)
	v.decides("guard.Payment", [][]byte{v.address[:], word(0)}, []types.Transaction{join}, false)
}

// TestStdlibLsig signs with one function of lsig at a time, with and without the
// optimizer. Whatever the function does not name must pass.
func TestStdlibLsig(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		const noRekey, maxFee, noFee, noClose, noAssetClose, closeTo, assetCloseTo, sponsored = 0, 1, 2, 3, 4, 5, 6, 7
		names := []string{"lsig.NoRekey", "lsig.MaxFee", "lsig.MaxFee", "lsig.NoClose", "lsig.NoAssetClose", "lsig.CloseOnlyTo", "lsig.AssetCloseOnlyTo", "lsig.SponsoredNoRekey"}
		to, third, zero := l.addrs[3], l.addrs[4], types.Address{}
		id := minted(l.must("mint", l.mint(0, "coin")))
		l.must("join", l.move(3, 3, id, 0), l.move(4, 4, id, 0))
		for _, plain := range []bool{false, true} {
			c := tealtest.BuildWith(t, "../stdlib/testdata/signer.go", compiler.Options{AVM: l.version, Plain: plain})
			v := vault{l, c.Files["program.bin"], crypto.LogicSigAddress(types.LogicSig{Logic: c.Files["program.bin"]})}
			l.node.Pay(t, v.address, 5_000_000)
			type change func(*types.Transaction)
			pay := func(changes ...change) types.Transaction {
				a := l.pay(1, 700)
				a.Receiver = to
				for _, change := range changes {
					change(&a)
				}
				return a
			}
			rekeyed := func(a *types.Transaction) { a.RekeyTo = third }
			fee := func(n types.MicroAlgos) change { return func(a *types.Transaction) { a.Fee = n } }
			closed := func(who types.Address) change { return func(a *types.Transaction) { a.CloseRemainderTo = who } }
			// The function checks the last member. The ones before it have maxFee.
			check := func(which int, who types.Address, ok bool, group ...types.Transaction) {
				t.Helper()
				var args [][]byte
				for range group[1:] {
					args = append(args, word(maxFee), zero[:])
				}
				v.decides(names[which], append(args, word(uint64(which)), who[:]), group, ok)
			}
			// The account opts in first. A transfer that closes the holding is the last.
			join := l.move(1, 1, id, 0)
			join.AssetReceiver = v.address
			leave := func(who types.Address, changes ...change) []types.Transaction {
				a := l.move(1, 1, id, 0)
				a.AssetReceiver, a.AssetCloseTo = v.address, who
				for _, change := range changes {
					change(&a)
				}
				return []types.Transaction{join, a}
			}

			check(noRekey, zero, true, pay(fee(9_999), closed(third)))
			check(noRekey, zero, true, leave(third)...)
			check(noRekey, zero, false, pay(rekeyed))
			check(noRekey, third, false, pay(rekeyed))
			check(maxFee, zero, true, pay(fee(2_000), rekeyed, closed(third)))
			check(maxFee, zero, true, pay(fee(1_999)))
			check(maxFee, zero, false, pay(fee(2_001)))
			first := func(fee types.MicroAlgos) types.Transaction {
				return pay(func(a *types.Transaction) { a.Fee, a.Note = fee, []byte("first") })
			}
			check(noFee, zero, true, first(2_000), pay(fee(0), rekeyed))
			check(noFee, zero, false, first(2_000), pay(fee(1)))
			check(noClose, zero, true, pay(fee(9_999), rekeyed))
			check(noClose, zero, true, leave(third)...)
			check(noClose, zero, false, pay(closed(third)))
			check(noClose, third, false, pay(closed(third)))
			check(noAssetClose, zero, true, pay(fee(9_999), rekeyed, closed(third)))
			check(noAssetClose, zero, false, leave(third)...)
			check(noAssetClose, third, false, leave(third)...)
			check(closeTo, to, true, pay(fee(9_999), rekeyed))
			check(closeTo, to, true, pay(closed(to)))
			check(closeTo, to, true, leave(third)...)
			check(closeTo, to, false, pay(closed(third)))
			check(closeTo, third, false, pay(closed(to)))
			check(closeTo, zero, true, pay())
			check(closeTo, zero, false, pay(closed(to)))
			check(assetCloseTo, to, true, pay(fee(9_999), rekeyed, closed(third)))
			check(assetCloseTo, to, true, leave(to)...)
			check(assetCloseTo, to, false, leave(third)...)
			check(assetCloseTo, third, false, leave(to)...)
			check(assetCloseTo, zero, true, join, pay())
			check(assetCloseTo, zero, false, leave(to)...)
			check(sponsored, zero, true, first(2_000), pay(fee(0), closed(third)))
			gone := leave(third, fee(0))
			gone[0].Fee = 2_000
			check(sponsored, zero, true, gone...)
			check(sponsored, zero, false, first(2_000), pay(fee(0), rekeyed))
			check(sponsored, zero, false, first(2_000), pay(fee(1)))
			early := []types.Transaction{pay(fee(0)), first(2_000)}
			v.decides("lsig.SponsoredNoRekey", [][]byte{word(sponsored), zero[:], word(maxFee), zero[:]}, early, false)
			check(maxFee, zero, true, early...) // the same group is fine without it
		}
	})
}

func TestStdlibSend(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		self, who, third := l.self(), l.addrs[7], l.addrs[8]
		mint := l.mint(0, "coin")
		mint.AssetParams.DefaultFrozen = false
		id := minted(l.must("mint", mint))
		opt := l.call("opt(uint64)void", word(uint64(id)))
		opt.Fee, opt.ForeignAssets = 2000, []types.AssetIndex{id}
		issue := l.move(0, 0, id, 50)
		issue.AssetReceiver = self
		l.must("opt", opt, l.move(7, 7, id, 0), issue)
		ask := func(a types.Transaction, own types.MicroAlgos) types.Transaction {
			a.Accounts, a.ForeignAssets = []types.Address{who, third}, []types.AssetIndex{id}
			if a.Fee = 2000; own > 0 {
				a.Fee = 1000 // the contract pays for its transaction
			}
			return a
		}
		give := func(to types.Address, n, fee types.MicroAlgos) types.Transaction {
			return ask(l.call("give(address,uint64,uint64)void", to[:], word(uint64(n)), word(uint64(fee))), fee)
		}
		hand := func(id types.AssetIndex, to types.Address, n uint64, fee types.MicroAlgos) types.Transaction {
			return ask(l.call("hand(uint64,address,uint64,uint64)void", word(uint64(id)), to[:], word(n), word(uint64(fee))), fee)
		}
		for i, fee := range []types.MicroAlgos{0, 1000, 1500} {
			n := types.MicroAlgos(123 + i)
			want := types.Transaction{Type: types.PaymentTx}
			want.Receiver, want.Amount, want.Fee = who, n, fee
			had, has := l.node.Balance(t, self), l.node.Balance(t, who)
			l.inner("send.Payment", want, give(who, n, fee))
			if a, b := l.node.Balance(t, self), l.node.Balance(t, who); a != had-uint64(n+fee) || b != has+uint64(n) {
				l.wrong("send.Payment", "%d and %d after %d and %d", a, b, had, has)
			}
			want = types.Transaction{Type: types.AssetTransferTx}
			want.XferAsset, want.AssetReceiver, want.AssetAmount, want.Fee = id, who, 3+uint64(i), fee
			had, has = l.units(self, id), l.units(who, id)
			l.inner("send.Asset", want, hand(id, who, 3+uint64(i), fee))
			if a, b := l.units(self, id), l.units(who, id); a != had-3-uint64(i) || b != has+3+uint64(i) {
				l.wrong("send.Asset", "%d and %d after %d and %d", a, b, had, has)
			}
		}
		l.refuses("send.Payment", submits["send.Payment"], give(who, 2_000_000, 0))
		l.refuses("send.Payment", "Receiver: to", give(l.addrs[6], 1, 0)) // not available
		l.refuses("send.Asset", submits["send.Asset"], hand(id, who, 100, 0))
		l.refuses("send.Asset", submits["send.Asset"], hand(id, third, 1, 0)) // no holding
	})
}

// The compiler leaves out parameters that every call gives the same constant.
// The calls still do what the functions do with it.
func TestStdlibConstants(t *testing.T) {
	examine(t, "constants", 1_000_000, func(t *testing.T, l exam) {
		who := l.addrs[7]
		for i, sig := range []string{"give(address,uint64)void", "giveMore(address,uint64)void"} {
			call := l.call(sig, who[:], word(500))
			call.Accounts, call.Fee = []types.Address{who}, 2000
			want := types.Transaction{Type: types.PaymentTx}
			want.Receiver, want.Amount = who, 500+types.MicroAlgos(i)
			l.inner("send.Payment", want, call)
		}
		for _, a := range []uint64{0, 1, 7, 359, 360, 480, 1 << 40} {
			for i, more := range []string{"", "More"} {
				n, ok := mathModel(7, a, 250+uint64(i), 1000)
				m, _ := mathModel(11, a+uint64(i), 360, 0)
				if !ok {
					t.Fatal("the model has no answer for", a)
				}
				l.answers("math.MulDivRound", "uint64", []any{n}, l.call("rate"+more+"(uint64,uint64)uint64", word(a), word(250)))
				l.answers("math.GCD", "uint64", []any{m}, l.call("divisor"+more+"(uint64)uint64", word(a)))
			}
		}
		l.refuses("math.MulDivRound", "MulDiv(a, b, d)", l.call("rate(uint64,uint64)uint64", word(^uint64(0)), word(^uint64(0))))
	})
}

// fixedModel is mathModel for the functions of fixed. A rounding of 0 takes the
// floor, 1 the ceiling and 2 the nearest number.
func fixedModel(op int, a, b, d, round uint64) (uint64, bool) {
	x, y, z := a, b, d
	switch op {
	case 0, 1:
		round = uint64(op)
	case 2, 3:
		if d == 0 {
			return 0, false
		}
		y, z, round = d, b, uint64(op-2)
	default: // from b to d
		if d == 0 || round > 2 {
			return 0, false
		}
		y, z = d, b
	}
	if z == 0 {
		return 0, false
	}
	if round > 0 {
		return mathModel(5+int(round), x, y, z)
	}
	n := new(big.Int).SetUint64(x)
	n.Mul(n, new(big.Int).SetUint64(y)).Quo(n, new(big.Int).SetUint64(z))
	return n.Uint64(), n.IsUint64()
}

func TestStdlibFixed(t *testing.T) {
	stdlib(t, 1_000_000, func(t *testing.T, l exam) {
		names := []string{"fixed.MulFloor", "fixed.MulCeil", "fixed.DivFloor", "fixed.DivCeil", "fixed.Rescale"}
		scale := func(op int, a, b, d, round uint64) types.Transaction {
			return l.call("scale(uint64,uint64,uint64,uint64,uint64)uint64", word(uint64(op)), word(a), word(b), word(d), word(round))
		}
		const top, micro = ^uint64(0), 1_000_000
		cases := [][3]uint64{{0, 5, micro}, {micro, micro, micro}, {1_500_000, 2_500_000, micro}, {1, 1, micro}, {1, micro - 1, micro}, {1, micro + 1, micro},
			{top, micro, micro}, {top, top, top}, {top, 1, 2}, {5, 2, 1}, {10, 4, 6}, {7, 100, micro}, {123_456_789, micro, 100}, {123_456_750, micro, 100},
			{123_456_749, micro, 100}, {150, 100, 1}, {149, 100, 1}, {1 << 40, 1 << 40, 1 << 20}}
		rng := rand.New(rand.NewSource(43))
		for range 24 {
			cases = append(cases, [3]uint64{rng.Uint64() >> 20, rng.Uint64()>>20 + 1, rng.Uint64()>>20 + 1})
		}
		product := func(op int, round uint64) string { // where a quotient that is too large traps
			if op%2 == 1 || round > 0 {
				return "MulDiv(a, b, d)" // in math
			}
			return []string{"MulDiv(a, b, scale)", "", "MulDiv(a, scale, b)", "", "MulDiv(x, to, from)"}[op]
		}
		traps := 0
		for op, name := range names {
			var want []uint64
			var calls []types.Transaction
			for _, c := range cases {
				for round := range uint64(3) {
					if round > 0 && op < 4 {
						break
					}
					call := scale(op, c[0], c[1], c[2], round)
					if n, ok := fixedModel(op, c[0], c[1], c[2], round); ok {
						want, calls = append(want, n), append(calls, call)
						continue
					}
					traps++ // the result does not fit
					l.refuses(name, product(op, round), call)
				}
			}
			l.each(name, want, calls)
		}
		t.Logf("%d calls trap in the model", traps)
		const noScale = "the scale is zero"
		for _, c := range []struct {
			op             int
			a, b, d, round uint64
			site           string
		}{
			{0, 1, 1, 0, 0, noScale}, {1, 1, 1, 0, 0, noScale}, {0, 0, 0, 0, 0, noScale}, {1, 0, 0, 0, 0, noScale},
			{2, 1, 1, 0, 0, noScale}, {3, 1, 1, 0, 0, noScale}, {2, 0, 0, 0, 0, noScale}, {3, 0, 0, 0, 0, noScale},
			{2, 1, 0, 1, 0, "MulDiv(a, scale, b)"}, {3, 1, 0, 1, 0, "MulDiv(a, b, d)"},
			{4, 1, 1, 0, 0, noScale}, {4, 1, 1, 0, 1, noScale}, {4, 1, 1, 0, 2, noScale}, {4, 0, 0, 0, 3, noScale},
			{4, 1, 0, 1, 0, "MulDiv(x, to, from)"}, {4, 1, 0, 1, 1, "MulDiv(a, b, d)"}, {4, 1, 0, 1, 2, "MulDiv(a, b, d)"},
			{4, 1, 1, 1, 3, "unknown rounding"}, {4, 1, 1, 1, top, "unknown rounding"},
			// The quotient still fits, its successor does not.
			{1, (5<<64 - 1) / 6, 6, 5, 0, "q + 1"}, {3, (5<<64 - 1) / 6, 5, 6, 0, "q + 1"}, {4, (5<<64 - 1) / 6, 5, 6, 1, "q + 1"}, {4, (5<<64 - 1) / 6, 5, 6, 2, "q + 1"},
		} {
			if _, ok := fixedModel(c.op, c.a, c.b, c.d, c.round); ok {
				t.Fatal("the model has an answer", c)
			}
			l.refuses(names[c.op], c.site, scale(c.op, c.a, c.b, c.d, c.round))
		}
	})
}
