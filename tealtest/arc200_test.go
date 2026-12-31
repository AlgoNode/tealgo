package tealtest_test

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

const tokenFile = "../stdlib/testdata/token.go"

// books is the token as ARC-200 describes it, in Go.
type books struct {
	balance   map[types.Address]*big.Int
	allowance map[[2]types.Address]*big.Int
	supply    *big.Int
}

func in[K comparable](m map[K]*big.Int, k K) *big.Int {
	if m[k] == nil {
		m[k] = new(big.Int)
	}
	return m[k]
}

func (b *books) move(from, to types.Address, n *big.Int) bool {
	if in(b.balance, from).Cmp(n) < 0 {
		return false
	}
	b.balance[from] = new(big.Int).Sub(in(b.balance, from), n)
	b.balance[to] = new(big.Int).Add(in(b.balance, to), n)
	return true
}

type token struct {
	t    *testing.T
	node *tealtest.Node
	app  *tealtest.App
}

func pairBox(owner, spender types.Address) types.AppBoxReference {
	key := sha512256(string(owner[:]) + string(spender[:]))
	return types.AppBoxReference{Name: append([]byte("arc200_a"), key[:]...)}
}

// send calls with the boxes of the accounts and returns the result and the
// logs before it.
func (k token) send(from crypto.Account, boxes []types.AppBoxReference, method string, args ...any) (any, [][]byte, error) {
	k.t.Helper()
	return k.after(nil, from, boxes, method, args...)
}

// after is send behind other transactions of the group.
func (k token) after(before []transaction.TransactionWithSigner, from crypto.Account, boxes []types.AppBoxReference, method string, args ...any) (any, [][]byte, error) {
	k.t.Helper()
	p := must[transaction.AddMethodCallParams](k.t)(k.app.Params(from, method, args...))
	p.BoxReferences = boxes
	var group transaction.AtomicTransactionComposer
	for _, tx := range before {
		if err := group.AddTransaction(tx); err != nil {
			k.t.Fatal(err)
		}
	}
	if err := tealtest.Add(&group, p); err != nil {
		k.t.Fatal(err)
	}
	done, err := group.Execute(k.node.Algod, context.Background(), 4)
	if err != nil {
		return nil, nil, k.node.Explain(err)
	}
	r := done.MethodResults[len(done.MethodResults)-1]
	logs := r.TransactionInfo.Logs
	if r.Method.Returns.Type != "void" {
		logs = logs[:len(logs)-1]
	}
	return r.ReturnValue, logs, nil
}

// boxPrice is the minimum balance of one box, 40 bytes of name and 32 of value.
const boxPrice = 2500 + 400*(8+32+32)

// price is the payment for the box of an allowance.
func (k token) price(from crypto.Account, amount uint64) []transaction.TransactionWithSigner {
	k.t.Helper()
	return []transaction.TransactionWithSigner{k.node.Payment(k.t, from, k.app.Address(), amount)}
}

func sha512256(text string) [32]byte { return sha512.Sum512_256([]byte(text)) }

func event(signature string, a, b types.Address, n *big.Int) []byte {
	sum := sha512256(signature)
	return bytes.Join([][]byte{sum[:4], a[:], b[:], n.FillBytes(make([]byte, 32))}, nil)
}

// A contract with a map of its own beside the token. The creator issues a code,
// and whoever presents it gets the units.
const voucherSource = `//tealgo:app global=0,1
package voucher

import "tealgo/arc200"

var vouchers = BoxMap[[61]byte, uint256]("PREFIX")

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Issue(code [61]byte, units uint256) {
	Assert(txn.Sender == app.Creator, "only the creator")
	vouchers[code] = units
}

//tealgo:method
func Redeem(code [61]byte) {
	arc200.Mint(txn.Sender, vouchers[code])
	delete(vouchers, code)
}

//tealgo:method call NoOp name=arc200_approve
func Approve(spender address, value uint256) bool { return arc200.Approve(spender, value) }

//tealgo:method call NoOp name=arc200_allowance readonly
func Allowance(owner, spender address) uint256 { return arc200.Allowance(owner, spender) }

//tealgo:readonly
func Supply() uint256 { return arc200.TotalSupply() }

//tealgo:clear
func Clear() bool { return true }
`

