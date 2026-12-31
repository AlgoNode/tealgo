//tealgo:app local=1,0
package headeronly

//tealgo:method create NoOp,OptIn
//tealgo:method call OptIn
func Join() {
	LPut(txn.Sender, "x", 1)
}

//tealgo:clear version-only
func Clear() {}
