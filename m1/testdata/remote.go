// Package remote calls other applications through declared interfaces. The
// tests deploy it twice, so it is also the called application.
//
//tealgo:app extra=3
package remote

type Row struct {
	ID   uint32
	On   bool
	Note string
}

type Peer interface {
	Sum(a, b uint64) uint64
	Quote(n uint64) (uint64, string, bool)
	Put(row Row, rows []Row, key [4]byte) (Row, []Row)
	Note(string)
	Flip(bool) bool
	Deposit(memo string, first pay, coin uint64, second txn) uint64
	Lookup(who account, coin asset, other account, target application) (address, uint64, address, uint64)
	Many(a, b, c, d, e, f, g, h, i, j, k, l uint64, m uint16, who account, row Row, other account, on, off bool, target application) (uint64, address, Row, address, bool, bool, uint64)
}

// Odd is a hand-written program whose answer follows its argument.
type Odd interface {
	Number(mode uint64) uint64
	Words(mode uint64) string
	Pair(mode uint64) (uint64, bool)
	None(mode uint64)
}

// Child is created, changed and deleted by this contract.
type Child interface {
	Start(n uint64) uint64
	Next()
}

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

//tealgo:method
func Sum(a, b uint64) uint64 { return a + b }

//tealgo:method
func Quote(n uint64) (uint64, string, bool) { return 2 * n, AsString("quoted"), n > 5 }

//tealgo:method
func Put(row Row, rows []Row, key [4]byte) (Row, []Row) {
	Log(Encode(key))
	row.Note = AsString(StringBytes(row.Note) + "!")
	return row, rows
}

//tealgo:method
func Note(text string) { Log(StringBytes(text)) }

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

//tealgo:method
func Many(a, b, c, d, e, f, g, h, i, j, k, l uint64, m uint16, who account, row Row, other account, on, off bool, target application) (uint64, address, Row, address, bool, bool, uint64) {
	return a + b + c + d + e + f + g + h + i + j + k + l + Narrow[uint64](m), Account(who), row, Account(other), on, off, ApplicationID(target)
}

// The methods below are the callers.
//
//tealgo:method
func AskSum(id, a, b, fee uint64) uint64 {
	return Peer{ApplicationID: id, Fee: fee}.Sum(a, b)
}

// AskTwice pays the default fee and uses both results in one expression.
//
//tealgo:method
func AskTwice(id, a, b uint64) uint64 {
	return Peer{ApplicationID: id, Fee: itxn.DefaultFee()}.Sum(a, b) * Peer{Fee: itxn.DefaultFee(), ApplicationID: id}.Sum(b, 1)
}

//tealgo:method
func AskQuote(id, n uint64) (bool, string, uint64) {
	double, text, big := Peer{ApplicationID: id, Fee: 0}.Quote(n)
	if (Peer{ApplicationID: id, Fee: 0}.Flip(big)) {
		Log("small")
	}
	return big, text, double
}

//tealgo:method
func AskPut(id uint64, row Row, rows []Row) (Row, []Row) {
	return Peer{ApplicationID: id, Fee: 0}.Put(row, rows, [4]byte{1, 2, 3, 4})
}

func tell(id uint64, text string) { Peer{ApplicationID: id, Fee: 0, Note: "told"}.Note(text) }

//tealgo:method
func AskNote(id uint64, text string) { tell(id, text) }

func mark(n uint64) uint64 {
	Log(Itob(n))
	return n
}

// AskDeposit logs each operand before its step, transactions first.
//
//tealgo:method
func AskDeposit(id, coin, amount uint64, memo string) (uint64, uint64) {
	paid := Peer{Fee: mark(3), ApplicationID: id}.Deposit(memo, itxn.Payment{Receiver: appAddressOf(id), Amount: amount + mark(1), Fee: 0}, coin, itxn.AssetTransfer{Asset: coin, Receiver: app.Address, Amount: mark(0), Fee: 0})
	return paid, InnerField(0, Amount) + InnerField(2, NumAppArgs)
}

// appAddressOf is the account of an application.
func appAddressOf(id uint64) address {
	return AsAddress(Hash(sha512_256, "appID"+Itob(id)))
}

// AskLookup adds references of its own in front of those of the arguments.
//
//tealgo:method
func AskLookup(id uint64, who, other address, coin uint64, extra bool) (address, uint64, address, uint64) {
	if extra {
		return Peer{ApplicationID: id, Accounts: []address{other, app.Address}, Assets: []uint64{coin}, Applications: []uint64{}, Fee: 0}.Lookup(who, coin, other, id)
	}
	return Peer{ApplicationID: id, Fee: 0}.Lookup(who, coin, other, id)
}

//tealgo:method
func AskMany(id, n uint64, who address, row Row, other address) (uint64, address, Row, address, bool, bool, uint64) {
	return Peer{ApplicationID: id, Fee: 0}.Many(n, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, who, row, other, n > 5, n < 5, id)
}

//tealgo:method
func Number(id, mode uint64) uint64 { return Odd{ApplicationID: id, Fee: 0}.Number(mode) }

//tealgo:method
func Words(id, mode uint64) string { return Odd{ApplicationID: id, Fee: 0}.Words(mode) }

//tealgo:method
func Pair(id, mode uint64) (uint64, bool) {
	return Odd{ApplicationID: id, Fee: 0}.Pair(mode)
}

//tealgo:method
func None(id, mode uint64) { Odd{ApplicationID: id, Fee: 0}.None(mode) }

//tealgo:method
func Spawn(approval, exit bytes, n uint64) (uint64, uint64) {
	got := Child{ApprovalProgramPages: []bytes{Extract(approval, 0, 3), Extract(approval, 3, len(approval)-3)}, ClearStateProgram: exit, GlobalNumUint: 1, Fee: 0}.Start(n)
	return InnerField(0, CreatedApplicationID), got
}

//tealgo:method
func Update(id uint64, approval, exit bytes) {
	Child{ApplicationID: id, OnCompletion: 4, ApprovalProgram: approval, ClearStateProgram: exit, RejectVersion: 1, Fee: 0}.Next()
}

//tealgo:method
func Change(id, action uint64) {
	Child{ApplicationID: id, OnCompletion: action, Fee: 0}.Next()
}

//tealgo:clear
func Clear() bool { return true }
