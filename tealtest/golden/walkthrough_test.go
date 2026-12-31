package golden_test

import (
	"context"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/AlgoNode/tealgo/tealtest/golden"
)

// TestFirstCall is the complete counter walkthrough. All accounts are disposable.
func TestFirstCall(t *testing.T) {
	node := tealtest.Start(t)
	alice := node.Account(t, 10_000_000)
	counter := tealtest.Build(t, "../../examples/golden/testdata/beginner/counter.go", nil)
	app, err := node.Create(counter, alice, "create", uint64(41))
	if err != nil {
		t.Fatal(err)
	}

	client := golden.Client{App: app, From: alice}
	call := client.Increment(41)
	preview, err := call.Simulate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := app.Global(t, "count"); got != uint64(41) {
		t.Fatalf("simulation changed count to %v", got)
	}

	receipt, err := call.Send()
	if err != nil {
		t.Fatal(err)
	}
	if receipt.ReturnValue != uint64(42) || app.Global(t, "count") != uint64(42) {
		t.Fatal("increment failed")
	}
	t.Logf("count %d, round %d, %d of %d units", receipt.ReturnValue, receipt.TransactionInfo.ConfirmedRound, preview.AppBudgetConsumed, preview.AppBudgetAdded)
}
