// Package slices is the TealGo form of puya/slices.py.
//
//tealgo:app extra=1
package slices

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Cut(b bytes, i, j uint64) bytes { return b[i:j] }

//tealgo:method
func Head(b bytes, j uint64) bytes { return b[:j] }

//tealgo:method
func Tail(b bytes, i uint64) bytes { return b[i:] }

//tealgo:method
func Middle(b bytes) bytes { return b[2:7] }

//tealgo:method
func At(b bytes, i uint64) byte { return b[i] }

// Clip moves bounds that are out of range, as Python does.
//
//tealgo:method
func Clip(b bytes, i, j uint64) bytes {
	to := min(j, len(b))
	return b[min(i, to):to]
}

//tealgo:method
func Starts(text, part string) bool { return HasPrefix(text, part) }

//tealgo:method
func Ends(text, part string) bool { return HasSuffix(text, part) }

//tealgo:method
func Within(text, part string) bool { return Contains(text, part) }

//tealgo:method
func Find(b, part bytes) bool { return Contains(b, part) }

//tealgo:method
func Known(text string) (bool, bool, bool) {
	return HasPrefix(text, AsString("ab")), HasSuffix(text, AsString("abc")), Contains(text, AsString("bca"))
}

//tealgo:method
func Three(a, b, c, sep string) string { return a + sep + b + sep + c }

//tealgo:method
func Joined(xs []string, sep string) string { return Join(xs, sep) }

// The next two give the length, because no log holds the longest result.
//
//tealgo:method
func JoinedSize(xs []string, sep string) uint64 { return len(Join(xs, sep)) }

//tealgo:method
func FourSize(a, b string) uint64 { return len(a + a + a + b) }

//tealgo:method
func JoinedBytes(xs []bytes, sep bytes) bytes { return Join(xs, sep) }

//tealgo:method
func JoinedFixed(xs [3]bytes, sep bytes) bytes { return Join(xs, sep) }

type Pair struct {
	On bool
	N  uint16
}

//tealgo:method
func Some(xs []uint64, i, j uint64) []uint64 { return xs[i:j] }

//tealgo:method
func First(xs []uint64, j uint64) []uint64 { return xs[:j] }

//tealgo:method
func Rest(xs [4]Pair, i uint64) []Pair { return xs[i:] }

//tealgo:clear
func Clear() bool { return true }
