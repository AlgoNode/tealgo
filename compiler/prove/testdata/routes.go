//tealgo:app
package routes

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

//tealgo:bare call OptIn
func Join() {}

//tealgo:method create OptIn
//tealgo:method call NoOp
func Both(n uint64) { Log(Itob(n)) }

//tealgo:method call NoOp
func One() { Log("1") }

//tealgo:method call NoOp
func Two(n uint64) { Log("2") }

//tealgo:method call NoOp
func Three(a, b uint64) { Log("3") }

//tealgo:method call NoOp
func Four() { Log("4") }

//tealgo:method call OptIn,CloseOut
func Either() {}

//tealgo:clear
func Clear() bool { return true }
