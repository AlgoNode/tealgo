package tealtest_test

import (
	"context"
	"fmt"
	"math/rand"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

// TestSmartASAClient puts the example of a Smart ASA into the example of a vault.
func TestSmartASAClient(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			testVault(t, version)
		})
	}
}

func testVault(t *testing.T, version int) {
	const limit = 1000
	node := tealtest.StartAVM(t, version)
	contract := tealtest.BuildWith(t, smartFile, compiler.Options{AVM: version})
	safe := tealtest.BuildWith(t, "../stdlib/testdata/smartvault.go", compiler.Options{AVM: version})
	creator := node.Account(t, 100_000_000)
	control := must[*tealtest.App](t)(node.Create(contract, creator, "create", limit))
	vault := must[*tealtest.App](t)(node.Create(safe, creator, ""))
	node.Pay(t, control.Address(), 10_000_000)
	node.Pay(t, vault.Address(), 10_000_000)
	s := smart{t: t, node: node, app: control}
	c := setup{1_000_000, 0, false, "U", "Name", "", nil, creator.Address, creator.Address, creator.Address, creator.Address}
	id, _, err := s.call(creator, nil, "asset_create", c.args()...)
	s.ok("create", err)
	s.asset = id.(uint64)

	open := func(on *tealtest.App, from crypto.Account, asset, app uint64) error {
		t.Helper()
		p := must[transaction.AddMethodCallParams](t)(on.Params(from, "open", asset, app))
		p.ForeignAssets, p.ForeignApps, p.SuggestedParams.Fee = []uint64{asset}, []uint64{app}, 2000
		_, err := on.Send(p)
		return err
	}
	s.fails("open by another", "only the creator", open(vault, node.Account(t, 1_000_000), s.asset, control.ID))
	const wrong, bypass = "the application does not control the asset", "another account can bypass the application"
	s.fails("another application", wrong, open(vault, creator, s.asset, vault.ID))
	s.fails("no application", wrong, open(vault, creator, s.asset, 999_999))

	// Assets of another application, each with one difference, and one that an
	// account created with the right addresses.
	issuer := must[*tealtest.App](t)(node.Create(tealtest.BuildWith(t, "testdata/issuer.go", compiler.Options{AVM: version}), creator, ""))
	node.Pay(t, issuer.Address(), 10_000_000)
	self, mine, none := issuer.Address(), creator.Address, types.Address{}
	for _, x := range []struct {
		what, want                string
		frozen                    bool
		manager, freeze, clawback types.Address
	}{
		{"not frozen", wrong, false, self, self, self},
		{"another clawback", wrong, true, self, self, mine},
		{"no clawback", wrong, true, self, self, none},
		{"another freeze", bypass, true, self, mine, self},
		{"another manager", bypass, true, mine, self, self},
		{"another creator", bypass, true, self, self, self},
		{"all addresses", "", true, self, self, self},
		{"no manager and freeze", "", true, none, none, self},
	} {
		var asset uint64
		if x.what == "another creator" {
			tx, err := transaction.MakeAssetCreateTxn(mine.String(), nil, s.suggested(), 10, 0, x.frozen, x.manager.String(), "", x.freeze.String(), x.clawback.String(), "X", "X", "", "")
			s.ok(x.what, s.send(creator, tx, err))
			for _, a := range must[models.Account](t)(node.Algod.AccountInformation(mine.String()).Do(context.Background())).CreatedAssets {
				asset = max(asset, a.Index)
			}
		} else {
			made, err := issuer.Do(creator, 2, "make", x.frozen, x.manager, x.freeze, x.clawback)
			s.ok(x.what, err)
			asset = made.(uint64)
		}
		if x.what == "no clawback" {
			// The missing address must not pass for that of a missing application.
			s.fails("no clawback and no application", wrong, open(vault, creator, asset, 999_999))
		}
		on := vault
		if x.want == "" {
			on = must[*tealtest.App](t)(node.Create(safe, creator, ""))
			node.Pay(t, on.Address(), 1_000_000)
			s.ok(x.what, open(on, creator, asset, issuer.ID))
			continue
		}
		s.fails(x.what, x.want, open(on, creator, asset, issuer.ID))
	}
	s.ok("open", open(vault, creator, s.asset, control.ID))
	s.fails("open again", "open already", open(vault, creator, s.asset, control.ID))

	// Holders move units in and out.
	var who [3]crypto.Account
	held, inside := map[types.Address]uint64{}, map[types.Address]uint64{}
	for i := range who {
		who[i] = node.Account(t, 100_000_000)
		s.optIn(who[i])
		x := who[i].Address
		_, _, err := s.call(creator, []types.Address{x}, "asset_transfer", s.asset, 5000, control.Address(), x)
		s.ok("issue", err)
		held[x] = 5000
	}
	deposit := func(from crypto.Account, amount uint64) (any, error) {
		t.Helper()
		var group transaction.AtomicTransactionComposer
		if amount > 0 {
			p := must[transaction.AddMethodCallParams](t)(control.Params(from, "asset_transfer", s.asset, amount, from.Address, vault.Address()))
			p.SuggestedParams.Fee = 2000
			p.BoxReferences = []types.AppBoxReference{box("frozen", from.Address), box("frozen", vault.Address())}
			s.ok("group", tealtest.Add(&group, p))
		}
		p := must[transaction.AddMethodCallParams](t)(vault.Params(from, "deposit"))
		p.BoxReferences = []types.AppBoxReference{box("s", from.Address)}
		p.ForeignAssets = []uint64{s.asset}
		s.ok("group", tealtest.Add(&group, p))
		r, err := group.Execute(node.Algod, context.Background(), 4)
		if err != nil {
			return nil, node.Explain(err)
		}
		return r.MethodResults[len(r.MethodResults)-1].ReturnValue, nil
	}
	withdraw := func(from crypto.Account, amount uint64) error {
		t.Helper()
		p := must[transaction.AddMethodCallParams](t)(vault.Params(from, "withdraw", amount))
		p.SuggestedParams.Fee = 3000
		p.ForeignAssets, p.ForeignApps = []uint64{s.asset}, []uint64{control.ID}
		p.BoxReferences = []types.AppBoxReference{box("s", from.Address)}
		for _, x := range []types.Address{from.Address, vault.Address()} {
			b := box("frozen", x)
			b.AppID = control.ID
			p.BoxReferences = append(p.BoxReferences, b)
		}
		_, err := vault.Send(p)
		return err
	}
	_, err = deposit(who[0], 0)
	s.fails("a deposit of nothing", "nothing arrived", err)
	r := rand.New(rand.NewSource(int64(version)))
	outcomes := map[string]int{}
	for step := range 80 {
		from := who[r.Intn(len(who))]
		x, amount := from.Address, 1+uint64(r.Intn(limit*5/4))
		want := ""
		if r.Intn(2) == 0 && amount <= held[x] {
			got, err := deposit(from, amount)
			if amount > limit {
				want = "above the limit of one transfer"
				s.fails("deposit", want, err)
			} else if err != nil || got != amount {
				t.Fatalf("step %d: deposit %v, want %d: %v", step, got, amount, err)
			} else {
				held[x], inside[x] = held[x]-amount, inside[x]+amount
			}
			outcomes["deposit "+want]++
		} else {
			if r.Intn(4) == 0 && inside[x] > 0 {
				amount = inside[x]
			}
			err := withdraw(from, amount)
			switch {
			case amount > inside[x]:
				want = "more than deposited"
			case amount > limit:
				want = "above the limit of one transfer"
			}
			if want != "" {
				s.fails("withdraw", want, err)
			} else if err != nil {
				t.Fatalf("step %d: withdraw %d of %d: %v", step, amount, inside[x], err)
			} else {
				held[x], inside[x] = held[x]+amount, inside[x]-amount
			}
			outcomes["withdraw "+want]++
		}
	}
	sum := uint64(0)
	for _, x := range who {
		if got := s.held(x.Address); got != held[x.Address] {
			t.Errorf("%s holds %d, want %d", x.Address, got, held[x.Address])
		}
		sum += inside[x.Address]
	}
	if got := s.held(vault.Address()); got != sum || vault.Global(t, "counted") != sum {
		t.Errorf("the vault holds %d and counts %v, want %d", got, vault.Global(t, "counted"), sum)
	}
	for _, want := range []string{"deposit ", "deposit above the limit of one transfer", "withdraw ", "withdraw more than deposited"} {
		if outcomes[want] == 0 {
			t.Errorf("%q never happened: %v", want, outcomes)
		}
	}

	// The issuer can stop the vault. No share is lost.
	_, err = deposit(who[0], 10)
	s.ok("deposit", err)
	_, _, err = s.call(creator, []types.Address{vault.Address()}, "account_freeze", s.asset, vault.Address(), true)
	s.ok("freeze", err)
	s.fails("withdraw from a frozen vault", "the asset or an account is frozen", withdraw(who[0], 1))
	_, _, err = s.call(creator, []types.Address{vault.Address()}, "account_freeze", s.asset, vault.Address(), false)
	s.ok("unfreeze", err)
	s.ok("withdraw", withdraw(who[0], 1))
}
