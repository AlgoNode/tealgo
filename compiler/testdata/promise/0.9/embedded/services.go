// Package services stands in for the shared applications that the package arcs
// calls: a burner, a supply counter, a router with inboxes and a beacon. Its
// random values are no secret.
//
//tealgo:app extra=1
package services

type Info struct {
	Calls    uint64
	Deposit  uint64
	Router   bool
	Receiver bool
	Claim    uint64
	AtMost   uint64
}

//tealgo:bare create NoOp
func Create() {}

func holds(who address, id uint64) bool {
	_, found := Holding(who, id, AssetBalance)
	return found
}

func join(id uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})
}

//tealgo:method
func Arc54_optIntoASA(asa asset) { join(AssetID(asa)) }

//tealgo:readonly
func Arc62_get_circulating_supply(asset_id uint64) uint64 { return asset_id % 1 + 77 }

//tealgo:readonly
func Arc59_getSendAssetInfo(receiver address, token uint64) Info {
	info := Info{Calls: 2, Router: holds(app.Address, token), Receiver: holds(receiver, token)}
	if !info.Receiver {
		info.Deposit = 1234
	}
	return info
}

//tealgo:method
func Arc59_optRouterIn(asa uint64) { join(asa) }

//tealgo:method
func Arc59_sendAsset(transfer axfer, receiver address, additionalReceiverFunds uint64) address {
	Assert(transfer.AssetReceiver == app.Address, "receiver")
	Log(Itob(transfer.AssetAmount) + Itob(additionalReceiverFunds))
	if holds(receiver, transfer.XferAsset) {
		return receiver
	}
	return app.Address
}

func value(round uint64, data bytes) bytes {
	if round > global.Round {
		return ""
	}
	return Hash(sha512_256, Itob(round)+data)
}

//tealgo:method
func Get(round uint64, user_data bytes) bytes { return value(round, user_data) }

//tealgo:method
func Must_get(round uint64, user_data bytes) bytes {
	found := value(round, user_data)
	Assert(len(found) != 0, "no value yet")
	return found
}

//tealgo:clear
func Clear() bool { return true }
