// Derived from AVM.sol, Copyright (C) 2026 Algorand Foundation.
// License: MIT, see ../LICENSE.
// Source: github.com/algorandfoundation/puya-sol/src/libs/AVM.sol
// at 8285292d4197c786ec7d5c4c5635bb8f69b29cbc.
// Translated to TealGo for the ARC-4 profile, 2026-12-27.

//tealgo:package
package crypto

func SHA512_256(data bytes) bytes { return Hash(sha512_256, data) }
func SHA3_256(data bytes) bytes   { return Hash(sha3_256, data) }
func Ed25519VerifyBare(data, signature, key bytes) bool {
	return VerifyEd25519Bare(data, signature, key)
}
func FalconVerify(data, signature, key bytes) bool {
	return VerifyFalcon(FalconDet1024, data, signature, key)
}
func VRFVerify(message, proof, key bytes) (bytes, bool) {
	return VerifyVRF(VrfAlgorand, message, proof, key)
}
