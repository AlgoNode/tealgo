//tealgo:app
package counter

var count = Global[uint64]("n")

//tealgo:bare create NoOp
func InitCounter() {
	count = 0
}

//tealgo:method
func Add(delta uint64) uint64 {
	old, found := count.Get()
	Assert(found)
	next := old + delta
	count = next
	return next
}

//tealgo:clear
func Clear() bool { return true }
