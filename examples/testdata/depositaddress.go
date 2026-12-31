// Package depositaddress is the address where one customer pays with an asset,
// such as USDC. It is an account without a key: whatever arrives there can only
// go to the receiver. Anybody can send it on, and only the receiver can close.
//
// The first transaction of the group pays the fees of all. The ones of this
// account follow it: the opt-in, a transfer to the receiver, or a close.
//
//tealgo:lsig
package depositaddress

import (
	"tealgo/lsig"
	"tealgo/tx"
)

// The build sets these two, for example with -D USDC=31566704 for MainNet.
const (
	usdc     = Template[uint64]("USDC")
	receiver = Template[address]("RECEIVER")
)

// The number of the customer, which gives each one an address. It is filled in
// after the build with the package fill, so one build serves all customers.
var customer = Later[uint64]("CUSTOMER")

//tealgo:sign any
func Approve() bool {
	lsig.SponsoredNoRekey()
	lsig.CloseOnlyTo(receiver)
	lsig.AssetCloseOnlyTo(receiver)
	if txn.CloseRemainderTo != Zero() || txn.AssetCloseTo != Zero() {
		// Otherwise anybody could make deposits fail that are on their way. The
		// note says which address, so that one order does not close two.
		Assert(Group(0).Sender == receiver, "only the receiver closes")
		Assert(Group(0).Note == Itob(customer), "closes another address")
	}

	switch txn.TypeEnum {
	case tx.KindPayment:
		Assert(txn.Amount == 0, "Algos leave with the close only")
	case tx.KindAssetTransfer:
		Assert(txn.XferAsset == usdc, "wrong asset")
		Assert(txn.AssetSender == Zero(), "clawback")
		// A transfer to itself moves nothing. The first one is the opt-in.
		Assert(txn.AssetReceiver == receiver || txn.AssetReceiver == txn.Sender, "wrong receiver")
	default:
		Reject()
	}
	return true
}
