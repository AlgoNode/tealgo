// Package curves has the hashes, signatures, proofs and curve operations that
// both AVM versions know.
//
//tealgo:app extra=3
package curves

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Digests(data bytes) (bytes, bytes, bytes, bytes, bytes) {
	return Hash(sha256, data), Hash(keccak256, data), Hash(sha512_256, data), Hash(sha3_256, data), Hash(sha512, data)
}

//tealgo:readonly
func Fields(data bytes) (bytes, bytes, bytes, bytes) {
	return MiMC(BN254Mp110, data), MiMC(BLS12_381Mp111, data), Poseidon2(BN254t2, data), Poseidon2(BLS12_381t2, data)
}

// Edwards tells whether the key signed the data alone and with the program.
//
//tealgo:readonly
func Edwards(data, sig, key bytes) (bool, bool) {
	return VerifyEd25519Bare(data, sig, key), VerifyEd25519(data, sig, key)
}

//tealgo:readonly
func K1(digest, r, s, x, y bytes) bool { return VerifyECDSA(Secp256k1, digest, r, s, x, y) }

//tealgo:readonly
func R1(digest, r, s, x, y bytes) bool { return VerifyECDSA(Secp256r1, digest, r, s, x, y) }

//tealgo:readonly
func Recover(digest bytes, id uint64, r, s bytes) (bytes, bytes, bool) {
	x, y := RecoverECDSA(Secp256k1, digest, id, r, s)
	x2, y2 := DecompressECDSA(Secp256k1, SetByte("0"+x, 0, 2+uint64(y[31]&1)))
	return x, y, x == x2 && y == y2
}

//tealgo:readonly
func Decompress(key bytes) (bytes, bytes) { return DecompressECDSA(Secp256r1, key) }

//tealgo:readonly
func Vrf(data, proof, key bytes) (bytes, bool) { return VerifyVRF(VrfAlgorand, data, proof, key) }

// Falcon takes the key from the call before, because both are too long for one.
//
//tealgo:readonly
func Falcon(data, sig bytes) bool {
	return VerifyFalcon(FalconDet1024, data, sig, Group(0).ApplicationArgs[1])
}

// G1 maps two elements to the group and calculates with the points.
//
//tealgo:method
func G1(bls bool, e, f bytes, n uint64) (bytes, bool) {
	EnsureBudget(25_000, GroupCredit)
	if bls {
		a, b := CurveMapTo(BLS12_381g1, e), CurveMapTo(BLS12_381g1, f)
		sum := CurveAdd(BLS12_381g1, CurveScalarMul(BLS12_381g1, a, Itob(n)), b)
		all := CurveMultiScalarMul(BLS12_381g1, a+b, ZeroBytes(24)+Itob(n)+ZeroBytes(24)+Itob(1))
		return sum, sum == all && CurveSubgroupCheck(BLS12_381g1, sum)
	}
	a, b := CurveMapTo(BN254g1, e), CurveMapTo(BN254g1, f)
	sum := CurveAdd(BN254g1, CurveScalarMul(BN254g1, a, Itob(n)), b)
	all := CurveMultiScalarMul(BN254g1, a+b, ZeroBytes(24)+Itob(n)+ZeroBytes(24)+Itob(1))
	return sum, sum == all && CurveSubgroupCheck(BN254g1, sum)
}

//tealgo:method
func G2(bls bool, e, f bytes, n uint64) (bytes, bool) {
	EnsureBudget(60_000, GroupCredit)
	if bls {
		a, b := CurveMapTo(BLS12_381g2, e), CurveMapTo(BLS12_381g2, f)
		sum := CurveAdd(BLS12_381g2, CurveScalarMul(BLS12_381g2, a, Itob(n)), b)
		all := CurveMultiScalarMul(BLS12_381g2, a+b, ZeroBytes(24)+Itob(n)+ZeroBytes(24)+Itob(1))
		return sum, sum == all && CurveSubgroupCheck(BLS12_381g2, sum)
	}
	a, b := CurveMapTo(BN254g2, e), CurveMapTo(BN254g2, f)
	sum := CurveAdd(BN254g2, CurveScalarMul(BN254g2, a, Itob(n)), b)
	all := CurveMultiScalarMul(BN254g2, a+b, ZeroBytes(24)+Itob(n)+ZeroBytes(24)+Itob(1))
	return sum, sum == all && CurveSubgroupCheck(BN254g2, sum)
}

// Pairs proves that the product of n and m is k, from both sides.
//
//tealgo:method
func Pairs(bls bool, n, m, k uint64) (bool, bool) {
	EnsureBudget(100_000, GroupCredit)
	if bls {
		a, b := CurveMapTo(BLS12_381g1, "one"), CurveMapTo(BLS12_381g2, ZeroBytes(95)+"2")
		low := CurveScalarMul(BLS12_381g1, a, Itob(n)) + CurveScalarMul(BLS12_381g1, minus(a, true), Itob(k))
		high := CurveScalarMul(BLS12_381g2, b, Itob(m)) + b
		return CurvePairingCheck(BLS12_381g1, low, high), CurvePairingCheck(BLS12_381g2, high, low)
	}
	a, b := CurveMapTo(BN254g1, "one"), CurveMapTo(BN254g2, ZeroBytes(63)+"2")
	low := CurveScalarMul(BN254g1, a, Itob(n)) + CurveScalarMul(BN254g1, minus(a, false), Itob(k))
	high := CurveScalarMul(BN254g2, b, Itob(m)) + b
	return CurvePairingCheck(BN254g1, low, high), CurvePairingCheck(BN254g2, high, low)
}

// minus is the other point with the same first coordinate.
func minus(p bytes, bls bool) bytes {
	if bls {
		most := BigBytes(FromHex("1a0111ea397fe69a4b1ba7b6434bacd764774b84f38512bf6730d2a0f6b0f6241eabfffeb153ffffb9feffffffffaaab"))
		return p[:48] + wide(Magnitude(most-BigBytes(p[48:])), 48)
	}
	most := BigBytes(FromHex("30644e72e131a029b85045b68181585d97816a916871ca8d3c208c16d87cfd47"))
	return p[:32] + wide(Magnitude(most-BigBytes(p[32:])), 32)
}

func wide(x bytes, n uint64) bytes { return ZeroBytes(n-len(x)) + x }

//tealgo:clear
func Clear() bool { return len(MiMC(BN254Mp110, ZeroBytes(32))) == 32 }
