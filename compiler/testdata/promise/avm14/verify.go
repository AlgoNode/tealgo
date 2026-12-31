// Package verify has the signatures and hashes that AVM 13 lacks. What is too
// long for one call arrives with the calls before it.
//
//tealgo:app extra=3
package verify

//tealgo:bare create NoOp
func Create() {}

func part(i uint64) bytes { return Group(i).ApplicationArgs[1] }

//tealgo:readonly
func Falcon(data, sig, key bytes) bool { return VerifyFalcon(FalconDet512, data, sig, key) }

//tealgo:method
func Lattice(large bool, data, context bytes) bool {
	EnsureBudget(6_500, GroupCredit)
	if large {
		return VerifyMLDSA(MLDSA65, data, part(0)+part(1), part(2), context)
	}
	return VerifyMLDSA(MLDSA44, data, part(0)+part(1), part(2), context)
}

//tealgo:method
func Rsa(bits uint64, long bool, data, sig, modulus bytes) bool {
	EnsureBudget(12_000, GroupCredit)
	switch bits {
	case 512:
		return VerifyRSA512(sha256, data, sig, modulus)
	case 1024:
		if long {
			return VerifyRSA1024(sha512, data, sig, modulus)
		}
		return VerifyRSA1024(sha256, data, sig, modulus)
	case 2048:
		if long {
			return VerifyRSA2048(sha512, data, sig, modulus)
		}
		return VerifyRSA2048(sha256, data, sig, modulus)
	default:
		if long {
			return VerifyRSA4096(sha512, data, sig, modulus)
		}
		return VerifyRSA4096(sha256, data, sig, modulus)
	}
}

//tealgo:readonly
func Power(base, exponent, modulus bytes) bytes { return ModExp(base, exponent, modulus) }

//tealgo:readonly
func Digest(data bytes) bytes { return Hash(sumhash512, data) }

// Long multiplies numbers that are wider than 64 bytes.
//
//tealgo:readonly
func Long(x, y bytes) (bytes, bool) {
	a, b := BigBytes(x), BigBytes(y)
	return Magnitude(a * b), a*b > a+b
}

//tealgo:clear
func Clear() bool { return true }
