// An application beside the one under test. It uses no package of the library.
//
//tealgo:app
package neighbour

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Nothing() {}

// Pass calls a method without arguments of another application.
//
//tealgo:method
func Pass(id uint64, selector bytes) {
	itxn.Submit(itxn.ApplicationCall{ApplicationID: id, ApplicationArgs: []bytes{selector}, Fee: 0})
}

// Slots returns what the member i left in the slots 11 to 20.
//
//tealgo:method
func Slots(i uint64) bytes {
	return Itob(GroupScratch[uint64](i, 11)) + Itob(GroupScratch[uint64](i, 12)) + Itob(GroupScratch[uint64](i, 13)) + Itob(GroupScratch[uint64](i, 14)) + Itob(GroupScratch[uint64](i, 15)) +
		Itob(GroupScratch[uint64](i, 16)) + Itob(GroupScratch[uint64](i, 17)) + Itob(GroupScratch[uint64](i, 18)) + Itob(GroupScratch[uint64](i, 19)) + Itob(GroupScratch[uint64](i, 20))
}

//tealgo:method
func Texts(i uint64) bytes {
	return GroupScratch[bytes](i, 11) + GroupScratch[bytes](i, 12) + GroupScratch[bytes](i, 13) + GroupScratch[bytes](i, 14) + GroupScratch[bytes](i, 15) +
		GroupScratch[bytes](i, 16) + GroupScratch[bytes](i, 17) + GroupScratch[bytes](i, 18) + GroupScratch[bytes](i, 19) + GroupScratch[bytes](i, 20)
}

//tealgo:clear
func Clear() bool { return true }
