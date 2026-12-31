package tealtest_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// TestWithAccess sends calls with the access list that WithAccess makes, among
// them some that the separate lists cannot hold.
func TestWithAccess(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			node := tealtest.StartAVM(t, version)
			contract := tealtest.BuildWith(t, "testdata/refs.go", compiler.Options{AVM: version})
			user, holder := node.Account(t, 100_000_000), node.Account(t, 100_000_000)
			app := must[*tealtest.App](t)(node.Create(contract, user, ""))
			other := must[*tealtest.App](t)(node.Create(contract, user, ""))
			node.Pay(t, app.Address(), 100_000_000)
			node.Pay(t, other.Address(), 1_000_000)
			s := smart{t: t, node: node, app: app}

			params := func(method string, args ...any) transaction.AddMethodCallParams {
				t.Helper()
				return must[transaction.AddMethodCallParams](t)(app.Params(user, method, args...))
			}
			// send makes the list, sends the call and returns the list as well.
			send := func(p transaction.AddMethodCallParams) (any, []types.ResourceRef) {
				t.Helper()
				p, err := app.WithAccess(p)
				if err != nil {
					t.Fatal(err)
				}
				r, err := app.Send(p)
				if err != nil {
					t.Fatal(err)
				}
				tx := r.TransactionInfo.Transaction.Txn
				if len(tx.Accounts)+len(tx.ForeignApps)+len(tx.ForeignAssets)+len(tx.BoxReferences) > 0 || len(tx.Access) == 0 {
					t.Errorf("%s: no access list in %+v", p.Method.Name, tx)
				}
				return r.ReturnValue, tx.Access
			}

			if got, list := send(params("nothing")); got != uint64(3) || len(list) != 1 {
				t.Errorf("nothing: %v with %d references", got, len(list))
			}

			// The separate lists hold eight references.
			var many []types.Address
			for i := range 17 {
				who := crypto.GenerateAccount().Address
				node.Pay(t, who, uint64(100_000+i))
				many = append(many, who)
			}
			if got, list := send(params("total", many[:16])); got != uint64(16*100_000+120) || len(list) != 16 {
				t.Errorf("total: %v with %d references", got, len(list))
			}
			p := params("total", many[:9])
			for _, who := range many[:9] {
				p.ForeignAccounts = append(p.ForeignAccounts, who.String())
			}
			if _, err := app.Send(p); err == nil || !strings.Contains(err.Error(), "max number of") {
				t.Error("nine accounts in the separate list:", err)
			}
			_, err := app.WithAccess(params("total", many))
			if err == nil || err.Error() != "the call needs 17 references, but an access list holds 16" {
				t.Error("17 accounts:", err)
			}

			// Every kind of reference. The holder opts in to the other application.
			join := must[transaction.AddMethodCallParams](t)(other.Params(holder, ""))
			join.OnComplete = types.OptInOC
			must[transaction.ABIMethodResult](t)(other.Send(join))
			join = must[transaction.AddMethodCallParams](t)(app.Params(holder, ""))
			join.OnComplete = types.OptInOC
			must[transaction.ABIMethodResult](t)(app.Send(join))
			tx, err := transaction.MakeAssetCreateTxn(user.Address.String(), nil, s.suggested(), 10, 0, false, "", "", "", "", "X", "X", "", "")
			s.ok("asset", s.send(user, tx, err))
			info := must[models.Account](t)(node.Algod.AccountInformation(user.Address.String()).Do(context.Background()))
			coin := info.CreatedAssets[0].Index
			p = params("mixed", other.ID, coin, holder.Address)
			p.SuggestedParams.Fee = 2000
			got, list := send(p)
			// 7 of the other application, 5 and 5 of the holder, 10 of the caller and 1.
			if got != uint64(28) {
				t.Errorf("mixed: got %v", got)
			}
			kinds := map[string]int{}
			for _, r := range list {
				switch {
				case !r.Address.IsZero():
					kinds["account"]++
				case r.Asset != 0:
					kinds["asset"]++
				case r.App != 0:
					kinds["application"]++
				case r.Holding != types.HoldingRef{}:
					kinds["holding"]++
				case r.Locals != types.LocalsRef{}:
					kinds["locals"]++
				case len(r.Box.Name) > 0:
					kinds["box"]++
				default:
					kinds["empty"]++
				}
			}
			// The accounts are the holder and the account of the other application.
			if want := "map[account:2 application:1 asset:1 box:2 holding:2 locals:2]"; fmt.Sprint(kinds) != want {
				t.Errorf("mixed: %v, want %s", kinds, want)
			}

			// Bytes of boxes: one named reference and empty ones for the rest.
			if _, list := send(params("fill", 5000)); len(list) != 3 {
				t.Errorf("fill: %d references", len(list))
			}
			if got, list := send(params("size")); got != uint64(5000) || len(list) != 3 {
				t.Errorf("size: %v with %d references", got, len(list))
			}

			// Bare calls, and a payment before the call.
			if _, list := send(params("")); len(list) != 1 || string(list[0].Box.Name) != "n"+string(user.Address[:]) {
				t.Errorf("touch: %+v", list)
			}
			pay, err := transaction.MakePaymentTxn(user.Address.String(), app.Address().String(), 9, nil, "", s.suggested())
			if err != nil {
				t.Fatal(err)
			}
			signed := transaction.TransactionWithSigner{Txn: pay, Signer: transaction.BasicAccountTransactionSigner{Account: user}}
			if got, list := send(params("paid", signed, many[16])); got != uint64(10) || len(list) != 1 {
				t.Errorf("paid: %v with %d references", got, len(list))
			}

			// The called method has a parameter of type account.
			p = params("forward", other.ID, many[16])
			p.SuggestedParams.Fee = 2000
			if got, list := send(p); got != uint64(100_016) || len(list) != 2 {
				t.Errorf("forward: %v with %d references", got, len(list))
			}

			// References that are there already stay and are not repeated.
			p = params("total", many[:3])
			p.ForeignAccounts = []string{many[1].String(), many[9].String()}
			if _, list := send(p); len(list) != 4 {
				t.Errorf("total with two given accounts: %d references", len(list))
			}

			// A refusal is explained, and old parameters do not go with a list.
			_, err = app.WithAccess(params("refuse", many[0]))
			var failure *tealtest.Failure
			if !errors.As(err, &failure) || failure.Message != "always" || failure.App != app.ID {
				t.Errorf("refuse: %v", err)
			}
			_, err = app.WithAccess(params("old", many[0]))
			if err == nil || !strings.Contains(err.Error(), "reference arguments") {
				t.Error("old:", err)
			}
			// The program itself fails as well, since the list of accounts is empty.
			old := slices.IndexFunc(contract.Methods, func(m abi.Method) bool { return m.Name == "old" })
			raw := params("")
			raw.OnComplete, raw.UseAccess, raw.ForeignAccounts = types.NoOpOC, true, []string{many[0].String()}
			raw.MethodArgs = []any{contract.Methods[old].GetSelector(), []byte{1}}
			if _, err := app.Send(raw); !errors.As(err, &failure) || !strings.Contains(err.Error(), "invalid Accounts index 1") {
				t.Errorf("old without the SDK: %v", err)
			}
			raw.MethodArgs[1] = []byte{0}
			must[transaction.ABIMethodResult](t)(app.Send(raw)) // the sender needs no list

			// And the creation of an application.
			fresh := &tealtest.App{Contract: contract, Node: node}
			p = must[transaction.AddMethodCallParams](t)(fresh.Params(user, ""))
			if p, err = fresh.WithAccess(p); err != nil {
				t.Fatal(err)
			}
			if _, err := fresh.Send(p); err != nil || fresh.ID == 0 || fresh.Global(t, "seen") != uint64(7) {
				t.Errorf("creation: application %d, %v", fresh.ID, err)
			}
		})
	}
}
