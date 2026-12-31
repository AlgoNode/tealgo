//tealgo:app extra=1
package raw

type Pair struct {
	Name string
	On   bool
}

//tealgo:bare create NoOp
func Create() {}

// Raw inputs keep every byte that the caller sent.
//
//tealgo:method
func BytesOf(a Raw[uint64], b Raw[Pair], c Raw[account], d uint8) (bytes, bytes, bytes, uint64) {
	return RawBytes(a), RawBytes(b), RawBytes(c), Btoi(RawBytes(a)) + Narrow[uint64](d)
}

//tealgo:method
func Unchecked(payload Raw[bytes]) Raw[[2]uint64] {
	Log("before")
	if len(RawBytes(payload)) == 0 {
		return RawResult[[2]uint64](Itob(1))
	}
	return RawResult[[2]uint64](RawBytes(payload))
}

// Sixteen or more arguments share the last slot from the fifteenth on.
//
//tealgo:method
func Sixteen(a, b, c, d, e, f, g, h, i, j, k, l, m, n uint64, o, p bool) (uint64, bool, bool) {
	return a + b + c + d + e + f + g + h + i + j + k + l + m + n, o, p
}

//tealgo:method
func Many(a, b, c, d, e, f, g, h, i, j, k, l, m uint64, n uint8, o string, p Pair, q uint16) (uint64, string, Pair, uint16) {
	return a + b + c + d + e + f + g + h + i + j + k + l + m + Narrow[uint64](n), o, p, q
}

//tealgo:method
func Fifteen(a, b, c, d, e, f, g, h, i, j, k, l, m, n uint64, o Raw[bool]) (uint64, bytes) {
	return a + b + c + d + e + f + g + h + i + j + k + l + m + n, RawBytes(o)
}

type transaction struct {
	Paid uint64
	To   address
}

// Transactions take no slot. References in the last slot are still positions.
//
//tealgo:method
func Mixed(p pay, a, b, c, d, e, f, g, h, i, j, k, l, m uint64, q appl, n, o account, r bool, s application) (transaction, address, bool, uint64) {
	return transaction{Paid: p.Amount + a + b + c + d + e + f + g + h + i + j + k + l + m, To: Account(n)}, Account(o), r && q.ApplicationID == ApplicationID(s), ApplicationID(s)
}

//tealgo:clear
func Clear() bool { return true }