// TestAllowanceIsAVoucher: an allowance must not be a box of the contract. An
// attacker looks for an address that starts with the prefix of a map. Here the
// prefix is made from the address, which is the same without the search.
func TestAllowanceIsAVoucher(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			node := tealtest.StartAVM(t, version)
			creator, mallory, spender := node.Account(t, 100_000_000), node.Account(t, 100_000_000), node.Account(t, 100_000_000)
			name := slices.Concat(mallory.Address[:], spender.Address[:])
			var prefix strings.Builder
			for _, b := range name[:3] {
				fmt.Fprintf(&prefix, "\\x%02x", b)
			}
			file := filepath.Join(t.TempDir(), "voucher.go")
			if err := os.WriteFile(file, []byte(strings.Replace(voucherSource, "PREFIX", prefix.String(), 1)), 0o600); err != nil {
				t.Fatal(err)
			}
			app := must[*tealtest.App](t)(node.Create(tealtest.BuildWith(t, file, compiler.Options{AVM: version}), creator, ""))
			node.Pay(t, app.Address(), 1_000_000)
			code := name[3:]
			if _, err := app.Do(mallory, 1, "arc200_approve", spender.Address, 1_000_000); err != nil {
				t.Fatal(err)
			}
			if _, err := app.Do(spender, 1, "redeem", code); err == nil {
				t.Error("a code that nobody issued is worth", must[any](t)(app.Do(creator, 1, "supply")), "units")
			}
			// Both exist side by side, and the contract keeps its own.
			if _, err := app.Do(creator, 1, "issue", code, 7); err != nil {
				t.Fatal(err)
			}
			if got := must[any](t)(app.Do(creator, 1, "arc200_allowance", mallory.Address, spender.Address)); fmt.Sprint(got) != "1000000" {
				t.Error("the voucher changes the allowance to", got)
			}
			if _, err := app.Do(spender, 1, "redeem", code); err != nil {
				t.Error(err)
			}
			if got := must[any](t)(app.Do(creator, 1, "supply")); fmt.Sprint(got) != "7" {
				t.Error("supply", got)
			}
		})
	}
}

func TestARC200(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			testToken(t, tealtest.StartAVM(t, version), version)
		})
	}
}

