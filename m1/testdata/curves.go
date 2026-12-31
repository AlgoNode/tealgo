//tealgo:app
package curves

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

//tealgo:readonly
func Bound(data, sig, key bytes) bool { return VerifyEd25519(data, sig, key) }

//tealgo:readonly
func Bare(data, sig, key bytes) bool { return VerifyEd25519Bare(data, sig, key) }

//tealgo:readonly
func K1(digest, r, s, x, y bytes) bool {
	return VerifyECDSA(Secp256k1, digest, r, s, x, y)
}

//tealgo:readonly
func R1(digest, r, s, x, y bytes) bool {
	return VerifyECDSA(Secp256r1, digest, r, s, x, y)
}

//tealgo:clear
func Clear() bool { return true }
