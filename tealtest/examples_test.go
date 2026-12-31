package tealtest_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// sender sends calls with what they refer to and with fees for inner
// transactions.
type sender struct {
	t      *testing.T
	app    *tealtest.App
	boxes  []types.AppBoxReference
	assets []uint64
}

func (s sender) try(from crypto.Account, fee uint64, method string, args ...any) (any, error) {
	s.t.Helper()
	p := must[transaction.AddMethodCallParams](s.t)(s.app.Params(from, method, args...))
	p.BoxReferences, p.ForeignAssets, p.SuggestedParams.Fee = s.boxes, s.assets, types.MicroAlgos(fee)
	r, err := s.app.Send(p)
	return r.ReturnValue, err
}

func (s sender) call(from crypto.Account, fee uint64, method string, args ...any) any {
	s.t.Helper()
	return must[any](s.t)(s.try(from, fee, method, args...))
}

// signed makes a payment or a transfer that a method takes as an argument. The
// asset zero stands for Algos.
func signed(t *testing.T, node *tealtest.Node, from crypto.Account, to types.Address, asset, amount uint64) transaction.TransactionWithSigner {
	t.Helper()
	sp := must[types.SuggestedParams](t)(node.Algod.SuggestedParams().Do(context.Background()))
	sp.FlatFee, sp.Fee = true, types.MicroAlgos(sp.MinFee)
	tx, err := transaction.MakePaymentTxn(from.Address.String(), to.String(), amount, nil, "", sp)
	if asset != 0 {
		tx, err = transaction.MakeAssetTransferTxn(from.Address.String(), to.String(), amount, nil, sp, "", asset)
	}
	if err != nil {
		t.Fatal(err)
	}
	return transaction.TransactionWithSigner{Txn: tx, Signer: transaction.BasicAccountTransactionSigner{Account: from}}
}

func box(prefix string, who types.Address) types.AppBoxReference {
	return types.AppBoxReference{Name: append([]byte(prefix), who[:]...)}
}

