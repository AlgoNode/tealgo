// A stand-in for the randomness beacon of ARC-21. Its values are no secret.
//
//tealgo:app
package beacon

//tealgo:bare create NoOp
func Create() {}

func value(round uint64, data bytes) bytes {
	if round > global.Round {
		return ""
	}
	return Hash(sha512_256, Itob(round)+data)
}

//tealgo:method
func Get(round uint64, user_data bytes) bytes { return value(round, user_data) }

//tealgo:method
func Must_get(round uint64, user_data bytes) bytes {
	found := value(round, user_data)
	Assert(len(found) != 0, "no value yet")
	return found
}

//tealgo:clear
func Clear() bool { return true }
