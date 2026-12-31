// Package others uses the state and the boxes of another application, which is
// embedded/peer.go here.
//
//tealgo:app extra=1
package others

type Row struct {
	Owner  address
	Amount uint64
	Open   bool
	Paid   bool
}

var rows = BoxMap[uint64, Row]("r")
var note = Box[string]("note")
var big = Box[[300]Row]("big")

//tealgo:bare create NoOp
func Create() {
	AppParamSet(AppForeignBoxReads, true)
	AppParamSet(AppFamilyBoxAccess, false)
}

//tealgo:readonly
func Shared(id uint64) (bool, bool, bool, bool, bool) {
	reads, found := AppParam(id, AppForeignBoxReads)
	family, _ := AppParam(id, AppFamilyBoxAccess)
	mine, _ := AppParam(app.ID, AppForeignBoxReads)
	members, _ := AppParam(app.ID, AppFamilyBoxAccess)
	return found, reads, family, mine, members
}

//tealgo:readonly
func Values(id uint64, who address) (uint64, bool, bytes, address, uint64, bytes, bool) {
	n, found := OtherGlobal[uint64](id, "n")
	b, _ := OtherGlobal[bytes](id, "b")
	a, _ := OtherGlobal[address](id, "a")
	mine, _ := OtherLocal[uint64](id, who, "n")
	text, known := OtherLocal[bytes](id, who, "b")
	return n, found, b, a, mine, text, known
}

//tealgo:readonly
func Cells(id uint64, who address) (uint64, bytes, [4]bool) {
	n, known := OtherGlobalRaw(id, "n")
	text, local := OtherLocalRaw(id, who, "b")
	_, found := OtherGlobalRaw(id, "none")
	return CellUint(n), CellBytes(text), [4]bool{known, local, found, OptedIn(who, id)}
}

//tealgo:readonly
func Read(vault, id uint64) (bool, Row, Row, bool, uint64, bool) {
	row, found := rows.Other(vault).Get(id)
	part := rows.Other(vault).Part(id).Amount
	open := rows.Other(vault).Part(id).Open
	return found, row, rows.Other(vault).GetOr(id+1, Row{Amount: 5}), rows.Other(vault).Exists(id + 1), part, open
}

//tealgo:readonly
func Must(vault, id uint64) Row { return rows.Other(vault).Must(id) }

//tealgo:method
func Write(vault, id uint64, row Row, text string) (bool, uint64, string, bool) {
	made := rows.Other(vault).Create(id)
	rows.Other(vault).Set(id, row)
	rows.Other(vault).Part(id).Amount += 7
	rows.Other(vault).Part(id).Paid = !row.Paid
	note.Other(vault).Set(text)
	return made, rows.Other(vault).Must(id).Amount, note.Other(vault).GetOr("none"), rows.Other(vault).Delete(id)
}

//tealgo:method
func Large(vault, at uint64, row Row) Row {
	_ = big.Other(vault).Create()
	big.Other(vault).Part()[at] = row
	return big.Other(vault).Part()[at]
}

//tealgo:method
func Plain(vault uint64, name bytes) (bool, bytes, uint64, bytes, bool, bool) {
	made := OtherBoxCreate(vault, name, 6)
	OtherBoxPut(vault, name, "abcdef")
	OtherBoxReplace(vault, name, 1, "XY")
	OtherBoxSplice(vault, name, 0, 2, "0")
	part := OtherBoxExtract(vault, name, 0, 3)
	OtherBoxResize(vault, name, 9)
	n, _ := OtherBoxLen(vault, name)
	data, _ := OtherBoxGet(vault, name)
	gone := OtherBoxDelete(vault, name)
	_, found := OtherBoxLen(vault, name)
	return made, part, n, data, gone, found
}

// The ledger lets a clear program change the settings.
//
//tealgo:clear
func Clear() bool {
	AppParamSet(AppForeignBoxReads, false)
	return true
}
