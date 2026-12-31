// Package golden builds calls to the TealGo golden examples with the Algorand
// Go SDK. The sender signs the app call. Each transfer has its own signer.
package golden

import (
	"context"
	"fmt"

	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// Client binds a compiled application to one caller.
type Client struct {
	App  *tealtest.App
	From crypto.Account
}

// Call describes a prepared request. Inspect Params before signing. An error
// building it is returned by both Simulate and Send.
type Call struct {
	App    *tealtest.App
	Params transaction.AddMethodCallParams
	Err    error
}

// Send submits the signed group and returns the decoded ABI result and receipt.
func (c Call) Send() (transaction.ABIMethodResult, error) {
	if c.Err != nil {
		return transaction.ABIMethodResult{}, c.Err
	}
	return c.App.Send(c.Params)
}

// Simulate signs the same request without committing it. No resource, signature
// or opcode budget overrides are used.
func (c Call) Simulate(ctx context.Context) (models.SimulateTransactionGroupResult, error) {
	var empty models.SimulateTransactionGroupResult
	if c.Err != nil {
		return empty, c.Err
	}
	var g transaction.AtomicTransactionComposer
	if err := tealtest.Add(&g, c.Params); err != nil {
		return empty, err
	}
	r, err := g.Simulate(ctx, c.App.Node.Algod, models.SimulateRequest{})
	if err != nil {
		return empty, err
	}
	groups := r.SimulateResponse.TxnGroups
	if len(groups) != 1 {
		return empty, fmt.Errorf("expected one group, got %d", len(groups))
	}
	if msg := groups[0].FailureMessage; msg != "" {
		return groups[0], fmt.Errorf("simulation failed: %s", msg)
	}
	return groups[0], nil
}

// Leg is a transfer in the atomic group. Use Payment or Transfer for the
// caller's transactions. Counterparties supply their own account and signer.
type Leg struct {
	From, To      types.Address
	Signer        transaction.TransactionSigner
	Amount, Asset uint64
}

func (c Client) Payment(to types.Address, amount uint64) Leg {
	return Leg{From: c.From.Address, To: to, Amount: amount, Signer: transaction.BasicAccountTransactionSigner{Account: c.From}}
}

func (c Client) Transfer(to types.Address, asset, amount uint64) Leg {
	l := c.Payment(to, amount)
	l.Asset = asset
	return l
}

func (l Leg) build(sp types.SuggestedParams, note []byte) (transaction.TransactionWithSigner, error) {
	var tx types.Transaction
	var err error
	if l.Asset == 0 {
		tx, err = transaction.MakePaymentTxn(l.From.String(), l.To.String(), l.Amount, note, "", sp)
	} else {
		tx, err = transaction.MakeAssetTransferTxn(l.From.String(), l.To.String(), l.Amount, note, sp, "", l.Asset)
	}
	return transaction.TransactionWithSigner{Txn: tx, Signer: l.Signer}, err
}

func (c Client) call(name string, inner uint64, args ...any) Call {
	p, err := c.App.Params(c.From, name, args...)
	if err != nil {
		return Call{Err: err}
	}
	for i, arg := range args {
		if l, ok := arg.(Leg); ok {
			if l.Signer == nil {
				return Call{Err: fmt.Errorf("missing signer for transfer %d", i)}
			}
			p.MethodArgs[i], err = l.build(p.SuggestedParams, append(append([]byte(nil), p.Note...), byte(i)))
			if err != nil {
				return Call{Err: err}
			}
		}
	}
	p.SuggestedParams.Fee *= types.MicroAlgos(1 + inner)
	return Call{App: c.App, Params: p}
}

func (c Call) asset(id uint64) Call { c.Params.ForeignAssets = []uint64{id}; return c }
func (c Call) account(a types.Address) Call {
	if a != c.Params.Sender {
		c.Params.ForeignAccounts = []string{a.String()}
	}
	return c
}
func (c Call) box(prefix string) Call {
	c.Params.BoxReferences = []types.AppBoxReference{{Name: append([]byte(prefix), c.Params.Sender[:]...)}}
	return c
}

// Beginner
func (c Client) Greet(name string) Call         { return c.call("greet", 0, []byte(name)) }
func (c Client) Increment(expected uint64) Call { return c.call("increment", 0, expected) }
func (c Client) Deposit(amount uint64) Call {
	return c.call("deposit", 0, c.Payment(c.App.Address(), amount))
}
func (c Client) Withdraw(amount uint64) Call { return c.call("withdraw", 1, amount) }
func (c Client) Receipt(merchant types.Address, amount uint64) Call {
	return c.call("receipt", 0, c.Payment(merchant, amount))
}
func (c Client) Issue(supply uint64) Call { return c.call("issue", 1, supply) }
func (c Client) Vote(support bool) Call   { return c.call("vote", 0, support) }

// Intermediate
func (c Client) Pledge(amount uint64) Call {
	return c.call("pledge", 0, c.Payment(c.App.Address(), amount)).box("p")
}
func (c Client) Collect() Call            { return c.call("collect", 1) }
func (c Client) Refund() Call             { return c.call("refund", 1).box("p") }
func (c Client) OpenAsset(id uint64) Call { return c.call("open", 1, id).asset(id) }
func (c Client) Fund(id, amount uint64) Call {
	return c.call("fund", 0, c.Transfer(c.App.Address(), id, amount))
}
func (c Client) Claim(id uint64) Call { return c.call("claim", 1).asset(id) }
func (c Client) LockEscrow(amount uint64) Call {
	return c.call("lock", 0, c.Payment(c.App.Address(), amount))
}
func (c Client) Settle(to types.Address) Call { return c.call("settle", 1).account(to) }
func (c Client) Buy(price uint64, delivery Leg) Call {
	return c.call("buy", 0, c.Payment(delivery.From, price), delivery).asset(delivery.Asset)
}
func (c Client) Approve(to types.Address) Call { return c.call("approve", 1).account(to) }
func (c Client) LockUntil(amount, delay uint64) Call {
	return c.call("lock", 0, c.Payment(c.App.Address(), amount), delay)
}
func (c Client) Release() Call { return c.call("release", 1) }

// Advanced
func (c Client) OpenPool(id uint64) Call { return c.call("open", 1).asset(id) }
func (c Client) Seed(id, cash, units uint64) Call {
	return c.call("seed", 0, c.Payment(c.App.Address(), cash), c.Transfer(c.App.Address(), id, units))
}
func (c Client) Swap(id, cash, least uint64) Call {
	return c.call("swap", 1, c.Payment(c.App.Address(), cash), least).asset(id)
}
func (c Client) Drain(id uint64) Call { return c.call("drain", 2).asset(id) }
func (c Client) Sponsor(amount uint64) Call {
	return c.call("sponsor", 0, c.Payment(c.App.Address(), amount))
}
func (c Client) Stake(amount uint64) Call {
	return c.call("stake", 0, c.Payment(c.App.Address(), amount)).box("s")
}
func (c Client) Exit() Call                        { return c.call("exit", 1).box("s") }
func (c Client) Propose(value, rounds uint64) Call { return c.call("propose", 0, value, rounds) }
func (c Client) Ballot(id uint64, yes bool) Call   { return c.call("vote", 0, id, yes) }
func (c Client) Current() Call                     { return c.call("current", 0) }
func (c Client) Report(epoch, price uint64) Call   { return c.call("report", 0, epoch, price) }
func (c Client) Read(age uint64) Call              { return c.call("read", 0, age) }
func (c Client) Spawn(start uint64) Call           { return c.call("spawn", 1, start) }
func (c Client) Next(id, expected uint64) Call {
	call := c.call("next", 1, id, expected)
	call.Params.ForeignApps = []uint64{id}
	return call
}
func (c Client) Trade(cost, buy, sell, proceeds Leg, floor uint64) Call {
	return c.call("trade", 0, cost, buy, sell, proceeds, floor)
}
