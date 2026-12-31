package tealtest_test

import (
	"os"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
)

// TestLocalnet uses the running network that TEALGO_LOCALNET names. One with
// the future rules runs programs of both versions, one with v43 refuses AVM 14.
func TestLocalnet(t *testing.T) {
	address := os.Getenv("TEALGO_LOCALNET")
	if address == "" {
		t.Skip("TEALGO_LOCALNET names no network")
	}
	version := 14
	if os.Getenv("TEALGO_LOCALNET_AVM") == "13" {
		version = 13
	}
	node := tealtest.StartAVM(t, version)
	if node.URL != address {
		t.Fatalf("the test runs at %s, not at %s", node.URL, address)
	}
	admin := node.Account(t, 10_000_000)
	for _, avm := range []int{13, 14} {
		oracle := tealtest.BuildWith(t, "../docs/examples/testdata/oracle.go", compiler.Options{AVM: avm})
		app, err := node.Create(oracle, admin, "create", 100)
		if avm > version {
			if err == nil || !strings.Contains(err.Error(), "program version 14 greater than protocol supported version 13") {
				t.Errorf("a network for AVM %d and a program for %d: %v", version, avm, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := app.Call(admin, "publish", 105); err != nil {
			t.Fatal(err)
		}
		if price := app.Global(t, "price"); price != uint64(105) {
			t.Error("price", price)
		}
		t.Logf("AVM %d: application %d created and called", avm, app.ID)
	}

	// The next test gets a faucet of its own and no step between blocks.
	if _, err := node.Algod.SetBlockTimeStampOffset(3600).Do(t.Context()); err != nil {
		t.Fatal(err)
	}
	var faucet string
	t.Run("next", func(t *testing.T) {
		next := tealtest.StartAVM(t, version)
		faucet = next.Faucet.Address.String()
		next.Account(t, 1_000_000)
		before := next.Now(t)
		next.Account(t, 1_000_000)
		if after := next.Now(t); after != before || faucet == node.Faucet.Address.String() {
			t.Errorf("time %d after %d, faucet %s", after, before, faucet)
		}
	})
	if info, err := node.Algod.AccountInformation(faucet).Do(t.Context()); err != nil || info.Amount != 0 {
		t.Errorf("the faucet of a test that ended has %d microAlgos: %v", info.Amount, err)
	}
}
