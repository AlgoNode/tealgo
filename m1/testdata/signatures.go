//tealgo:app extra=1
package signatures

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

//tealgo:readonly
func Rsa512sha256(data, sig, modulus bytes) bool {
	return VerifyRSA512(sha256, data, sig, modulus)
}

//tealgo:readonly
func Rsa1024sha256(data, sig, modulus bytes) bool {
	return VerifyRSA1024(sha256, data, sig, modulus)
}

//tealgo:readonly
func Rsa1024sha512(data, sig, modulus bytes) bool {
	return VerifyRSA1024(sha512, data, sig, modulus)
}

//tealgo:readonly
func Rsa2048sha256(data, sig, modulus bytes) bool {
	return VerifyRSA2048(sha256, data, sig, modulus)
}

//tealgo:readonly
func Rsa2048sha512(data, sig, modulus bytes) bool {
	return VerifyRSA2048(sha512, data, sig, modulus)
}

//tealgo:readonly
func Rsa4096sha256(data, sig, modulus bytes) bool {
	return VerifyRSA4096(sha256, data, sig, modulus)
}

//tealgo:readonly
func Rsa4096sha512(data, sig, modulus bytes) bool {
	return VerifyRSA4096(sha512, data, sig, modulus)
}

//tealgo:readonly
func Power(base, exponent, modulus bytes) bytes {
	return ModExp(base, exponent, modulus)
}

//tealgo:readonly
func Digest(kind uint64, data bytes) bytes {
	switch kind {
	case 0:
		return Hash(sha256, data)
	case 1:
		return Hash(sha512, data)
	case 2:
		return Hash(sha512_256, data)
	case 3:
		return Hash(keccak256, data)
	case 4:
		return Hash(sha3_256, data)
	default:
		return Hash(sumhash512, data)
	}
}

//tealgo:clear
func Clear() bool { return true }
