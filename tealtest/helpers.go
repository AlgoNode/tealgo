package tealtest

import (
	"context"
	"errors"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Do is Call for a method that uses boxes, assets, other accounts or
// applications, or that makes inner transactions. It names what the call uses,
// see WithAccess, and pays that many minimum fees: one for the call and one for
// each inner transaction with Fee: 0.
func (a *App) Do(from crypto.Account, fees uint64, method string, args ...any) (any, error) {
	p, err := a.ready(from, fees, method, args)
	if err != nil {
		return nil, err
	}
	r, err := a.Send(p)
	return r.ReturnValue, err
}

// Cost is the number of units that Do would use for the same call, with all
// calls that it makes. Nothing is sent.
func (a *App) Cost(from crypto.Account, fees uint64, method string, args ...any) (uint64, error) {
	p, err := a.ready(from, fees, method, args)
	if err != nil {
		return 0, err
	}
	var group transaction.AtomicTransactionComposer
	if err := Add(&group, p); err != nil {
		return 0, err
	}
	r, err := group.Simulate(context.Background(), a.Node.Algod, models.SimulateRequest{})
	if err != nil {
		return 0, a.Node.Explain(err)
	}
	g := r.SimulateResponse.TxnGroups[0]
	if g.FailureMessage != "" {
		return 0, a.Node.Explain(errors.New(g.FailureMessage))
	}
	return g.AppBudgetConsumed, nil
}

// Try is Do without a trace in the ledger: the node simulates the call and
// drops what it changed. The call needs no references, can log more than the
// ledger takes, and has maxExtra units besides its own. So it answers what a
// function computes, and Cost or Do whether a real call can.
func (a *App) Try(from crypto.Account, fees uint64, method string, args ...any) (any, error) {
	p, err := a.Params(from, method, args...)
	if err != nil {
		return nil, err
	}
	p.SuggestedParams.Fee *= types.MicroAlgos(fees)
	var group transaction.AtomicTransactionComposer
	if err := Add(&group, p); err != nil {
		return nil, err
	}
	r, err := group.Simulate(context.Background(), a.Node.Algod, models.SimulateRequest{AllowUnnamedResources: true, AllowMoreLogging: true, ExtraOpcodeBudget: maxExtra})
	if err != nil {
		return nil, a.Node.Explain(err)
	}
	if text := r.SimulateResponse.TxnGroups[0].FailureMessage; text != "" {
		return nil, a.Node.explain(errors.New(text), a.Contract)
	}
	if len(r.MethodResults) == 0 {
		return nil, nil // a bare call
	}
	return r.MethodResults[0].ReturnValue, r.MethodResults[0].DecodeError
}

// maxExtra is the most units that a node adds to a simulated group.
const maxExtra = 320_000

func (a *App) ready(from crypto.Account, fees uint64, method string, args []any) (transaction.AddMethodCallParams, error) {
	p, err := a.Params(from, method, args...)
	if err != nil {
		return p, err
	}
	p.SuggestedParams.Fee *= types.MicroAlgos(fees)
	return a.WithAccess(p)
}

// Payment is a signed payment in microAlgos, as the argument of a method with a
// parameter of type pay.
func (n *Node) Payment(t testing.TB, from crypto.Account, to types.Address, amount uint64) transaction.TransactionWithSigner {
	t.Helper()
	tx, err := transaction.MakePaymentTxn(from.Address.String(), to.String(), amount, n.note(), "", n.suggested(t))
	return signed(t, from, tx, err)
}

// Transfer is a signed asset transfer, as the argument of a method with a
// parameter of type axfer. A transfer of zero to oneself is an opt-in.
func (n *Node) Transfer(t testing.TB, from crypto.Account, to types.Address, asset, amount uint64) transaction.TransactionWithSigner {
	t.Helper()
	tx, err := transaction.MakeAssetTransferTxn(from.Address.String(), to.String(), amount, n.note(), n.suggested(t), "", asset)
	return signed(t, from, tx, err)
}

// Asset creates an asset without decimals. All units belong to the account.
func (n *Node) Asset(t testing.TB, from crypto.Account, total uint64) uint64 {
	t.Helper()
	tx, err := transaction.MakeAssetCreateTxn(from.Address.String(), n.note(), n.suggested(t), total, 0, false, "", "", "", "", "TEST", "test", "", "")
	id := n.Execute(t, signed(t, from, tx, err))
	info, _, err := n.Algod.PendingTransactionInformation(id[0]).Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return info.AssetIndex
}

// Execute sends transactions as one group, which must succeed, and returns
// their IDs.
func (n *Node) Execute(t testing.TB, txs ...transaction.TransactionWithSigner) []string {
	t.Helper()
	var group transaction.AtomicTransactionComposer
	for _, tx := range txs {
		if err := group.AddTransaction(tx); err != nil {
			t.Fatal(err)
		}
	}
	done, err := group.Execute(n.Algod, context.Background(), 4)
	if err != nil {
		t.Fatal(err)
	}
	return done.TxIDs
}

// Balance is what an account holds in microAlgos.
func (n *Node) Balance(t testing.TB, who types.Address) uint64 {
	t.Helper()
	a, err := n.Algod.AccountInformation(who.String()).Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return a.Amount
}

// Units is what an account holds of an asset, zero without an opt-in.
func (n *Node) Units(t testing.TB, who types.Address, asset uint64) uint64 {
	t.Helper()
	a, err := n.Algod.AccountInformation(who.String()).Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range a.Assets {
		if h.AssetId == asset {
			return h.Amount
		}
	}
	return 0
}

// Round is the last round. The next call runs in the one after it.
func (n *Node) Round(t testing.TB) uint64 {
	t.Helper()
	s, err := n.Algod.Status().Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s.LastRound
}

// Now is the time of the last block, which the next call reads as
// global.LatestTimestamp.
func (n *Node) Now(t testing.TB) uint64 {
	t.Helper()
	b, err := n.Algod.Block(n.Round(t)).Do(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return uint64(b.TimeStamp)
}

// Until moves the time that the next call reads forward. From then on the clock
// stands still until Until moves it again.
func (n *Node) Until(t testing.TB, at uint64) {
	t.Helper()
	offset := func(seconds uint64) {
		if _, err := n.Algod.SetBlockTimeStampOffset(seconds).Do(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n.Round(t) == 0 {
		n.Pay(t, n.Faucet.Address, 0) // the first block has the time of day
	}
	now := n.Now(t)
	if at < now {
		t.Fatalf("the time is %d already, after %d", now, at)
	}
	offset(at - now)
	n.Pay(t, n.Faucet.Address, 0)
	offset(0)
	if now = n.Now(t); now != at {
		t.Fatalf("the time is %d, not %d", now, at)
	}
}

// UntilRound makes empty blocks until the next call runs in the given round.
func (n *Node) UntilRound(t testing.TB, round uint64) {
	t.Helper()
	next := n.Round(t) + 1
	if round < next {
		t.Fatalf("the next round is %d already, after %d", next, round)
	}
	var sp types.SuggestedParams
	for i := uint64(0); i < round-next; i++ {
		if i%500 == 0 { // a transaction is valid for 1,000 rounds
			sp = n.suggested(t)
		}
		to := n.Faucet.Address.String()
		tx, err := transaction.MakePaymentTxn(to, to, 0, n.note(), "", sp)
		if err == nil {
			var signed []byte
			if _, signed, err = crypto.SignTransaction(n.Faucet.PrivateKey, tx); err == nil {
				_, err = n.Algod.SendRawTransaction(signed).Do(context.Background())
			}
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if now := n.Round(t) + 1; now != round {
		t.Fatalf("the next round is %d, not %d", now, round)
	}
}

func (n *Node) suggested(t testing.TB) types.SuggestedParams {
	t.Helper()
	sp, err := n.params()
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

func signed(t testing.TB, from crypto.Account, tx types.Transaction, err error) transaction.TransactionWithSigner {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return transaction.TransactionWithSigner{Txn: tx, Signer: transaction.BasicAccountTransactionSigner{Account: from}}
}
