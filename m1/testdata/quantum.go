//tealgo:lsig
package quantum

// owner is the SHA-512/256 of the Falcon key that controls the account.
const owner bytes = "\x1b\xbb\x65\x3c\x72\xdf\x4b\xe8\xf8\x5e\x60\xcf\xe6\x46\xcf\x4a\xa0\x2d\xf2\xa7\x5c\x82\xa7\x17\x92\x7b\x1c\x3b\x93\x9d\xa9\xb5"

// Approves payments that the key has signed. The signature covers the whole
// transaction, so every field may be used.
//
//tealgo:sign pay allow=rekey,close,fee
func Approve(sig, key bytes) bool {
	Assert(Hash(sha512_256, key) == owner, "key")
	return VerifyFalcon(FalconDet512, txn.TxID, sig, key)
}