func testToken(t *testing.T, node *tealtest.Node, version int) {
	contract := tealtest.BuildWith(t, tokenFile, compiler.Options{AVM: version})
	admin := node.Account(t, 100_000_000)
	users := []crypto.Account{admin, node.Account(t, 100_000_000), node.Account(t, 100_000_000), node.Account(t, 100_000_000)}
	app := must[*tealtest.App](t)(node.Create(contract, admin, ""))
	node.Pay(t, app.Address(), 10_000_000)
	k := token{t, node, app}
	model := &books{map[types.Address]*big.Int{}, map[[2]types.Address]*big.Int{}, new(big.Int)}

	fixed := func(method string, want any) {
		t.Helper()
		got, _, err := k.send(users[1], nil, method)
		if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("AVM %d %s: %v %v", version, method, got, err)
		}
	}
	fixed("arc200_name", append([]byte("Example"), make([]byte, 25)...))
	fixed("arc200_symbol", append([]byte("EXA"), make([]byte, 5)...))
	fixed("arc200_decimals", uint8(6))
	for id, want := range map[uint32]bool{0x4e22a3ba: true, 0xffffffff: false, 0: false} {
		got, _, err := k.send(users[1], nil, "supportsInterface", binary.BigEndian.AppendUint32(nil, id))
		if err != nil || got != want {
			t.Errorf("AVM %d interface %x: %v %v", version, id, got, err)
		}
	}

	// All balances and allowances of the model must be those of the ledger.
	audit := func(step int) {
		t.Helper()
		sum := new(big.Int)
		for _, u := range users {
			got, _, err := k.send(admin, []types.AppBoxReference{box("arc200_b", u.Address)}, "arc200_balanceOf", u.Address)
			if err != nil || got.(*big.Int).Cmp(in(model.balance, u.Address)) != 0 {
				t.Fatalf("AVM %d step %d: balance %v, want %v: %v", version, step, got, in(model.balance, u.Address), err)
			}
			sum.Add(sum, got.(*big.Int))
			for _, s := range users {
				got, _, err := k.send(admin, []types.AppBoxReference{pairBox(u.Address, s.Address)}, "arc200_allowance", u.Address, s.Address)
				if want := in(model.allowance, [2]types.Address{u.Address, s.Address}); err != nil || got.(*big.Int).Cmp(want) != 0 {
					t.Fatalf("AVM %d step %d: allowance %v, want %v: %v", version, step, got, want, err)
				}
			}
		}
		got, _, err := k.send(admin, nil, "arc200_totalSupply")
		if err != nil || got.(*big.Int).Cmp(model.supply) != 0 || sum.Cmp(model.supply) != 0 {
			t.Fatalf("AVM %d step %d: supply %v, balances %v, want %v: %v", version, step, got, sum, model.supply, err)
		}
	}

	r := rand.New(rand.NewSource(int64(version)))
	limit := new(big.Int).Lsh(big.NewInt(1), 256)
	amount := func(near *big.Int) *big.Int {
		switch r.Intn(6) {
		case 0:
			return new(big.Int)
		case 1, 2:
			return new(big.Int).Set(near) // exactly all of it
		case 3:
			if n := new(big.Int).Add(near, big.NewInt(1)); n.Cmp(limit) < 0 {
				return n
			}
		}
		return new(big.Int).Rand(r, new(big.Int).Add(near, big.NewInt(1)))
	}
	outcomes := map[string]int{}
	for step := range 160 {
		who, a, b := users[r.Intn(4)], users[r.Intn(4)], users[r.Intn(4)]
		boxes := []types.AppBoxReference{box("arc200_b", a.Address), box("arc200_b", b.Address), pairBox(a.Address, who.Address), pairBox(who.Address, b.Address)}
		var err error
		var logs [][]byte
		var result any = true
		var want []byte
		var refusal string
		var kind string
		switch pick := r.Intn(9); {
		case pick < 2:
			kind = "mint"
			n := amount(big.NewInt(1_000_000))
			if r.Intn(4) != 0 {
				who = admin
			}
			_, logs, err = k.send(who, boxes, "mint", b.Address, n)
			total := new(big.Int).Add(model.supply, n)
			switch {
			case who.Address != admin.Address:
				refusal = "only the creator"
			case total.Cmp(limit) >= 0:
				refusal = "supply above uint256"
			default:
				model.supply = total
				model.balance[b.Address] = new(big.Int).Add(in(model.balance, b.Address), n)
				want = event("arc200_Transfer(address,address,uint256)", types.Address{}, b.Address, n)
			}
		case pick < 3:
			kind = "burn"
			n := amount(in(model.balance, who.Address))
			_, logs, err = k.send(who, []types.AppBoxReference{box("arc200_b", who.Address)}, "burn", n)
			if in(model.balance, who.Address).Cmp(n) < 0 {
				refusal = "balance too low"
			} else {
				model.balance[who.Address] = new(big.Int).Sub(in(model.balance, who.Address), n)
				model.supply = new(big.Int).Sub(model.supply, n)
				want = event("arc200_Transfer(address,address,uint256)", who.Address, types.Address{}, n)
			}
		case pick < 5:
			kind = "transfer"
			n := amount(in(model.balance, who.Address))
			result, logs, err = k.send(who, []types.AppBoxReference{box("arc200_b", who.Address), box("arc200_b", b.Address)}, "arc200_transfer", b.Address, n)
			if model.move(who.Address, b.Address, n) {
				want = event("arc200_Transfer(address,address,uint256)", who.Address, b.Address, n)
			} else {
				refusal = "balance too low"
			}
		case pick < 7:
			kind = "approve"
			n := amount(in(model.balance, who.Address))
			var before []transaction.TransactionWithSigner
			if in(model.allowance, [2]types.Address{who.Address, b.Address}).Sign() == 0 && n.Sign() > 0 {
				before = k.price(who, boxPrice)
				kind = "approve with a new box"
			}
			result, logs, err = k.after(before, who, boxes, "arc200_approve", b.Address, n)
			model.allowance[[2]types.Address{who.Address, b.Address}] = n
			want = event("arc200_Approval(address,address,uint256)", who.Address, b.Address, n)
		default:
			kind = "transferFrom"
			// Prefer a pair with an allowance, or most calls would be refused.
			for pair, left := range model.allowance {
				if left.Sign() > 0 && r.Intn(2) == 0 {
					for _, u := range users {
						if u.Address == pair[0] {
							a = u
						}
						if u.Address == pair[1] {
							who = u
						}
					}
				}
			}
			boxes = []types.AppBoxReference{box("arc200_b", a.Address), box("arc200_b", b.Address), pairBox(a.Address, who.Address)}
			pair := [2]types.Address{a.Address, who.Address}
			n := amount(in(model.allowance, pair))
			result, logs, err = k.send(who, boxes, "arc200_transferFrom", a.Address, b.Address, n)
			switch {
			case in(model.allowance, pair).Cmp(n) < 0:
				refusal = "allowance too low"
			case !model.move(a.Address, b.Address, n):
				refusal = "balance too low"
			default:
				model.allowance[pair] = new(big.Int).Sub(in(model.allowance, pair), n)
				want = event("arc200_Transfer(address,address,uint256)", a.Address, b.Address, n)
			}
		}
		outcomes[kind+" "+refusal]++
		if refusal != "" {
			var f *tealtest.Failure
			if !errors.As(err, &f) || f.Message != refusal {
				t.Fatalf("AVM %d step %d %s: want %q, got %v", version, step, kind, refusal, err)
			}
			continue
		}
		if err != nil || result != true && result != nil || len(logs) != 1 || !bytes.Equal(logs[0], want) {
			t.Fatalf("AVM %d step %d %s: %v, logs %x, want %x: %v", version, step, kind, result, logs, want, err)
		}
		if step%20 == 19 {
			audit(step)
		}
	}
	audit(160)
	// The largest supply is 2^256-1.
	room := new(big.Int).Sub(limit, model.supply)
	last := []types.AppBoxReference{box("arc200_b", admin.Address)}
	var full *tealtest.Failure
	if _, _, err := k.send(admin, last, "mint", admin.Address, room); !errors.As(err, &full) || full.Message != "supply above uint256" {
		t.Errorf("AVM %d: %v", version, err)
	}
	room.Sub(room, big.NewInt(1))
	if _, _, err := k.send(admin, last, "mint", admin.Address, room); err != nil {
		t.Errorf("AVM %d: %v", version, err)
	}
	model.supply = new(big.Int).Add(model.supply, room)
	model.balance[admin.Address] = new(big.Int).Add(in(model.balance, admin.Address), room)
	audit(161)
	for _, k := range []string{"mint ", "mint only the creator", "burn ", "burn balance too low", "transfer ", "transfer balance too low",
		"approve ", "approve with a new box ", "transferFrom ", "transferFrom allowance too low", "transferFrom balance too low"} {
		if outcomes[k] == 0 {
			t.Errorf("AVM %d: %q never happened: %v", version, k, outcomes)
		}
	}

	// A balance that returns to zero gives its deposit back.
	empty := must[*tealtest.App](t)(node.Create(contract, admin, ""))
	node.Pay(t, empty.Address(), 10_000_000)
	e := token{t, node, empty}
	deposit := func() uint64 {
		info, err := node.Algod.AccountInformation(empty.Address().String()).Do(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return info.MinBalance
	}
	before := deposit()
	own := []types.AppBoxReference{box("arc200_b", admin.Address)}
	_, _, err := e.send(admin, own, "mint", admin.Address, big.NewInt(5))
	if held := deposit(); err != nil || held != before+boxPrice {
		t.Errorf("AVM %d: deposit %d after %d: %v", version, held, before, err)
	}
	_, _, err = e.send(admin, own, "burn", big.NewInt(5))
	if held := deposit(); err != nil || held != before {
		t.Errorf("AVM %d: deposit %d after %d: %v", version, held, before, err)
	}

	pair := []types.AppBoxReference{pairBox(admin.Address, users[1].Address)}
	// Nobody locks Algos of the application by an approval: who approves pays.
	refused := func(what, message string, before []transaction.TransactionWithSigner) {
		t.Helper()
		_, _, err := e.after(before, admin, pair, "arc200_approve", users[1].Address, big.NewInt(5))
		var f *tealtest.Failure
		if !errors.As(err, &f) || f.Message != message {
			t.Errorf("AVM %d %s: want %q, got %v", version, what, message, err)
		}
	}
	refused("nothing paid", "no payment for the new box", nil)
	refused("too little", "wrong amount", e.price(admin, boxPrice-1))
	refused("paid by another", "wrong sender", e.price(users[2], boxPrice))
	refused("paid to another", "wrong receiver", []transaction.TransactionWithSigner{node.Payment(t, admin, admin.Address, boxPrice)})
	refused("another transaction before", "wrong kind of transaction", append(e.price(admin, boxPrice), node.Transfer(t, admin, admin.Address, node.Asset(t, admin, 1), 0)))
	_, _, err = e.after(e.price(admin, boxPrice), admin, pair, "arc200_approve", users[1].Address, big.NewInt(5))
	if held := deposit(); err != nil || held != before+boxPrice {
		t.Errorf("AVM %d: deposit %d after %d: %v", version, held, before, err)
	}
	if _, _, err := e.send(admin, pair, "arc200_approve", users[1].Address, big.NewInt(6)); err != nil {
		t.Errorf("AVM %d: another amount in the same box: %v", version, err)
	}
	_, _, err = e.send(admin, pair, "arc200_approve", users[1].Address, new(big.Int))
	if held := deposit(); err != nil || held != before {
		t.Errorf("AVM %d: allowance keeps deposit %d after %d: %v", version, held, before, err)
	}

	// The interface of the package calls a token of another application.
	if _, _, err := e.send(admin, []types.AppBoxReference{box("arc200_b", app.Address())}, "mint", app.Address(), big.NewInt(9)); err != nil {
		t.Fatal(err)
	}
	pay := func(n int64) error {
		p := must[transaction.AddMethodCallParams](t)(app.Params(admin, "pay_out", empty.ID, users[2].Address, big.NewInt(n)))
		p.ForeignApps, p.SuggestedParams.Fee = []uint64{empty.ID}, 2000
		for _, b := range []types.AppBoxReference{box("arc200_b", app.Address()), box("arc200_b", users[2].Address)} {
			b.AppID = empty.ID
			p.BoxReferences = append(p.BoxReferences, b)
		}
		_, err := app.Send(p)
		return err
	}
	if err := pay(10); err == nil {
		t.Errorf("AVM %d: paid more than it has", version)
	}
	if err := pay(9); err != nil {
		t.Errorf("AVM %d: %v", version, err)
	}
	got, _, err := e.send(admin, []types.AppBoxReference{box("arc200_b", users[2].Address)}, "arc200_balanceOf", users[2].Address)
	if err != nil || got.(*big.Int).Int64() != 9 {
		t.Errorf("AVM %d: %v %v", version, got, err)
	}
	e.zeroAddress(version, admin, users[2])
}

