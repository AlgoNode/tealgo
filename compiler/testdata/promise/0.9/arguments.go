// Package arguments takes every kind of argument: checked and raw ones, more
// than have a place of their own, references, and transactions of each type. A
// call that fits no route fails.
//
//tealgo:app extra=3 miss=trap action=trap
package arguments

type Pair struct {
	Name string
	On   bool
}

//tealgo:bare create NoOp
func Create() {}

// RawAll returns each argument as it came.
//
//tealgo:method
func RawAll(a Raw[uint64], b Raw[Pair], c Raw[account], d uint8) (bytes, bytes, bytes, uint64) {
	return RawBytes(a), RawBytes(b), RawBytes(c), Btoi(RawBytes(a)) + uint64(d)
}

// Unchecked promises two numbers and returns what it is given.
//
//tealgo:method
func Unchecked(payload Raw[bytes]) Raw[[2]uint64] {
	Log("before")
	return RawResult[[2]uint64](RawBytes(payload))
}

//tealgo:method
func Fifteen(a, b, c, d, e, f, g, h, i, j, k, l, m, n uint64, o Raw[bool]) (uint64, bytes) {
	return a + b + c + d + e + f + g + h + i + j + k + l + m + n, RawBytes(o)
}

// Sixteen has the smallest shared argument.
//
//tealgo:method
func Sixteen(a, b, c, d, e, f, g, h, i, j, k, l, m, n uint64, o string, p bool) (string, bool) {
	return o, p && a+b+c+d+e+f+g+h+i+j+k+l+m+n == 105
}

// Many shares the last argument from the fifteenth parameter on.
//
//tealgo:method
func Many(a, b, c, d, e, f, g, h, i, j, k, l, m uint64, n uint8, o string, p Pair, q bool, r bool) (uint64, string, Pair, bool, bool) {
	return a + b + c + d + e + f + g + h + i + j + k + l + m + uint64(n), o, p, q, r
}

// Mixed has references in the shared argument and transactions between the
// others, which take no place.
//
//tealgo:method
func Mixed(paid pay, a, b, c, d, e, f, g, h, i, j, k, l, m uint64, any txn, n, o account, p bool, q application, r asset) (uint64, address, address, bool, uint64, uint64) {
	Assert(paid.Receiver == app.Address && any.Sender == txn.Sender, "receiver")
	return paid.Amount + a + b + c + d + e + f + g + h + i + j + k + l + m, Account(n), Account(o), p, ApplicationID(q), AssetID(r)
}

//tealgo:readonly
func Refs(who account, what application, coin asset) (address, uint64, uint64) {
	return Account(who), ApplicationID(what), AssetID(coin)
}

//tealgo:readonly
func OnPay(t pay) uint64 { return t.Amount }

//tealgo:readonly
func OnAxfer(t axfer) uint64 { return t.AssetAmount }

//tealgo:readonly
func OnAppl(t appl) uint64 { return t.NumAppArgs }

//tealgo:readonly
func OnAcfg(t acfg) uint64 { return t.ConfigAssetTotal }

//tealgo:readonly
func OnAfrz(t afrz) bool { return t.FreezeAssetFrozen }

//tealgo:readonly
func OnKeyreg(t keyreg) bool { return t.Nonparticipation }

// Shapes returns what it decoded from each kind of value.
//
//tealgo:readonly
func Shapes(flags [9]bool, rows []Pair, grid [2][3]uint16, words []string, key [4]byte, who address, wide uint512) ([]bool, uint64, string, uint16, [4]byte, address, uint512) {
	on := []bool{}
	for _, f := range flags {
		on = append(on, !f)
	}
	return on, len(rows), rows[1].Name + words[0], grid[1][2], key, who, wide
}

//tealgo:clear
func Clear() bool { return true }
