// Package arbitrage guards a signed purchase and resale in one atomic group.
//
//tealgo:app
package arbitrage

//tealgo:create
func Create() {}

//tealgo:method
func Trade(cost pay, buy axfer, sell axfer, proceeds pay, floor uint64) uint64 {
	trader := txn.Sender
	Assert(global.GroupSize == 5 && txn.GroupIndex == 4, "wrong group")
	Assert(cost.Sender == trader && cost.Receiver == buy.Sender && buy.AssetReceiver == trader, "purchase parties")
	Assert(sell.Sender == trader && sell.AssetReceiver == proceeds.Sender && proceeds.Receiver == trader, "resale parties")
	Assert(buy.Sender != trader && proceeds.Sender != trader && proceeds.Sender != buy.Sender, "distinct venues")
	Assert(buy.XferAsset == sell.XferAsset && buy.AssetAmount > 0 && buy.AssetAmount == sell.AssetAmount, "inventory mismatch")
	Assert(cost.CloseRemainderTo == Zero() && proceeds.CloseRemainderTo == Zero() && cost.RekeyTo == Zero() && proceeds.RekeyTo == Zero(), "unsafe payment")
	Assert(buy.AssetSender == Zero() && buy.AssetCloseTo == Zero() && buy.RekeyTo == Zero(), "unsafe purchase")
	Assert(sell.AssetSender == Zero() && sell.AssetCloseTo == Zero() && sell.RekeyTo == Zero() && txn.RekeyTo == Zero(), "unsafe resale")
	spent := cost.Amount + cost.Fee + sell.Fee + txn.Fee
	Assert(floor > 0 && proceeds.Amount >= spent+floor, "insufficient profit")
	return proceeds.Amount - spent
}

//tealgo:clear
func Clear() bool { return true }
