// Package large is longer than one value can be.
//
//tealgo:app extra=2
package large

const (
	line  bytes = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	block       = line + line + line + line + line + line + line + line + line + line
	one         = "one:" + block + block + block + block
	two         = "two:" + block + block + block + block
)

//tealgo:bare create NoOp
func Create() {}

// At reads from both halves.
//
//tealgo:readonly
func At(i uint64) (byte, byte) { return one[i], two[i] }

//tealgo:clear
func Clear() bool { return true }
