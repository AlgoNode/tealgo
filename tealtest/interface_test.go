package tealtest_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
)

const shopSource = `//tealgo:app
package shop

type Quote struct {
	price uint64
	open  bool
	name  string
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:method call NoOp name=quote readonly
func DoQuote(item uint64) Quote { return Quote{price: item * 100, open: item < 5, name: AsString("thing")} }

//tealgo:method
func Buy(payment pay, item uint64, buyer address) (uint64, address) {
	Assert(payment.Receiver == app.Address && payment.Amount == item*100, "payment")
	return item + 1, buyer
}

//tealgo:clear
func Clear() bool { return true }
`

const buyerSource = `//tealgo:app
package buyer

import "example.com/buyer/shop"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func BuyFor(id uint64, item uint64) (uint64, address, string) {
	q := shop.Shop{ApplicationID: id, Fee: 0}.Quote(item)
	Assert(q.open, "closed")
	escrow, _ := AppParam(id, AppAddress)
	n, who := shop.Shop{ApplicationID: id, Fee: 0}.Buy(itxn.Payment{Receiver: escrow, Amount: q.price, Fee: 0}, item, txn.Sender)
	return n, who, q.name
}

//tealgo:clear
func Clear() bool { return true }
`

// TestInterface calls an application through declarations that come from its
// ARC-56 file.
func TestInterface(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	target := tealtest.Build(t, write("target.go", shopSource), nil)
	r := must[*compiler.Remote](t)(compiler.Interface(target.Files["contract.arc56.json"], compiler.InterfaceOptions{}))
	write("go.mod", "module example.com/buyer\n\ngo 1.24\n")
	write("shop/shop.go", string(r.Source))
	caller := tealtest.Build(t, write("buyer.go", buyerSource), nil)

	node := tealtest.Start(t)
	user := node.Account(t, 100_000_000)
	shop := must[*tealtest.App](t)(node.Create(target, user, ""))
	buyer := must[*tealtest.App](t)(node.Create(caller, user, ""))
	node.Pay(t, shop.Address(), 1_000_000)
	node.Pay(t, buyer.Address(), 1_000_000)
	params := must[transaction.AddMethodCallParams](t)(buyer.Params(user, "buyFor", shop.ID, 3))
	params.ForeignApps, params.SuggestedParams.Fee = []uint64{shop.ID}, 4000
	got := must[transaction.ABIMethodResult](t)(buyer.Send(params))
	want := []any{uint64(4), user.Address[:], "thing"}
	if fmt.Sprint(got.ReturnValue) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got.ReturnValue, want)
	}
}
