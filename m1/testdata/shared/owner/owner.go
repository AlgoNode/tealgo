// Package owner puts one account in control of a contract.
//
//tealgo:package
package owner

// Current is the account in control.
var Current = Global[address]("owner")

// Start puts the sender in control. Call it on creation.
func Start() { Current = txn.Sender }

// Only refuses everybody else.
func Only() { Assert(txn.Sender == Current, "only the owner") }

// Hand passes control on.
func Hand(to address) {
	Only()
	Assert(to != Zero(), "no new owner")
	moved(Current, to)
	Current = to
}
