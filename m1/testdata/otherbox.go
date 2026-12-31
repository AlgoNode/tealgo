// Package otherbox uses boxes of other applications. The tests deploy it
// several times under two creators, so it is the owner of the boxes, a member
// of the owner's family and a stranger.
//
//tealgo:app extra=1
package otherbox

type Row struct {
	Owner  address
	Amount uint64
	Open   bool
	Paid   bool
}

var rows = BoxMap[uint64, Row]("r")
var note = Box[string]("note")
var big = Box[[300]Row]("big")

// Other applications can keep something else under the names of rows.
var counts = BoxMap[uint64, uint64]("r")

//tealgo:bare create NoOp
//tealgo:bare call OptIn,DeleteApplication
func Idle() {}

// Born opens the boxes before anybody else can know the application.
//
//tealgo:method create NoOp
func Born(reads, family bool) {
	AppParamSet(AppForeignBoxReads, reads)
	AppParamSet(AppFamilyBoxAccess, family)
}

//tealgo:method
func Share(reads, family bool) {
	AppParamSet(AppForeignBoxReads, reads)
	AppParamSet(AppFamilyBoxAccess, family)
}

//tealgo:readonly
func Shared(vault uint64) (bool, bool, bool) {
	reads, found := AppParam(vault, AppForeignBoxReads)
	family, _ := AppParam(vault, AppFamilyBoxAccess)
	return found, reads, family
}

//tealgo:method
func MyRow(id uint64, row Row) { rows.Set(id, row) }

//tealgo:method
func SetRow(vault, id uint64, row Row) { rows.Other(vault).Set(id, row) }

//tealgo:method
func NewRow(vault, id uint64) bool { return rows.Other(vault).Create(id) }

//tealgo:method
func DropRow(vault, id uint64) bool { return rows.Other(vault).Delete(id) }

//tealgo:readonly
func GetRow(vault, id uint64) (bool, Row) {
	row, found := rows.Other(vault).Get(id)
	return found, row
}

//tealgo:readonly
func MustRow(vault, id uint64) Row { return rows.Other(vault).Must(id) }

//tealgo:readonly
func RowOr(vault, id uint64, row Row) Row { return rows.Other(vault).GetOr(id, row) }

//tealgo:readonly
func HasRow(vault, id uint64) bool { return rows.Other(vault).Exists(id) }

//tealgo:method
func Credit(vault, id, amount uint64) uint64 {
	amount = rows.Other(vault).Part(id).Amount + amount
	rows.Other(vault).Part(id).Amount = amount
	return amount
}

//tealgo:method
func Settle(vault, id uint64, paid bool) bool {
	rows.Other(vault).Part(id).Paid = paid
	return rows.Other(vault).Part(id).Open
}

//tealgo:readonly
func CountOr(vault, id, n uint64) uint64 { return counts.Other(vault).GetOr(id, n) }

//tealgo:method
func SetNote(vault uint64, text string) { note.Other(vault).Set(text) }

//tealgo:readonly
func NoteOr(vault uint64, text string) string { return note.Other(vault).GetOr(text) }

//tealgo:method
func NewBig(vault uint64) bool { return big.Other(vault).Create() }

//tealgo:method
func SetBig(vault, i uint64, row Row) { big.Other(vault).Part()[i] = row }

//tealgo:readonly
func BigAt(vault, i uint64) Row { return big.Other(vault).Part()[i] }

//tealgo:readonly
func RawGet(vault uint64, name bytes) (bytes, bool) {
	data, found := OtherBoxGet(vault, name)
	return data, found
}

//tealgo:readonly
func RawLen(vault uint64, name bytes) (uint64, bool) {
	n, found := OtherBoxLen(vault, name)
	return n, found
}

//tealgo:readonly
func RawExtract(vault uint64, name bytes, start, n uint64) bytes {
	return OtherBoxExtract(vault, name, start, n)
}

//tealgo:method
func RawCreate(vault uint64, name bytes, n uint64) bool { return OtherBoxCreate(vault, name, n) }

//tealgo:method
func RawDelete(vault uint64, name bytes) bool { return OtherBoxDelete(vault, name) }

//tealgo:method
func RawPut(vault uint64, name, data bytes) { OtherBoxPut(vault, name, data) }

//tealgo:method
func RawResize(vault uint64, name bytes, n uint64) { OtherBoxResize(vault, name, n) }

//tealgo:method
func RawReplace(vault uint64, name bytes, start uint64, data bytes) {
	OtherBoxReplace(vault, name, start, data)
}

//tealgo:method
func RawSplice(vault uint64, name bytes, start, n uint64, data bytes) {
	OtherBoxSplice(vault, name, start, n, data)
}

type Peer interface {
	Relay(vault, id uint64, steps, hops []uint64, at uint64)
}

// Relay does one step and passes the rest on to the next application.
//
//tealgo:method
func Relay(vault, id uint64, steps, hops []uint64, at uint64) {
	switch steps[at] {
	case 1:
		_ = rows.Other(vault).Part(id).Open
	case 2:
		rows.Other(vault).Part(id).Amount = at
	case 3:
		AppParamSet(AppFamilyBoxAccess, true)
	case 4:
		AppParamSet(AppFamilyBoxAccess, false)
	}
	if at < len(hops) {
		Peer{ApplicationID: hops[at], Fee: 0}.Relay(vault, id, steps, hops, at+1)
	}
}

// The ledger lets a clear program change the settings. The change stays only
// if the program approves.
//
//tealgo:clear
func Clear() bool {
	AppParamSet(AppForeignBoxReads, true)
	return txn.Sender == app.Creator
}
