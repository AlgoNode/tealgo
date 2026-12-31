// Package till holds Algos: cashiers pay out while it is open, and only the
// owner can close it. It has the package access.
//
//tealgo:app global=1,2 extra=1
package till

import "tealgo/access"

const cashier access.Role = 1

//tealgo:bare create NoOp
func Create() { access.Start(txn.Sender) }

//tealgo:method
func Again(who address) { access.Start(who) }

//tealgo:method
func PayOut(to address, amount uint64) {
	access.Running()
	access.Only(cashier)
	itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: 0})
}

//tealgo:method call DeleteApplication
func CloseTill() {
	access.OnlyOwner()
	itxn.Submit(itxn.Payment{Receiver: access.Owner(), Amount: 0, CloseRemainderTo: access.Owner(), Fee: 0})
}

//tealgo:method
func Offer(to address) { access.Offer(to) }

//tealgo:method
func Accept() { access.Accept() }

//tealgo:method
func Grant(who address) { access.Grant(cashier, who) }

//tealgo:method
func Rank(role uint64, who address) bool {
	access.Grant(access.Role(role), who)
	had := access.Has(access.Role(role), who)
	access.Revoke(access.Role(role), who)
	return had
}

//tealgo:method
func Revoke(who address) { access.Revoke(cashier, who) }

//tealgo:method
func GiveUp() { access.GiveUp(cashier) }

// Trust lets an account pause the till. The number of that role is not here.
//
//tealgo:method
func Trust(who address, on bool) bool {
	if on {
		access.Grant(access.Pauser, who)
	} else {
		access.Revoke(access.Pauser, who)
	}
	return access.Has(access.Pauser, who)
}

//tealgo:method
func Pause(on bool) { access.SetPaused(on) }

//tealgo:readonly
func State(who address) (address, address, bool, bool) {
	return access.Owner(), access.Next(), access.Paused(), access.Has(cashier, who)
}

//tealgo:clear
func Clear() bool { return true }
