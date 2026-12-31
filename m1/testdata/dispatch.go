//tealgo:app miss=trap action=reject
package dispatch

//tealgo:bare create NoOp
func Start() {}

//tealgo:method
func Hello(n uint8) uint8 { return n }

//tealgo:bare call OptIn
func Join() {}

//tealgo:clear
func Clear() bool { return true }
