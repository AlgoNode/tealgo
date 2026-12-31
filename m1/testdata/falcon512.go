// Package falcon512 verifies signatures with any key, also one of a wrong
// width.
//
//tealgo:app
package falcon512

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

//tealgo:readonly
func Verify(data, sig, key bytes) bool { return VerifyFalcon(FalconDet512, data, sig, key) }

//tealgo:clear
func Clear() bool { return true }
