// Package lsig checks the transaction that a signature program signs. A
// function fails or returns nothing. None of them looks at the kind of the
// transaction, the amount, the receiver, a clawback or a second use.
//
//tealgo:package
package lsig

var (
	ErrRekey      = errors.New("rekeys the account")
	ErrFee        = errors.New("fee too high")
	ErrClose      = errors.New("closes the account")
	ErrAssetClose = errors.New("closes the asset holding")
	ErrFirst      = errors.New("first in the group")
)

// NoRekey keeps the key of the account. It allows every fee and every close.
func NoRekey() { Assert(txn.RekeyTo == Zero(), ErrRekey) }

// MaxFee limits the fee of one transaction. Many of them can still pay it.
func MaxFee(most uint64) { Assert(txn.Fee <= most, ErrFee) }

// NoClose keeps the Algos that a payment does not send. It allows the close of
// an asset holding: a program for any kind needs NoAssetClose as well.
func NoClose() { Assert(txn.CloseRemainderTo == Zero(), ErrClose) }

// NoAssetClose keeps the units that a transfer does not send. It allows the
// close of the account: a program for any kind needs NoClose as well.
func NoAssetClose() { Assert(txn.AssetCloseTo == Zero(), ErrAssetClose) }

// CloseOnlyTo allows no close, or that all Algos go to one account. It does not
// ask who sends the group, or whether it is time. The amount of the payment can
// still go elsewhere.
func CloseOnlyTo(to address) {
	Assert(txn.CloseRemainderTo == Zero() || txn.CloseRemainderTo == to, ErrClose)
}

// AssetCloseOnlyTo is the same for all units of an asset, whatever asset it is.
func AssetCloseOnlyTo(to address) {
	Assert(txn.AssetCloseTo == Zero() || txn.AssetCloseTo == to, ErrAssetClose)
}

// SponsoredNoRekey is for an account that pays no fee: another member of the
// group pays it, and place 0 stays free for that one. Not checked: close, asset
// close, amount, receiver, and who the first member is. Two members of a group
// can still rely on the same other member.
func SponsoredNoRekey() {
	NoRekey()
	Assert(txn.Fee == 0, ErrFee)
	Assert(txn.GroupIndex > 0, ErrFirst)
}
