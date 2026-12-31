// The application of ARC-54 with its one method.
//
//tealgo:app
package burner

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Arc54_optIntoASA(asa asset) {
	itxn.Submit(itxn.AssetTransfer{Receiver: app.Address, Asset: AssetID(asa), Amount: 0, Fee: 0})
}

//tealgo:clear
func Clear() bool { return true }
