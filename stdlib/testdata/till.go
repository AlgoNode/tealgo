// A till that holds Algos: cashiers pay out while it is open, and only the owner
// can close it for good. It shows the package access.
//
//tealgo:app global=1,2
package till

import "tealgo/access"

const cashier access.Role = 1

//tealgo:bare create NoOp
func Create() { access.Start(txn.Sender) }

//tealgo:method
func Pay_out(to address, amount uint64) {
	access.Running()
	access.Only(cashier)
	itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: 0})
}

//tealgo:method call DeleteApplication
func Close_till() {
	access.OnlyOwner()
	itxn.Submit(itxn.Payment{Receiver: access.Owner(), Amount: 0, CloseRemainderTo: access.Owner(), Fee: 0})
}

//tealgo:method
func Offer(to address) { access.Offer(to) }

//tealgo:method
func Accept() { access.Accept() }

//tealgo:method
func Grant(role uint64, who address) { access.Grant(access.Role(role), who) }

//tealgo:method
func Revoke(role uint64, who address) { access.Revoke(access.Role(role), who) }

//tealgo:method
func Give_up(role uint64) { access.GiveUp(access.Role(role)) }

//tealgo:method
func Pause(on bool) { access.SetPaused(on) }

//tealgo:readonly
func State() (address, address, bool) { return access.Owner(), access.Next(), access.Paused() }

//tealgo:readonly
func Has(role uint64, who address) bool { return access.Has(access.Role(role), who) }

//tealgo:clear
func Clear() bool { return true }