func TestExchange(t *testing.T) {
	const file = examples + "exchange.go"
	node := tealtest.Start(t)
	user := node.Account(t, 100_000_000)
	create := must[*tealtest.App](t)

	// Two assets of the user.
	var coins []uint64
	for range 2 {
		sp := must[types.SuggestedParams](t)(node.Algod.SuggestedParams().Do(context.Background()))
		from := user.Address.String()
		tx, err := transaction.MakeAssetCreateTxn(from, []byte{byte(len(coins))}, sp, 1<<62, 0, false, from, from, from, from, "C", "Coin", "", "")
		if err != nil {
			t.Fatal(err)
		}
		var group transaction.AtomicTransactionComposer
		if err := group.AddTransaction(transaction.TransactionWithSigner{Txn: tx, Signer: transaction.BasicAccountTransactionSigner{Account: user}}); err != nil {
			t.Fatal(err)
		}
		done := must[transaction.ExecuteResult](t)(group.Execute(node.Algod, context.Background(), 4))
		info, _, err := node.Algod.PendingTransactionInformation(done.TxIDs[0]).Do(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		coins = append(coins, info.AssetIndex)
	}
	c := tealtest.Build(t, file, nil)
	_, err := node.Create(c, user, "create", 1000)
	refused(t, err, 0, file, "fee < whole/10", "fee is too high")
	app := create(node.Create(c, user, "create", 30))
	node.Pay(t, app.Address(), 1_000_000)
	s := sender{t, app, []types.AppBoxReference{box("s", user.Address)}, coins}
	give := func(coin int, amount uint64) transaction.TransactionWithSigner {
		return signed(t, node, user, app.Address(), coins[coin], amount)
	}

	s.call(user, 3000, "open", coins[0], coins[1])
	_, err = s.try(user, 3000, "open", coins[0], coins[1])
	refused(t, err, app.ID, file, "!firstID.Exists()", "market is open")
	_, err = s.try(user, 2000, "swap", give(0, 1), 0)
	refused(t, err, app.ID, file, "issued.GetOr(0) > 0", "market has no reserves")
	if made := s.call(user, 1000, "join", give(0, 1_000_000), give(1, 4_000_000), 0); made != uint64(2_000_000-1000) {
		t.Fatal(made)
	}
	_, err = s.try(user, 1000, "join", give(1, 5), give(0, 5), 0)
	refused(t, err, app.ID, file, "id == want", "wrong asset")

	// The answers of the market against the same arithmetic in Go.
	first, second, all := uint64(1_000_000), uint64(4_000_000), uint64(2_000_000)
	answer := func(in, from, to uint64) uint64 {
		net := in - (in*30+9_999)/10_000
		return net * to / (from + net)
	}
	want := answer(10_000, first, second)
	if got := s.call(user, 1000, "quote", coins[0], 10_000); got != want {
		t.Fatal(got, want)
	}
	_, err = s.try(user, 2000, "swap", give(0, 10_000), want+1)
	refused(t, err, app.ID, file, "out >= least", "less than the caller accepts")
	if got := s.call(user, 2000, "swap", give(0, 10_000), want); got != want {
		t.Fatal(got, want)
	}
	first, second = first+10_000, second-want
	want = answer(7_777, second, first)
	if got := s.call(user, 2000, "swap", give(1, 7_777), 0); got != want {
		t.Fatal(got, want)
	}
	first, second = first-want, second+7_777
	made := min(5_000*all/first, 50_000*all/second)
	if got := s.call(user, 1000, "join", give(0, 5_000), give(1, 50_000), made); got != made {
		t.Fatal(got, made)
	}
	first, second, all = first+5_000, second+50_000, all+made
	if got := s.call(user, 1000, "reserves"); !reflect.DeepEqual(got, []any{[]any{first, second}, all}) {
		t.Fatal(got, first, second, all)
	}

	// The rest stays for the shares that nobody owns.
	own := all - 1000
	other := node.Account(t, 1_000_000)
	s.boxes = append(s.boxes, box("s", other.Address))
	s.call(user, 1000, "give", other.Address, own-10)
	if a, b := s.call(user, 1000, "of", user.Address), s.call(user, 1000, "of", other.Address); a != uint64(10) || b != own-10 {
		t.Fatal(a, b)
	}
	_, err = s.try(user, 3000, "leave", 11, []any{0, 0})
	refused(t, err, app.ID, file, "left >= amount", "not enough shares")
	s.call(other, 1000, "give", user.Address, own-10)
	paid := []any{first * own / all, second * own / all}
	if got := s.call(user, 3000, "leave", own, paid); !reflect.DeepEqual(got, paid) {
		t.Fatal(got, paid)
	}
	if left := s.call(user, 1000, "of", user.Address); left != uint64(0) {
		t.Fatal(left)
	}
}

func TestPledges(t *testing.T) {
	const file = examples + "pledges.go"
	node := tealtest.Start(t)
	owner, one, two := node.Account(t, 100_000_000), node.Account(t, 100_000_000), node.Account(t, 100_000_000)
	app := must[*tealtest.App](t)(node.Create(tealtest.Build(t, file, nil), owner, "create"))
	node.Pay(t, app.Address(), 1_000_000)
	s := sender{t: t, app: app, boxes: []types.AppBoxReference{{Name: []byte("terms")}, box("m", one.Address), box("m", two.Address), box("m", owner.Address)}}
	pay := func(from crypto.Account, amount uint64) transaction.TransactionWithSigner {
		return signed(t, node, from, app.Address(), 0, amount)
	}
	const extra = 100_000

	_, err := s.try(one, 1000, "offer", 100, 1)
	refused(t, err, app.ID, file, "txn.Sender == owner", "only the owner")
	_, err = s.try(owner, 1000, "move", 1)
	refused(t, err, app.ID, file, "terms.Exists()", "not in this state")
	s.call(owner, 1000, "offer", 100, 1)
	if n := s.call(owner, 1000, "offer", 1000, 3); n != uint64(2) {
		t.Fatal(n)
	}
	_, err = s.try(owner, 1000, "offer", 100, 2)
	refused(t, err, app.ID, file, "t.Seconds != seconds", "term exists")
	s.call(owner, 1000, "move", 1)

	// Equal amounts with weights of one and three.
	s.call(one, 3000, "pledge", pay(one, 1_000_000+extra), 1_000_000, 0)
	_, err = s.try(one, 3000, "pledge", pay(one, 1_000_000+extra), 1_000_000, 0)
	refused(t, err, app.ID, file, "deposit.Amount == want", "amount of the deposit")
	s.call(two, 3000, "pledge", pay(two, 1_000_000+extra), 1_000_000, 1)
	s.call(owner, 1000, "reward", pay(owner, 400_000))
	if got := s.call(one, 1000, "earned", one.Address); !reflect.DeepEqual(got, []any{uint64(100_000), []any{true, false, false, false}}) {
		t.Fatal(got)
	}
	if slot := s.call(one, 3000, "pledge", pay(one, 2_000_000), 2_000_000, 0); slot != uint64(1) {
		t.Fatal(slot)
	}
	s.call(owner, 1000, "reward", pay(owner, 600_000)) // for a weight of six million
	if n := s.call(owner, 20_000, "sweep", []types.Address{one.Address, owner.Address, two.Address}); n != uint64(2) {
		t.Fatal(n)
	}

	_, err = s.try(one, 2000, "take", 0)
	refused(t, err, app.ID, file, "global.LatestTimestamp >= p.Until", "too early")
	s.call(owner, 1000, "move", 2)
	_, err = s.try(owner, 1000, "move", 0)
	refused(t, err, app.ID, file, "pledged == 0", "not in this state")
	for i, c := range []struct {
		who                  crypto.Account
		slot, amount, earned uint64
	}{{one, 0, 1_000_000, 0}, {one, 1, 2_000_000, 100_000 + 100_000 + 200_000}, {two, 0, 1_000_000, 300_000 + 300_000}} {
		if got := s.call(c.who, 2000, "take", c.slot); got != c.amount {
			t.Fatal(i, got)
		}
		if c.earned != 0 {
			if got := s.call(c.who, 2000, "collect"); got != c.earned {
				t.Fatal(i, got, c.earned)
			}
		}
	}
	if got := s.call(owner, 1000, "state"); !reflect.DeepEqual(got, []any{uint64(2), uint64(0), uint64(0), uint64(0)}) {
		t.Fatal(got)
	}
	s.call(owner, 1000, "move", 0)
	end := must[transaction.AddMethodCallParams](t)(app.Params(owner, ""))
	end.OnComplete, end.BoxReferences, end.SuggestedParams.Fee = types.DeleteApplicationOC, s.boxes, 2000
	must[transaction.ABIMethodResult](t)(app.Send(end))
	info := must[struct{ Amount uint64 }](t)(balance(node, app.Address()))
	if info.Amount != 0 {
		t.Fatal("left in the application", info.Amount)
	}
}

func balance(node *tealtest.Node, who types.Address) (v struct{ Amount uint64 }, err error) {
	info, err := node.Algod.AccountInformation(who.String()).Do(context.Background())
	v.Amount = info.Amount
	return v, err
}

func TestLabels(t *testing.T) {
	const file = examples + "labels.go"
	node := tealtest.Start(t)
	owner, other := node.Account(t, 10_000_000), node.Account(t, 1_000_000)
	c, call := tealtest.Build(t, file, nil), must[any](t)
	_, err := node.Create(c, owner, "create", 8)
	refused(t, err, 0, file, "limit > 0", "limit is one to seven")
	app := must[*tealtest.App](t)(node.Create(c, owner, "create", 3))
	for i, want := range []uint64{1, 2, 2} {
		if got := call(app.Call(owner, "put", []byte{byte(i % 2)}, []byte{'a' + byte(i)})); got != want {
			t.Fatal(i, got)
		}
	}
	for n, want := range []string{"[[99] true]", "[[98] true]", "[[] false]"} {
		if got := call(app.Call(other, "get", n)); fmt.Sprint(got) != want {
			t.Fatal(n, got)
		}
	}
	_, err = app.Call(owner, "put", []byte{3}, []byte("x"))
	refused(t, err, app.ID, file, `n < GMust[uint64]("limit")`, "no such label")
	_, err = app.Call(owner, "put", make([]byte, 5), []byte("x"))
	refused(t, err, app.ID, file, "len(code) <= 4", "code is too long")
	_, err = app.Call(other, "reset")
	refused(t, err, app.ID, file, `Assert(txn.Sender == GMust[address]("owner"))`, "")
	if got := call(app.Call(other, "owner")); fmt.Sprint(got) != fmt.Sprint(owner.Address[:]) {
		t.Fatal(got)
	}
	if got := call(app.Call(owner, "reset")); got != uint64(2) || app.Global(t, "label:\x00\x00\x00\x00\x00\x00\x00\x01") != nil || app.Global(t, "count") != uint64(0) {
		t.Fatal(got)
	}
}
