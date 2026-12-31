// Package nesting reads JSON objects that are too long for one call.
//
//tealgo:app
package nesting

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

// rest is the end of the text, which the next call carries.
func rest() bytes {
	data := Group(1).ApplicationArgs[1]
	return Extract(data, 2, len(data)-2)
}

//tealgo:readonly
func Number(key, first bytes) uint64 { return JSONUint64(first+rest(), key) }

// Object returns the size of the entry, which can be too long for a log.
//
//tealgo:readonly
func Object(key, first bytes) uint64 { return len(JSONObject(first+rest(), key)) }

//tealgo:readonly
func Carry(text bytes) {}

//tealgo:clear
func Clear() bool { return true }
