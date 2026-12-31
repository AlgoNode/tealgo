// Package router decides about every call by itself, with failures and an order
// of checks that generated routes do not have.
//
//tealgo:app global=1,0
package router

var total = Global[uint64]("t")

//tealgo:router
//tealgo:wire create NoOp,OptIn,DeleteApplication bare
//tealgo:wire call NoOp,OptIn,CloseOut add(uint64)uint64
//tealgo:wire call UpdateApplication,DeleteApplication bare
func Route() bool {
	if txn.ApplicationID == 0 {
		total = txn.OnCompletion
		return txn.NumAppArgs == 0
	}
	if txn.NumAppArgs == 0 {
		return txn.OnCompletion >= 4 && txn.Sender == app.Creator
	}
	switch txn.ApplicationArgs[0] {
	case Selector("add(uint64)uint64"):
		Assert(txn.OnCompletion <= 2 && txn.NumAppArgs == 2, "route")
		total += Btoi(txn.ApplicationArgs[1]) // a short number too
		Log(FromHex("151f7c75") + Itob(total))
	case "hello":
		Log("world")
	default:
		return false
	}
	return true
}

//tealgo:clear version-only
func Clear() {}
