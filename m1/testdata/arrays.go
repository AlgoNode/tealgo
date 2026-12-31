//tealgo:app global=0,1 extra=1
package arrays

type Row struct {
	Amount uint64
}

type Note struct {
	Open   bool
	Title  string
	Closed bool
	Data   bytes
	Owner  address
}

//tealgo:bare create NoOp
func Create() {}

//tealgo:bare call NoOp
func Lend() {}

// The specification's example. The caller keeps its own rows.
func scale(rows [4]Row, factor uint64) [4]Row {
	for i, row := range rows {
		rows[i].Amount = MulDiv(row.Amount, factor, 100)
	}
	return rows
}

//tealgo:readonly
func Scaled(rows [4]Row, factor uint64) ([4]Row, [4]Row) {
	out := scale(rows, factor)
	return rows, out
}

//tealgo:readonly
func Total(xs []uint64) uint64 {
	n := 0
	for i := range 20 {
		if i == len(xs) {
			return n
		}
		n += xs[i]
	}
	return n
}

// The loop reads the array as it was before the loop.
//
//tealgo:readonly
func Snapshot(xs [3]uint32) ([3]uint32, uint64, uint64) {
	sum, laps := 0, 0
	for _, x := range xs {
		xs[2] = 7
		sum += Narrow[uint64](x)
	}
	for i := range xs {
		laps += i
	}
	for i, _ := range xs {
		laps = laps + i + len(xs)
	}
	return xs, sum, laps
}

func note(n uint64) uint64 {
	Log(Itob(n))
	return n
}

// Indices run left to right, then the right side, then the write.
//
//tealgo:readonly
func Order(grid [2][3]uint8, i, j uint64) [2][3]uint8 {
	grid[note(i)][note(j)] = Narrow[uint8](note(9))
	return grid
}

//tealgo:method
func Keep(n Note) (Note, uint64) {
	GPut("n", Encode(n))
	back := Decode[Note](GMust[bytes]("n"))
	copied := back
	back.Title = AsString("new " + StringBytes(back.Title))
	back.Data = ""
	on := back.Open
	back.Open = true
	Assert(copied.Title == n.Title && copied.Data == n.Data && copied.Owner == n.Owner && copied.Open == on)
	return back, len(n.Data)
}

//tealgo:readonly
func Literals(on bool) ([]uint16, [2]bytes, [9]bool, []Row, []bool) {
	flags := [9]bool{true, on, false, true, true, false, false, true, on}
	return []uint16{1, 0xffff}, [2]bytes{"ab", ""}, flags, []Row{}, []bool{on, true}
}

// Two values of 2049 bytes each cannot share one aggregate.
//
//tealgo:readonly
func Large(n uint64) uint64 {
	pair := [2]bytes{ZeroBytes(n), ZeroBytes(n)}
	return len(Encode(pair))
}

//tealgo:readonly
func Utf8(b bytes) bool { return ValidUTF8(b) }

//tealgo:clear
func Clear() bool { return true }
