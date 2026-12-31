// Test fixture. The caller picks one function of tealgo/lsig. The program checks
// nothing else, so it allows every risk.
//
//tealgo:lsig
package signer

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
	default:
		Reject()
	}
	return true
}
