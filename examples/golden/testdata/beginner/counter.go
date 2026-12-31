// Package counter rejects a stale update before adding one.
//
//tealgo:app
package counter

var count = Global[uint64]("count")

//tealgo:create
func Create(start uint64) { count = start }

//tealgo:method
func Increment(expected uint64) uint64 {
	Assert(expected == count, "stale count")
	count++
	return count
}

//tealgo:clear
func Clear() bool { return true }
