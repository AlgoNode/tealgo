// Package send makes one plain inner transaction from the account of the
// application. It never closes, rekeys or claws back. With fee 0 the group has
// to pay. Callers must authorize the operation. Nothing is checked: the amount
// comes before the fee, and the zero address is a receiver like any other.
//
//tealgo:package
package send

func Payment(to address, amount, fee uint64) {
	itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: fee})
}

func Asset(id uint64, to address, amount, fee uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: to, Amount: amount, Fee: fee})
}
