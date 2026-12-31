//tealgo:app
package stamps

// Keeps the digest of the last data that the timestamp signature approved. The
// signature proves the data. This contract only checks who sends the call.
var notary = Program("m1/testdata/timestamp.go")
var last = Global[bytes]("last")
var count = Global[uint64]("count")

// The signature covers the first argument, which is the data and no selector.
//
//tealgo:router
func Approve() bool {
	Assert(txn.OnCompletion == 0, "action")
	if txn.ApplicationID == 0 {
		count = 0
		return true
	}
	Assert(txn.Sender == notary.Address(), "not from the notary")
	Assert(txn.NumAppArgs == 1, "only the signed data")
	last = Hash(sha256, txn.ApplicationArgs[0])
	count++
	Log(last)
	return true
}

//tealgo:clear
func Clear() bool { return true }