// zeroAddress takes a token of 9 units that holder has. Only Burn may name the
// zero address as the receiver, or an indexer would count a burn that is none.
func (e token) zeroAddress(version int, admin, holder crypto.Account) {
	t, zero := e.t, types.Address{}
	unit, held := big.NewInt(1), box("arc200_b", holder.Address)
	fails := func(what, message string, err error) {
		t.Helper()
		var f *tealtest.Failure
		if !errors.As(err, &f) || f.Message != message {
			t.Errorf("AVM %d %s: want %q, got %v", version, what, message, err)
		}
	}
	emits := func(what string, want []byte, logs [][]byte, err error) {
		t.Helper()
		if err != nil || len(logs) != 1 || !bytes.Equal(logs[0], want) {
			t.Errorf("AVM %d %s: logs %x, want %x: %v", version, what, logs, want, err)
		}
	}
	const transfer, approval = "arc200_Transfer(address,address,uint256)", "arc200_Approval(address,address,uint256)"
	const refusal = "only Burn sends to the zero address"

	allowed := []types.AppBoxReference{pairBox(holder.Address, admin.Address)}
	if _, _, err := e.after(e.price(holder, boxPrice), holder, allowed, "arc200_approve", admin.Address, big.NewInt(5)); err != nil {
		t.Fatal(err)
	}
	boxes := []types.AppBoxReference{held, box("arc200_b", zero), allowed[0]}
	for _, n := range []*big.Int{new(big.Int), unit} {
		_, _, err := e.send(holder, boxes[:2], "arc200_transfer", zero, n)
		fails("transfer to zero", refusal, err)
		_, _, err = e.send(admin, boxes, "arc200_transferFrom", holder.Address, zero, n)
		fails("transferFrom to zero", refusal, err)
		_, _, err = e.send(admin, boxes[:2], "mint", zero, n)
		fails("mint to zero", refusal, err)
	}
	_, logs, err := e.send(holder, boxes[:1], "burn", unit)
	emits("burn", event(transfer, holder.Address, zero, unit), logs, err)
	for _, tc := range []struct {
		boxes  []types.AppBoxReference
		method string
		args   []any
		want   int64
	}{
		{boxes[:1], "arc200_balanceOf", []any{holder.Address}, 8},
		{boxes[1:2], "arc200_balanceOf", []any{zero}, 0},
		{nil, "arc200_totalSupply", nil, 8},
		{allowed, "arc200_allowance", []any{holder.Address, admin.Address}, 5},
	} {
		if got, _, err := e.send(admin, tc.boxes, tc.method, tc.args...); err != nil || got.(*big.Int).Int64() != tc.want {
			t.Errorf("AVM %d %s%v: %v, want %d: %v", version, tc.method, tc.args, got, tc.want, err)
		}
	}

	// The zero address has nothing and approves nobody, so only nothing leaves it.
	from := []types.AppBoxReference{held, box("arc200_b", zero), pairBox(zero, admin.Address)}
	_, _, err = e.send(admin, from, "arc200_transferFrom", zero, holder.Address, unit)
	fails("transferFrom of zero", "allowance too low", err)
	_, logs, err = e.send(admin, from, "arc200_transferFrom", zero, holder.Address, new(big.Int))
	emits("nothing of zero", event(transfer, zero, holder.Address, new(big.Int)), logs, err)

	// An allowance for the zero address is stored, though nobody can use it.
	useless := []types.AppBoxReference{pairBox(holder.Address, zero)}
	_, logs, err = e.after(e.price(holder, boxPrice), holder, useless, "arc200_approve", zero, unit)
	emits("approve zero", event(approval, holder.Address, zero, unit), logs, err)
	_, logs, err = e.send(holder, useless, "arc200_approve", zero, new(big.Int))
	emits("approve zero again", event(approval, holder.Address, zero, new(big.Int)), logs, err)
}
