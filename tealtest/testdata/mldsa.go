// Package mldsa verifies ML-DSA signatures with any key. A signature is longer
// than the arguments of a call, so it arrives in parts, like the key.
//
//tealgo:app
package mldsa

//tealgo:bare create NoOp
func Create() {}

// Room makes an empty box, also one of a wrong size.
//
//tealgo:method
func Room(name bytes, size uint64) {
	_ = BoxDelete(name)
	Assert(BoxCreate(name, size))
}

//tealgo:method
func Put(name bytes, at uint64, part bytes) { BoxReplace(name, at, part) }

//tealgo:method
func Verify44(data, context bytes) bool {
	EnsureBudget(4_500, GroupCredit)
	sig, _ := BoxGet("sig")
	key, _ := BoxGet("key")
	return VerifyMLDSA(MLDSA44, data, sig, key, context)
}

//tealgo:method
func Verify65(data, context bytes) bool {
	EnsureBudget(6_500, GroupCredit)
	sig, _ := BoxGet("sig")
	key, _ := BoxGet("key")
	return VerifyMLDSA(MLDSA65, data, sig, key, context)
}

//tealgo:clear
func Clear() bool { return true }
