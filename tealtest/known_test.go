package tealtest_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// TestKnown compares the package ledger with the node, the names of tx with real
// transactions and the address literal with the SDK.
func TestKnown(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			node := tealtest.StartAVM(t, version)
			given := types.Address{31: 1}
			contract := tealtest.BuildWith(t, "testdata/known.go", compiler.Options{AVM: version, Templates: map[string]string{"GIVEN": `"` + given.String() + `"`}})
			user := node.Account(t, 100_000_000)
			app := must[*tealtest.App](t)(node.Create(contract, user, ""))
			ctx := context.Background()
			// The first rounds and the longest life of a transaction.
			for _, life := range []types.Round{0, 1, 1000} {
				p := must[transaction.AddMethodCallParams](t)(app.Params(user, "header"))
				first := &p.SuggestedParams.FirstRoundValid
				if life == 0 {
					*first++ // the round that takes the call
				}
				p.SuggestedParams.LastRoundValid = *first + life
				r, err := app.Send(p)
				if err != nil {
					t.Fatal(life, err)
				}
				header := must[types.Block](t)(node.Algod.Block(uint64(*first) - 1).Do(ctx))
				want := []any{uint64(*first) - 1, header.FeeSink[:], uint64(header.TimeStamp), header.Proposer[:], uint64(header.Bonus)}
				if header.FeeSink.IsZero() || flat(r.ReturnValue) != flat(want) {
					t.Errorf("life %d: got %v, want %v", life, r.ReturnValue, want)
				}
			}
			s := smart{t: t, node: node, app: app}
			gives := func(want any, method string, change func(*transaction.AddMethodCallParams), args ...any) {
				t.Helper()
				p := must[transaction.AddMethodCallParams](t)(app.Params(user, method, args...))
				if change != nil {
					change(&p)
				}
				r, err := app.Send(p)
				if err != nil || flat(r.ReturnValue) != flat(want) {
					t.Errorf("%s%v: got %v, %v, want %v", method, args, r.ReturnValue, err, want)
				}
			}
			gives([]any{uint64(60), uint64(3600), uint64(24 * 3600), uint64(7 * 24 * 3600), uint64(365 * 24 * 3600)}, "durations", nil)

			// An account without Algos, one at its minimum, one above.
			poor, exact := crypto.GenerateAccount().Address, crypto.GenerateAccount().Address
			node.Pay(t, exact, 100_000)
			for _, who := range []types.Address{poor, exact, app.Address()} {
				if who == app.Address() {
					node.Pay(t, who, 123_456)
				}
				want := map[types.Address]uint64{app.Address(): 23_456}[who]
				gives(want, "spendable", func(p *transaction.AddMethodCallParams) { p.ForeignAccounts = []string{who.String()} }, who)
			}
			self := app.Address()
			gives(self[:], "accountOf", nil, app.ID)
			_, err := app.Send(func() transaction.AddMethodCallParams {
				p := must[transaction.AddMethodCallParams](t)(app.Params(user, "accountOf", 999_999))
				p.ForeignApps = []uint64{999_999}
				return p
			}())
			s.fails("accountOf nothing", "no such application", err)

			// One transaction of each kind. The user holds the asset, the application does not.
			params := must[types.SuggestedParams](t)(node.Algod.SuggestedParams().Do(ctx))
			who, signer := user.Address.String(), transaction.BasicAccountTransactionSigner{Account: user}
			send := func(call *transaction.AddMethodCallParams, txs ...types.Transaction) uint64 {
				t.Helper()
				var group transaction.AtomicTransactionComposer
				for _, tx := range txs {
					if err := group.AddTransaction(transaction.TransactionWithSigner{Txn: tx, Signer: signer}); err != nil {
						t.Fatal(err)
					}
				}
				if call != nil {
					if err := group.AddMethodCall(*call); err != nil {
						t.Fatal(err)
					}
				}
				r, err := group.Execute(node.Algod, ctx, 4)
				if err != nil {
					t.Fatal(err)
				}
				info, _, err := node.Algod.PendingTransactionInformation(r.TxIDs[0]).Do(ctx)
				if err != nil {
					t.Fatal(err)
				}
				return info.AssetIndex
			}
			config := func(note string) types.Transaction {
				return must[types.Transaction](t)(transaction.MakeAssetCreateTxn(who, []byte(note), params, 10, 0, false, who, who, who, who, "", "", "", ""))
			}
			asset := send(nil, config("first"))
			call := must[transaction.AddMethodCallParams](t)(app.Params(user, "kinds"))
			offline := must[types.Transaction](t)(transaction.MakePaymentTxn(who, who, 0, nil, "", params))
			offline.Type, offline.PaymentTxnFields = types.KeyRegistrationTx, types.PaymentTxnFields{}
			send(&call, must[types.Transaction](t)(transaction.MakePaymentTxn(who, who, 0, nil, "", params)),
				offline, config("second"),
				must[types.Transaction](t)(transaction.MakeAssetTransferTxn(who, who, 1, nil, params, "", asset)),
				must[types.Transaction](t)(transaction.MakeAssetFreezeTxn(who, nil, params, asset, who, false)))
			refer := func(p *transaction.AddMethodCallParams) {
				p.ForeignAssets, p.ForeignAccounts = []uint64{asset}, []string{self.String()}
			}
			gives(true, "holds", refer, user.Address, asset)
			gives(false, "holds", refer, self, asset)

			for _, each := range []struct {
				name   string
				action types.OnCompletion
			}{{"NoOp", types.NoOpOC}, {"OptIn", types.OptInOC}, {"CloseOut", types.CloseOutOC}, {"UpdateApplication", types.UpdateApplicationOC}, {"DeleteApplication", types.DeleteApplicationOC}} {
				gives([]byte(each.name), "action", func(p *transaction.AddMethodCallParams) {
					if p.OnComplete = each.action; each.action == types.UpdateApplicationOC {
						p.ApprovalProgram, p.ClearProgram = contract.Files["approval.bin"], contract.Files["clear.bin"]
					}
				})
				if each.action == types.NoOpOC {
					literals(t, app, user, given)
				}
			}
		})
	}
}

