// Package subscription lets one receiver take the same amount once in each
// period. The payer signs the program once and hands it over. From then on
// anybody who has it can send the payments, until the last round.
//
// Between two payments the signature cannot be withdrawn, except with a rekey
// of the account. So choose an amount, a period and a last round that you accept
// as a whole.
//
//tealgo:lsig
package subscription

import "tealgo/lsig"

// The build sets the terms. NETWORK is the genesis hash as 0x and 64 hex digits.
// AMOUNT is in microAlgos, PERIOD and LAST count rounds.
const (
	network  = Template[bytes]("NETWORK")
	receiver = Template[address]("RECEIVER")
	amount   = Template[uint64]("AMOUNT")
	period   = Template[uint64]("PERIOD")
	last     = Template[uint64]("LAST")
)

const (
	window = 1_000  // rounds at the start of a period in which it is paid
	maxFee = 10_000 // microAlgos that a payment can cost on top
)

//tealgo:sign pay
func Approve() bool {
	lsig.NoRekey()
	lsig.NoClose()
	lsig.MaxFee(maxFee)
	// The payer has the same account on every network. Without this line a
	// signature that was a trial on TestNet would also pay on MainNet.
	Assert(global.GenesisHash == network, "another network")
	Assert(txn.Receiver == receiver, "wrong receiver")
	Assert(txn.Amount == amount, "wrong amount")

	// Both rounds are fixed, so each period has one possible window. The network
	// takes a lease once until the last valid round, so it takes one payment in it.
	Assert(txn.FirstValid%period == 0, "no start of a period")
	Assert(txn.LastValid == txn.FirstValid+window, "wrong window")
	Assert(txn.LastValid <= last, "the subscription has ended")
	// The terms are part of the lease, so that two subscriptions of one payer do
	// not stand in the way of each other. Two with the same terms, such as one
	// that goes on after the other, still pay once in a period.
	return txn.Lease == Hash(sha256, "subscription"+AddressBytes(receiver)+Itob(amount)+Itob(period))
}
