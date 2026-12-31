// A signature that makes one check of tealgo/lsig, the one that the caller names.
//
//tealgo:lsig
package sign_checks

import "tealgo/lsig"

//tealgo:sign any allow=rekey,close,asset-close,fee,group
func Approve(which uint64, to address) bool {
	switch which {
	case 0:
		lsig.NoRekey()
	case 1:
		lsig.MaxFee(2_000)
	case 2:
		lsig.MaxFee(0)
	case 3:
		lsig.NoClose()
	case 4:
		lsig.NoAssetClose()
	case 5:
		lsig.CloseOnlyTo(to)
	case 6:
		lsig.AssetCloseOnlyTo(to)
	case 7:
		lsig.SponsoredNoRekey()
	case 8: // the errors have names for programs of their own
		Assert(txn.Amount != 1, lsig.ErrRekey)
		Assert(txn.Amount != 2, lsig.ErrFee)
		Assert(txn.Amount != 3, lsig.ErrClose)
		Assert(txn.Amount != 4, lsig.ErrAssetClose)
		Assert(txn.Amount != 5, lsig.ErrFirst)
	default:
		Reject()
	}
	return true
}
