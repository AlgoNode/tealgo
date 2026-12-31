package tealtest_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/AlgoNode/tealgo/tealtest"
)

// TestOracle is the worked example of docs/CLIENTS.md.
func TestOracle(t *testing.T) {
	node := tealtest.Start(t)
	oracle := tealtest.Build(t, "../docs/examples/testdata/oracle.go", nil)
	admin, other := node.Account(t, 10_000_000), node.Account(t, 10_000_000)

	app, err := node.Create(oracle, admin, "create", 100)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.Call(admin, "publish", 105); err != nil {
		t.Fatal(err)
	}
	if price := app.Global(t, "price"); price != uint64(105) {
		t.Fatal("price", price)
	}
	got, err := app.Call(other, "quote", 10)
	if want := []any{uint64(105), app.Global(t, "round")}; err != nil || !reflect.DeepEqual(got, want) {
		t.Fatal(got, want, err)
	}

	_, err = app.Call(other, "publish", 106)
	var refused *tealtest.Failure
	if !errors.As(err, &refused) || refused.Message != "admin required" || refused.Line != 18 {
		t.Fatal(err)
	}
}
