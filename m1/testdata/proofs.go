// Package proofs calls the curve, proof and field hash operations.
//
//tealgo:app extra=1
package proofs

//tealgo:bare create NoOp
//tealgo:bare call NoOp,OptIn
func Idle() {}

//tealgo:readonly
func Recover(digest bytes, id uint64, r, s bytes) (bytes, bytes) {
	return RecoverECDSA(Secp256k1, digest, id, r, s)
}

//tealgo:readonly
func Decompress(curve uint64, key bytes) (bytes, bytes) {
	if curve == 0 {
		return DecompressECDSA(Secp256k1, key)
	}
	return DecompressECDSA(Secp256r1, key)
}

//tealgo:readonly
func Add(group uint64, a, b bytes) bytes {
	switch group {
	case 0:
		return CurveAdd(BN254g1, a, b)
	case 1:
		return CurveAdd(BN254g2, a, b)
	case 2:
		return CurveAdd(BLS12_381g1, a, b)
	default:
		return CurveAdd(BLS12_381g2, a, b)
	}
}

//tealgo:readonly
func Mul(group uint64, a, b bytes) bytes {
	switch group {
	case 0:
		return CurveScalarMul(BN254g1, a, b)
	case 1:
		return CurveScalarMul(BN254g2, a, b)
	case 2:
		return CurveScalarMul(BLS12_381g1, a, b)
	default:
		return CurveScalarMul(BLS12_381g2, a, b)
	}
}

//tealgo:readonly
func Inside(group uint64, a bytes) bool {
	switch group {
	case 0:
		return CurveSubgroupCheck(BN254g1, a)
	case 1:
		return CurveSubgroupCheck(BN254g2, a)
	case 2:
		return CurveSubgroupCheck(BLS12_381g1, a)
	default:
		return CurveSubgroupCheck(BLS12_381g2, a)
	}
}

//tealgo:readonly
func Mapped(group uint64, a bytes) bytes {
	switch group {
	case 0:
		return CurveMapTo(BN254g1, a)
	case 1:
		return CurveMapTo(BN254g2, a)
	case 2:
		return CurveMapTo(BLS12_381g1, a)
	default:
		return CurveMapTo(BLS12_381g2, a)
	}
}

// Sums and pairings can cost more than a group has, so the caller names the
// units.
//
//tealgo:method
func Msm(units, group uint64, a, b bytes) bytes {
	EnsureBudget(units, GroupCredit)
	switch group {
	case 0:
		return CurveMultiScalarMul(BN254g1, a, b)
	case 1:
		return CurveMultiScalarMul(BN254g2, a, b)
	case 2:
		return CurveMultiScalarMul(BLS12_381g1, a, b)
	default:
		return CurveMultiScalarMul(BLS12_381g2, a, b)
	}
}

//tealgo:method
func Pair(units, group uint64, a, b bytes) bool {
	EnsureBudget(units, GroupCredit)
	switch group {
	case 0:
		return CurvePairingCheck(BN254g1, a, b)
	case 1:
		return CurvePairingCheck(BN254g2, a, b)
	case 2:
		return CurvePairingCheck(BLS12_381g1, a, b)
	default:
		return CurvePairingCheck(BLS12_381g2, a, b)
	}
}

//tealgo:readonly
func Vrf(data, proof, key bytes) (bytes, bool) {
	return VerifyVRF(VrfAlgorand, data, proof, key)
}

// A key and a signature are too long for one call, so the next one carries
// the key.
//
//tealgo:readonly
func Falcon(data, sig bytes) bool {
	key := Group(1).ApplicationArgs[1]
	return VerifyFalcon(FalconDet1024, data, sig, Extract(key, 2, len(key)-2))
}

//tealgo:readonly
func Carry(key bytes) {}

//tealgo:readonly
func Mimc(curve uint64, data bytes) bytes {
	if curve == 0 {
		return MiMC(BN254Mp110, data)
	}
	return MiMC(BLS12_381Mp111, data)
}

//tealgo:readonly
func Poseidon(curve uint64, data bytes) bytes {
	if curve == 0 {
		return Poseidon2(BN254t2, data)
	}
	return Poseidon2(BLS12_381t2, data)
}

//tealgo:clear
func Clear() bool { return len(MiMC(BN254Mp110, ZeroBytes(32))) == 32 }
