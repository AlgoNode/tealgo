package fill_test

import (
	"fmt"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/fill"
)

// The steps of docs/TealGo.md. A service reads the two files from its disk.
func ExampleOpen() {
	a, err := compiler.BuildWith("deposit.go", []byte(`//tealgo:lsig
package deposit

import "tealgo/lsig"

const treasury = Template[address]("TREASURY")

var customer = Later[uint64]("CUSTOMER")

//tealgo:sign pay
func Approve() bool {
	lsig.NoRekey()
	lsig.NoClose()
	Assert(txn.Fee == 0, "paid by another")
	return txn.Receiver == treasury && txn.Note == Itob(customer)
}
`), compiler.Options{AVM: 13, Templates: map[string]string{"TREASURY": payee}})
	if err != nil {
		panic(err)
	}
	manifest, unfilled := a.Files["manifest.json"], a.Files["program.unfilled"]

	p, err := fill.Open(manifest, unfilled)
	if err != nil {
		panic(err)
	}
	one, err := p.Fill(map[string]string{"CUSTOMER": "4711"})
	if err != nil {
		panic(err)
	}
	values, err := p.Values(one.Program)
	if err != nil {
		panic(err)
	}
	fmt.Println(len(one.Address), len(one.Program), one.Program[0], values)
	// Output: 58 84 13 map[CUSTOMER:4711]
}
