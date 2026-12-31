// Package parts changes parts of boxes in every form of assignment and lists the
// values of records without field names. The test has the same functions in Go
// and compares what they return and log, and the contents of all boxes.
//
//tealgo:app extra=1
package parts

type Point struct {
	X uint64
	Y uint64
}

type Row struct {
	On     bool
	Rate   uint16
	Points [3]Point
	Marks  [2][4]uint64
	Key    uint256
}

type Moved struct {
	By     address
	From   Point
	Amount uint64
}

type Count struct{ N uint64 }

var rows = BoxMap[uint64, Row]("r")
var grid = Box[[3]Row]("grid")

//tealgo:bare create NoOp
func Create() { Emit(Count{0}) }

// at shows how often and when its argument is evaluated.
func at(n uint64) uint64 {
	Log(Itob(n))
	return n
}

//tealgo:method
func Open(id uint64) (bool, bool) { return rows.Create(id), grid.Create() }

//tealgo:method
func Add(id, i, x uint64) uint64 {
	rows.Part(at(id)).Points[at(i)].X += at(x)
	rows.Part(id).Points[i].Y++
	return rows.Part(id).Points[i].X
}

//tealgo:method
func Lower(id, i, x uint64) uint64 {
	rows.Part(at(id)).Points[at(i)].X -= at(x)
	rows.Part(id).Points[i].Y--
	return rows.Part(id).Points[i].X
}

// Change uses every operator on a part with two indices or a wide number.
//
//tealgo:method
func Change(k, i, j, x uint64, key uint256) uint64 {
	grid.Part()[at(k)].Marks[at(i)][at(j)] ^= at(x)
	grid.Part()[k].Marks[i][j] |= 0x55
	grid.Part()[k].Marks[i][j] &= 0xffff
	grid.Part()[k].Marks[i][j] &^= x >> 3
	grid.Part()[k].Marks[i][j] *= j + 1
	grid.Part()[k].Marks[i][j] <<= i
	grid.Part()[k].Marks[i][j] >>= j
	grid.Part()[k].Marks[i][j] /= i + 1
	grid.Part()[k].Marks[i][j] %= 1_000
	grid.Part()[k].Key ^= key
	grid.Part()[k].Key |= 1
	return grid.Part()[k].Marks[i][j]
}

// bump changes the part that its caller is changing.
func bump(id, x uint64) uint64 {
	rows.Part(id).Points[0].X += x
	return x + 1
}

// Late reads the old value before the right side changes it.
//
//tealgo:method
func Late(id, x uint64) uint64 {
	rows.Part(id).Points[0].X += bump(id, x)
	return rows.Part(id).Points[0].X
}

//tealgo:method
func Rate(id uint64, on bool, by uint64) uint16 {
	rows.Part(id).On, rows.Part(id).Rate = on, Narrow[uint16](uint64(rows.Part(id).Rate)+by)
	return rows.Part(id).Rate
}

// Swap exchanges two parts and shows the order of all operands.
//
//tealgo:method
func Swap(a, b, i, j uint64) {
	grid.Part()[at(a)].Points[at(i)], grid.Part()[at(b)].Points[at(j)] = grid.Part()[b].Points[j], grid.Part()[a].Points[i]
}

// Mixed assigns to a variable that is also a key and an index.
//
//tealgo:method
func Mixed(id, x uint64) (uint64, uint64) {
	i := id % 3
	id, rows.Part(id).Points[i].X, i, grid.Part()[i].Points[i] = i, at(id), at(x), Point{i, id}
	return id, i
}

//tealgo:method
func List(id, x, y uint64) Point {
	rows.Part(id).Points[1] = Point{at(x), at(y)}
	Emit(Moved{txn.Sender, Point{y, x}, x})
	Emit(Count{y})
	return rows.Part(id).Points[1]
}

//tealgo:clear
func Clear() bool { return true }
