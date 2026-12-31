package savings

import (
	"errors"
	"math"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
)

func TestSavings(t *testing.T) {
	node := tealtest.StartAVM(t, 13) // consensus v43 on the pinned node
	contract := tealtest.BuildWith(t, "testdata/savings.go", compiler.Options{AVM: 13, Vet: true})
	for _, f := range contract.Vet { // what tealgo vet says, also the hints
		t.Error(f)
	}
	owner, ann := node.Account(t, 10_000_000), node.Account(t, 10_000_000)
	app, err := node.Create(contract, owner, "create")
	if err != nil {
		t.Fatal(err)
	}

	// Do names the boxes. Its number is that of minimum fees: one for the call
	// and one for each inner transaction.
	pay := func(amount uint64) any { return node.Payment(t, ann, app.Address(), amount) }
	if held, err := app.Do(ann, 1, "deposit", pay(1_118_900)); err != nil || held != uint64(1_000_000) {
		t.Fatal(held, err)
	}
	if held, err := app.Do(ann, 2, "withdraw", 400_000); err != nil || held != uint64(600_000) {
		t.Fatal(held, err)
	}

	refused := func(want string, err error) {
		t.Helper()
		var f *tealtest.Failure
		if !errors.As(err, &f) || f.Message != want {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	_, err = app.Do(ann, 2, "withdraw", 600_001)
	refused("amount", err)
	_, err = app.Do(ann, 1, "deposit", node.Payment(t, ann, owner.Address, 5))
	refused("payment to another account", err)
	_, err = app.Do(ann, 1, "pause", 0)
	refused("only the owner", err)

	open := node.Now(t) + 60
	if _, err = app.Do(owner, 1, "pause", open); err != nil {
		t.Fatal(err)
	}
	_, err = app.Do(ann, 1, "deposit", pay(5))
	refused("deposits are paused", err)
	node.Until(t, open)
	if held, err := app.Do(ann, 1, "deposit", pay(5)); err != nil || held != uint64(600_005) {
		t.Fatal(held, err)
	}

	before := node.Balance(t, ann.Address)
	if held, err := app.Do(ann, 2, "withdraw", 600_005); err != nil || held != uint64(0) {
		t.Fatal(held, err)
	}
	if got := node.Balance(t, ann.Address) - before; got != 618_905-2_000 {
		t.Error("paid out", got)
	}
	if held, err := app.Do(ann, 1, "balance", ann.Address); err != nil || held != uint64(0) {
		t.Error(held, err)
	}
}

// TestEverybodyLeaves has an application account that nobody paid for. Everybody
// can take out all that is theirs, in any order.
func TestEverybodyLeaves(t *testing.T) {
	node := tealtest.StartAVM(t, 13)
	contract := tealtest.BuildWith(t, "testdata/savings.go", compiler.Options{AVM: 13})
	for _, before := range []uint64{0, 100_000, 250_000} { // of Algos in the application account
		savers := list(node.Account(t, 10_000_000), node.Account(t, 10_000_000), node.Account(t, 10_000_000))
		app, err := node.Create(contract, savers[0], "create")
		if err != nil {
			t.Fatal(err)
		}
		if before > 0 {
			node.Pay(t, app.Address(), before)
		}
		missing := 100_000 - min(before, 100_000)
		_, err = app.Do(savers[0], 1, "deposit", node.Payment(t, savers[0], app.Address(), 18_900+missing))
		var f *tealtest.Failure
		if before > 0 && (!errors.As(err, &f) || f.Message != "too little for a new account") || err == nil {
			t.Error("a deposit that leaves nothing:", err)
		}
		for i, who := range savers {
			want, paid := uint64(1), uint64(18_901)
			if i == 0 {
				paid += missing
			}
			if held, err := app.Do(who, 1, "deposit", node.Payment(t, who, app.Address(), paid)); err != nil || held != want {
				t.Fatal(before, i, held, err)
			}
		}
		for i, who := range savers {
			if held, err := app.Do(who, 2, "withdraw", 1); err != nil || held != uint64(0) {
				t.Fatal(before, i, held, err)
			}
		}
		if left := node.Balance(t, app.Address()); left != max(before, 100_000) {
			t.Errorf("%d are left in the account after %d", left, before)
		}
	}
}

func list[T any](all ...T) []T { return all }

// TestFullBox starts from a state that calls would hardly reach.
func TestFullBox(t *testing.T) {
	node := tealtest.StartAVM(t, 13)
	contract := tealtest.BuildWith(t, "testdata/savings.go", compiler.Options{AVM: 13})
	owner, ann := node.Account(t, 10_000_000), node.Account(t, 10_000_000)
	app, err := node.Prepare(contract, owner, tealtest.State{Values: tealtest.Values{
		"owner":  owner.Address,
		"paused": 0,
		"balances": tealtest.Entries{
			{ann.Address, uint64(math.MaxUint64 - 5)},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if held, err := app.Do(ann, 1, "deposit", node.Payment(t, ann, app.Address(), 5)); err != nil || held != uint64(math.MaxUint64) {
		t.Fatal(held, err)
	}
	_, err = app.Do(ann, 1, "deposit", node.Payment(t, ann, app.Address(), 1))
	var f *tealtest.Failure
	if !errors.As(err, &f) || f.Source != "held += amount" {
		t.Error("want a failure at held += amount, got", err)
	}
}
