// Package guard compares members of the group with what a contract expects. Give
// it a parameter of the method, such as payment pay, or tie the member to the
// own call, as in Group(txn.GroupIndex - 1). A signature program gives txn. The
// fee and the note of the member are not checked.
//
//tealgo:package
package guard

import "tealgo/tx"

var (
	ErrKind     = errors.New("wrong kind of transaction")
	ErrSender   = errors.New("wrong sender")
	ErrReceiver = errors.New("wrong receiver")
	ErrAsset    = errors.New("wrong asset")
	ErrAmount   = errors.New("wrong amount")
	ErrClose    = errors.New("closes the account or holding")
	ErrClawback = errors.New("is a clawback")
	ErrRekey    = errors.New("rekeys the sender")
)

// NoRekey accepts any kind of transaction.
func NoRekey(member txn) { Assert(member.RekeyTo == Zero(), ErrRekey) }

func Payment(member txn, from, to address, amount uint64) {
	Assert(member.TypeEnum == tx.KindPayment, ErrKind)
	Assert(member.Sender == from, ErrSender)
	Assert(member.Receiver == to, ErrReceiver)
	Assert(member.Amount == amount, ErrAmount)
	Assert(member.CloseRemainderTo == Zero(), ErrClose)
	NoRekey(member)
}

func AssetTransfer(member txn, from, to address, id, amount uint64) {
	Assert(member.TypeEnum == tx.KindAssetTransfer, ErrKind)
	Assert(member.AssetSender == Zero(), ErrClawback)
	Assert(member.Sender == from, ErrSender)
	Assert(member.AssetReceiver == to, ErrReceiver)
	Assert(member.XferAsset == id, ErrAsset)
	Assert(member.AssetAmount == amount, ErrAmount)
	Assert(member.AssetCloseTo == Zero(), ErrClose)
	NoRekey(member)
}
