//tealgo:app extra=1
package boxes

type Entry struct {
	Open  bool
	Names []string
	Owner address
	Pair  [2]bytes
}

type Spot struct {
	Row uint8
	Col uint16
}

const prefix bytes = "entries:"

var positions = BoxMap[address, uint64]("p:")
var entries = BoxMap[string, Entry](prefix)
var flags = BoxMap[Spot, bool]("p")
var totals = BoxMap[uint64, uint256]("")
var grids = BoxMap[bool, [3][2]uint32]("grid")

//tealgo:bare create NoOp
func Create() {}

//tealgo:bare call NoOp
func Quota() {}

//tealgo:method
func SetPosition(who address, amount uint64) { positions[who] = amount }

//tealgo:readonly
func Position(who address) (bool, uint64, bool, uint64) {
	on := positions.Exists(who)
	amount, found := positions[who]
	return on, amount, found, positions.GetOr(who, 7)
}

//tealgo:readonly
func MustPosition(who address) uint64 { return positions[who] }

//tealgo:method
func DropPosition(who address) bool { return positions.Delete(who) }

//tealgo:method
func SetEntry(name string, e Entry) { entries[name] = e }

//tealgo:method call NoOp name=entry readonly
func DoEntry(name string) (Entry, bool) {
	e, found := entries[name]
	return e, found
}

//tealgo:readonly
func Others(at Spot, n uint64, side bool) (bool, bool, uint256, bool, [3][2]uint32, bool) {
	on, a := flags[at]
	total, b := totals[n]
	grid, c := grids[side]
	return on, a, total, b, grid, c
}

//tealgo:method
func SetOthers(at Spot, on bool, n uint64, total uint256, side bool, grid [3][2]uint32) {
	flags[at] = on
	totals[n] = total
	grids[side] = grid
}

func note(n uint64) uint64 {
	Log(Itob(n))
	return n
}

// Arguments run in order before the box is touched, also when it exists.
//
//tealgo:method
func Eager(n uint64) uint256 {
	totals[note(n)] = Narrow[uint256](Big(note(n + 1)))
	return totals.GetOr(note(n), Narrow[uint256](Big(note(3))))
}

//tealgo:method call NoOp name=raw
func DoRaw(name bytes, size uint64) (bool, bool, uint64, bytes, bytes, bool, uint64) {
	made := BoxCreate(name, size)
	again := avm.BoxCreate(name, size)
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
func Make(name bytes, size uint64) bool { return BoxCreate(name, size) }

//tealgo:readonly
func SizeOf(name bytes) (uint64, bool) {
	n, found := BoxLen(name)
	return n, found
}

//tealgo:readonly
func Whole(name bytes) (uint64, bool) {
	data, found := BoxGet(name)
	return len(data), found
}

//tealgo:clear
func Clear() bool { return true }
