//tealgo:app global=8,8
package values

//tealgo:create
func Create() {}

//tealgo:method
func Word(op, a, b uint64) uint64 {
	switch op {
	case 0:
		return a + b
	case 1:
		return a - b
	case 2:
		return a * b
	case 3:
		return a / b
	case 4:
		return a % b
	case 5:
		return a & b
	case 6:
		return a | b
	case 7:
		return a ^ b
	case 8:
		return a << b
	case 9:
		return a >> b
	case 10:
		return ^a
	case 11:
		return flag(a < b) | flag(a <= b)<<1 | flag(a > b)<<2 | flag(a >= b)<<3 | flag(a == b)<<4 | flag(a != b)<<5
	case 12:
		_ = a / b
		return 12
	default:
		Reject()
	}
}

func flag(on bool) uint64 {
	if on {
		return 1
	}
	return 0
}

func mark(n uint64, on bool) bool {
	Log(Itob(n))
	return on
}

//tealgo:method
func Order(a, b, c bool) (bool, bool, uint64, bool) {
	x := mark(1, a) && (mark(2, b) || mark(3, c))
	y := true
	if !(mark(4, a) || !mark(5, b)) && mark(6, c) {
		y = false
	} else if mark(7, y) && !mark(8, x) {
		Assert(mark(9, a) && mark(10, true), "both")
	}
	return x, y, 5, !x
}

func sum(a, b, c uint64) uint64 {
	t := a*100 + b*10
	return t + c
}

func twice(x uint64) (uint64, uint64) {
	return x, x + x
}

func swapped(a, b uint64) (uint64, uint64) {
	a, b = b, a
	return a, b
}

//tealgo:method
func Nested(a, b, c uint64) (uint64, uint64) {
	d, e := twice(c)
	f, a := swapped(a, b)
	return sum(sum(a, b, c), a-sum(0, 0, d-c), sum(c, b, a)+e), sum(f, sum(f, e, d), f)
}

//tealgo:method
func Text(data bytes, at, n uint64) bytes {
	part := Extract(data, at, n)
	again := Replace(data, at, part)
	Assert(again == data)
	Assert(len(part) == n)
	return part + Itob(len(data)) + Itob(ByteAt(data, at)) + Itob(Btoi(Extract(data, 0, 8)))
}

func shout(tag bytes, v uint64) uint64 {
	Log(tag)
	return v
}

//tealgo:method
func Store(kind uint64, wide bytes) {
	switch kind {
	case 0:
		GPut("k", shout("v", 77))
	case 1:
		GPut("k", wide)
	default:
		GDelete("k")
	}
}

//tealgo:readonly
func Load(form uint64) bytes {
	switch form {
	case 0:
		return Itob(GMust[uint64]("k"))
	case 1:
		return GMust[bytes]("k")
	case 2:
		return AddressBytes(GMust[address]("k"))
	case 3:
		n, ok := GLookup[uint64]("k")
		return Itob(n) + Itob(flag(ok))
	case 4:
		b, ok := GLookup[bytes]("k")
		return b + Itob(flag(ok))
	case 5:
		a, ok := GLookup[address]("k")
		return AddressBytes(a) + Itob(flag(ok))
	case 6:
		return Itob(GGetOr[uint64]("k", shout("f", 9)))
	case 7:
		return GGetOr[bytes]("k", "none")
	case 8:
		return AddressBytes(GGetOr[address]("k", app.Address))
	case 9:
		c, ok := GRaw("k")
		return Itob(flag(ok)) + CellBytes(c)
	case 10:
		c, _ := GRaw("k")
		return Itob(CellUint(c))
	default:
		_, _ = GRaw("k")
		return Itob(flag(GExists("k")))
	}
}

//tealgo:readonly
func Context() (address, address, address, uint64, uint64, uint64, uint64) {
	Assert(app.ID == txn.ApplicationID)
	Assert(app.CallerID == 0 && global.LatestTimestamp == global.LatestTimestamp)
	return txn.Sender, app.Creator, app.Address, global.Round, global.GroupSize, txn.GroupIndex, txn.NumAppArgs
}

//tealgo:clear
func Clear() bool { return false }
