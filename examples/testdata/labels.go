// Package labels keeps short texts under keys that its owner chooses. It uses the
// explicit operations on state, for keys that no descriptor can declare.
//
//tealgo:app global=2,8
package labels

const (
	prefix = "label:"
	most   = 7 // labels. Three more values of the state are the owner, the limit and the count
)

func onlyOwner() {
	Assert(txn.Sender == GMust[address]("owner"))
}

//tealgo:create
func Create(limit uint64) {
	Assert(limit > 0 && limit <= most, "limit is one to seven")
	GPut("owner", txn.Sender)
	GPut("limit", limit)
	GPut("count", 0)
}

// Put sets the label with the number that code spells in at most four bytes.
//
//tealgo:method
func Put(code bytes, text bytes) uint64 {
	onlyOwner()
	Assert(len(code) <= 4, "code is too long")
	n := Btoi(code)
	Assert(n < GMust[uint64]("limit"), "no such label")
	key := prefix + Itob(n)
	if !GExists(key) {
		GPut("count", GMust[uint64]("count")+1)
	}
	GPut(key, text)
	return GMust[uint64]("count")
}

//tealgo:readonly
func Get(n uint64) (bytes, bool) {
	return GLookup[bytes](prefix + Itob(n))
}

// Reset removes all labels.
//
//tealgo:method
func Reset() uint64 {
	onlyOwner()
	was := GMust[uint64]("count")
	for i := range most {
		GDelete(prefix + Itob(i))
	}
	GPut("count", 0)
	return was
}

// Owner returns the key as it is stored.
//
//tealgo:readonly
func Owner() bytes {
	raw, found := GRaw("owner")
	Assert(found)
	return CellBytes(raw)
}

//tealgo:clear
func Clear() bool { return true }
