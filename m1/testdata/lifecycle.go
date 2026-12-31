//tealgo:app local=2,1 miss=reject action=reject
package lifecycle

const limit uint64 = 3

var owner = Global[address]("owner")
var note = Global[bytes]("note")
var left = Global[uint64]("left")
var visits = Local[uint64]("n")
var guest = Local[address]("who")

//tealgo:bare create NoOp
//tealgo:bare create OptIn
func Start() {
	owner = txn.Sender
}

//tealgo:method create NoOp,DeleteApplication name=make
func Build(text string, open bool) {
	Assert(open)
	owner = txn.Sender
	note = StringBytes(text)
}

//tealgo:method call NoOp,OptIn
func Visit() uint64 {
	me := txn.Sender
	n, found := visits[me]
	if !found {
		guest[me] = me
	}
	visits[me] = n + 1
	return n + 1
}

//tealgo:readonly
func Status(who address) (uint64, bool, bool, address, bool) {
	name, known := guest[who]
	return visits.GetOr(who, 7), known, visits.Exists(who), name, note.Exists()
}

//tealgo:method call NoOp name=echo trailing=ignore
func Repeat(text string, data bytes) string {
	return AsString(StringBytes(text) + data + Itob(txn.NumAppArgs))
}

//tealgo:bare call CloseOut
func Leave() {
	Assert(guest == txn.Sender)
}

//tealgo:bare call UpdateApplication,DeleteApplication
func Manage() {
	if txn.Sender != owner {
		Reject()
	}
}

//tealgo:clear
func Clear() bool {
	n := visits
	left = left.GetOr(0) + 1
	Assert(n != limit)
	return n < limit
}
