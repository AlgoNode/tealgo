// Package marketplace checks both signed legs of a one-unit asset sale.
//
//tealgo:app
package marketplace

var item = Global[uint64]("item")
var price = Global[uint64]("price")
var sold = Global[uint64]("sold")

//tealgo:create
func Create(id, amount uint64) {
	Assert(id != 0 && amount > 0, "bad listing")
	item = id
	price = amount
	sold = 0
}

//tealgo:method
func Buy(p pay, delivery axfer) uint64 {
	Assert(sold == 0 && txn.Sender != app.Creator, "unavailable")
	supply, exists := AssetParam(item, AssetTotal)
	Assert(exists && supply == 1, "not unique")
	Assert(p.Sender == txn.Sender && p.Receiver == app.Creator && p.Amount == price, "wrong payment")
	Assert(delivery.Sender == app.Creator && delivery.AssetReceiver == p.Sender, "wrong delivery")
	Assert(delivery.XferAsset == item && delivery.AssetAmount == 1, "wrong item")
	Assert(p.CloseRemainderTo == Zero() && p.RekeyTo == Zero(), "unsafe payment")
	Assert(delivery.AssetSender == Zero() && delivery.AssetCloseTo == Zero() && delivery.RekeyTo == Zero(), "unsafe transfer")
	sold = 1
	return item
}

//tealgo:clear
func Clear() bool { return true }
