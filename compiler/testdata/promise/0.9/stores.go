// Package stores has the storage operations without a declaration next to the
// methods of declared storage.
//
//tealgo:app global=3,3 local=2,2 extra=1
package stores

type Spot struct {
	Row uint8
	Col uint16
}

type Row struct {
	Amount uint64
	Open   bool
	Paid   bool
	Marks  [3]uint16
}

var spots = Global[uint64]("spot")
var rows = BoxMap[Spot, Row]("r:")
var names = BoxMap[string, bytes]("n:")
var board = Box[[200]Row]("board")
var marks = BoxMap[string, uint64]("m:")
var memo = Box[string]("Memo")
var scores = GlobalMap[uint8, uint64]("s")
var tags = LocalMap[bool, bytes]("t")

//tealgo:bare create NoOp
func Create() { spots = 1 }

//tealgo:bare call OptIn
func Join() {}

// Free is state by a key that only the caller knows.
//
//tealgo:method
func Free(key bytes, n uint64, text bytes) (uint64, uint64, bool, bytes, bool, bool) {
	GPut(key, n)
	GPut("text", text)
	old := GMust[uint64](key)
	got, found := GLookup[bytes]("text")
	c, known := GRaw("text")
	Assert(known && CellBytes(c) == text)
	GDelete("text")
	return old, GGetOr[uint64]("none", 5), GExists(key), got, found, GExists("text")
}

//tealgo:method
func Own(key bytes, n uint64, text bytes) (uint64, uint64, bool, bytes, bool, bool) {
	me := txn.Sender
	LPut(me, key, n)
	LPut(me, "text", text)
	old := LMust[uint64](me, key)
	got, found := LLookup[bytes](me, "text")
	c, known := LRaw(me, key)
	Assert(known && CellUint(c) == n)
	LDelete(me, "text")
	return old, LGetOr[uint64](me, "none", 5), LExists(me, key), got, found, LExists(me, "text")
}

// Mistaken reads a number as text.
//
//tealgo:readonly
func Mistaken(key bytes) bytes {
	c, _ := GRaw(key)
	return CellBytes(c)
}

//tealgo:method
func Plain(name bytes, size uint64) (bool, bool, uint64, bytes, bytes, bool, uint64) {
	made := BoxCreate(name, size)
	again := BoxCreate(name, size)
	BoxReplace(name, 1, "abc")
	part := BoxExtract(name, 0, 5)
	BoxSplice(name, 1, 1, "XY")
	BoxResize(name, size+1)
	n, _ := BoxLen(name)
	data, _ := BoxGet(name)
	gone := BoxDelete(name)
	left, _ := BoxLen(name)
	return made, again, n, part, data, gone, left
}

//tealgo:method
func Put(name, data bytes) { BoxPut(name, data) }

//tealgo:method
func Declared(at Spot, row Row) (Row, bool, Row, bool, bool) {
	first := rows.Create(at)
	Assert(first && !rows.Create(at), "twice")
	rows.Set(at, row)
	rows.Part(at).Amount += 5
	rows.Part(at).Paid = !rows.Part(at).Open
	rows.Part(at).Marks[1] = 9
	now := rows.Must(at)
	_, found := rows.Get(Spot{Row: at.Row})
	other := rows.GetOr(Spot{Row: 200}, Row{Amount: 3})
	return now, found, other, rows.Exists(at), at.Col == 7 && rows.Delete(at)
}

// Large is a box that no value could hold.
//
//tealgo:method
func Large(at uint64, row Row) (Row, uint64) {
	_ = board.Create()
	board.Part()[at] = row
	board.Part()[at].Amount++
	return board.Part()[at], board.Part()[at+1].Amount
}

//tealgo:method
func Text(name string, data bytes, note string) (bytes, string, bool) {
	names[name] = data
	memo = note
	old, found := memo.Get()
	return names[name] + "!", old, found
}

// Both uses two maps with one key, and then another key in the same variable.
//
//tealgo:method
func Both(name string, data bytes, n uint64) (bytes, uint64, bytes) {
	first := name
	names[name] = data
	marks[name] = n
	name += "2"
	names[name] = data + "!"
	return names[first], marks[first], names[name]
}

// Strict refuses a value of another length than the box has. Again takes it.
//
//tealgo:method
func Strict(name string, data bytes) { names.Set(name, data) }

//tealgo:method
func Again(name string, data bytes) (uint64, string) {
	names[name] += data
	names[name], memo = data+data, memo+"."
	n, _ := BoxLen("n:" + Encode(name))
	return n, memo
}

//tealgo:method
func Drop(name string) (bool, bool) {
	gone := names.Delete(name)
	delete(names, name)
	_ = memo.Delete()
	return gone, memo.Exists()
}

// say shows when its argument is evaluated.
func say(n uint64) uint64 {
	Log(Itob(n))
	return n
}

func caller() address {
	Log("me")
	delete(scores, 2)
	return txn.Sender
}

// Turns reads the account and the key before the other value.
//
//tealgo:method
func Turns() (uint64, uint64, uint64, uint64, bytes) {
	scores[2] = 9
	return scores.GetOr(Narrow[uint8](say(1)), say(2)), scores.GetOr(Narrow[uint8](say(2)), say(3)), GGetOr[uint64](Itob(say(4)), say(5)),
		LGetOr[uint64](caller(), Itob(say(6)), say(7)), names.GetOr(string(Itob(say(8))), Itob(say(9)))
}

//tealgo:method
func Maps(k uint8, on bool) (uint64, bytes, bool, bool) {
	scores.Set(k, scores.GetOr(k, 1)*2)
	scores[k] += 4
	tags.Set(txn.Sender, on, Itob(scores[k]))
	text, found := tags.Get(txn.Sender, on)
	tags.Delete(txn.Sender, !on)
	return scores.Must(k), text, found, tags.Exists(txn.Sender, !on)
}

//tealgo:clear
func Clear() bool {
	GPut("left", GGetOr[uint64]("left", 0)+1)
	return true
}