func literals(t *testing.T, app *tealtest.App, user crypto.Account, given types.Address) {
	t.Helper()
	r, err := app.Call(user, "literals")
	if err != nil {
		t.Fatal(err)
	}
	want := []any{}
	for _, text := range []string{"Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA", "A7NMWS3NT3IUDMLVO26ULGXGIIOUQ3ND2TXSER6EBGRZNOBOUIQXHIBGDE", given.String()} {
		who := must[types.Address](t)(types.DecodeAddress(text))
		want = append(want, who[:])
	}
	if flat(r) != flat(want) {
		t.Errorf("got %v, want %v", r, want)
	}
}

// TestAddressTexts asks the compiler and the SDK about random addresses with
// and without one wrong character.
func TestAddressTexts(t *testing.T) {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567"
	r := rand.New(rand.NewPCG(1, 2))
	for range 300 {
		var who types.Address
		for i := range who {
			who[i] = byte(r.Uint32())
		}
		text := []byte(who.String())
		if r.IntN(3) > 0 {
			text[r.IntN(len(text))] = letters[r.IntN(len(letters))]
		}
		sdk, sdkErr := types.DecodeAddress(string(text))
		src := "//tealgo:app\npackage p\n\n//tealgo:bare create NoOp\nfunc Create() { Log(AddressBytes(Address(\"" + string(text) + "\"))) }\n\n//tealgo:clear\nfunc Clear() bool { return true }\n"
		a, err := compiler.BuildWith("p.go", []byte(src), compiler.Options{AVM: 13})
		if (err == nil) != (sdkErr == nil) {
			t.Fatalf("%s: compiler %v, SDK %v", text, err, sdkErr)
		}
		if err == nil && !strings.Contains(string(a.Files["approval.bin"]), string(sdk[:])) {
			t.Errorf("%s: not in the program", text)
		}
	}
}
