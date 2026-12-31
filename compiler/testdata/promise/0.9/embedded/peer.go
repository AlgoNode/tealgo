// Package peer is another application for the entries: it has state to read,
// lets others use its boxes and answers calls.
//
//tealgo:app global=1,2 local=1,1 extra=1
package peer

type Row struct {
	Owner  address
	Amount uint64
	Open   bool
	Paid   bool
}

type Mark struct {
	ID   uint32
	On   bool
	Note string
}

var n = Global[uint64]("n")
var b = Global[bytes]("b")
var a = Global[address]("a")
var mine = Local[uint64]("n")
var text = Local[bytes]("b")
var rows = BoxMap[uint64, Row]("r")

//tealgo:bare create NoOp
func Create() {
	n = 11
	b = "abc"
	a = txn.Sender
}

//tealgo:bare call OptIn
func Join() {
	mine = 12
	text = "def"
}

//tealgo:method
func Share(reads, family bool) {
	AppParamSet(AppForeignBoxReads, reads)
	AppParamSet(AppFamilyBoxAccess, family)
}

//tealgo:method
func Keep(id uint64, row Row) { rows[id] = row }

//tealgo:method
func Sum(x, y uint64) uint64 { return x + y }

//tealgo:method
func Quote(x uint64) (uint64, string, bool) { return 2 * x, AsString("quoted"), x > 5 }

//tealgo:method
func Put(row Mark, list []Mark, key [4]byte) (Mark, []Mark) {
	Log(Encode(key))
	row.Note += AsString("!")
	return row, list
}

//tealgo:method
func Note(x string) { Log(StringBytes(x)) }

//tealgo:method
func Flip(on bool) bool { return !on }

//tealgo:method
func Deposit(memo string, first pay, coin uint64, second txn) uint64 {
	Log(StringBytes(memo))
	Assert(first.Receiver == app.Address && second.XferAsset == coin, "deposit")
	return first.Amount
}

//tealgo:method
func Lookup(who account, coin asset, other account, target application) (address, uint64, address, uint64) {
	return Account(who), AssetID(coin), Account(other), ApplicationID(target)
}

// Full has as many arguments as fit without a shared one.
//
//tealgo:method
func Full(x1, x2, x3, x4, x5, x6, x7, x8, x9, x10, x11, x12, x13, x14 uint64, o string) (string, uint64) {
	return o, x1 + 100*x14
}

// Wide packs its last three arguments into one.
//
//tealgo:method
func Wide(x1, x2, x3, x4, x5, x6, x7, x8, x9, x10, x11, x12, x13, x14 uint64, o string, p bool, q uint64) (string, bool, uint64) {
	return o, p, x1 + 100*x14 + q
}

// Hold is an optional receipt of all other transactions.
//
//tealgo:method
func Hold(config acfg, freeze afrz, keys keyreg, call appl) uint64 {
	Assert(freeze.FreezeAsset != 0, "asset")
	return config.ConfigAssetTotal*100 + keys.TypeEnum*10 + call.NumAppArgs
}

// Carry takes what does not fit into the arguments of another call.
//
//tealgo:method trailing=ignore
func Carry() {}

// Silly answers with something else than it promises.
//
//tealgo:method
func Silly(mode uint64) Raw[uint64] {
	if mode == 1 {
		return RawResult[uint64]("short")
	}
	return RawResult[uint64](Itob(mode))
}

// Any takes the raw arguments of others.
//
//tealgo:bare call NoOp
func Any() {}

//tealgo:bare call CloseOut
func Leave() {}

//tealgo:clear
func Clear() bool { return true }
