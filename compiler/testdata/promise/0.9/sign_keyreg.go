// A signature that lets others take the account offline, and nothing else.
//
//tealgo:lsig
package sign_keyreg

//tealgo:sign keyreg
func Approve() bool {
	Assert(txn.Fee <= 10_000, "fee")
	return txn.RekeyTo == Zero() && len(txn.VotePK) == 32 && txn.VotePK == ZeroBytes(32) && !txn.Nonparticipation
}
