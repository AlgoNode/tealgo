// Package routes has every action that a method and a bare call can take, for a
// new application and for one that exists. What fits no route is refused.
//
//tealgo:app global=1,2 local=2,1 extra=1 miss=reject action=reject
package routes

const limit uint64 = 3

var owner = Global[address]("owner")
var note = Global[bytes]("note")
var left = Global[uint64]("left")
var visits = Local[uint64]("n")
var guest = Local[address]("who")

//tealgo:bare create NoOp
//tealgo:bare create OptIn
//tealgo:bare create DeleteApplication
func Start() {
	owner = txn.Sender
	Log("started")
}

//tealgo:method create NoOp,OptIn,DeleteApplication name=make
func Build(text string, open bool) string {
	Assert(open)
	owner = txn.Sender
	note = StringBytes(text)
	return text
}

//tealgo:create name=__init
func Init() bool {
	Log(Itob(txn.OnCompletion))
	owner = txn.Sender
	return true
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

//tealgo:readonly name=status
func ReadStatus(who address) (uint64, bool, bool, address, bool) {
	name, known := guest[who]
	return visits.GetOr(who, 7), known, visits.Exists(who), name, note.Exists()
}

// Repeat takes more arguments than it names.
//
//tealgo:method call NoOp name=echo trailing=ignore
func Repeat(text string, data bytes) string {
	return AsString(StringBytes(text) + data + Itob(txn.NumAppArgs))
}

//tealgo:readonly trailing=ignore
func Count(first uint8) uint64 { return txn.NumAppArgs * uint64(first) }

//tealgo:method call CloseOut
func Leave() bool { return visits < 2 }

//tealgo:method call UpdateApplication,DeleteApplication name=manage
func ManageBy(who address) { Assert(who == owner, "not the owner") }

//tealgo:bare call OptIn
func Join() { visits = 0 }

//tealgo:bare call CloseOut
func Quit() {
	if guest.Exists(txn.Sender) {
		Log("a guest leaves")
	}
}

//tealgo:bare call UpdateApplication,DeleteApplication
func Manage() {
	if txn.Sender != owner {
		Reject()
	}
	Log(Itob(txn.OnCompletion))
}

//tealgo:clear
func Clear() bool {
	n := visits
	left = left.GetOr(0) + 1
	Assert(n != limit)
	return n < limit
}
