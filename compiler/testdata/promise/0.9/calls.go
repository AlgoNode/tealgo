// Package calls uses the methods of other applications by an interface. Those
// are embedded/peer.go and embedded/counter.go.
//
//tealgo:app extra=3
package calls

var counter = Program("compiler/testdata/promise/0.9/embedded/counter.go", Template("STEP", 2), Template("LABEL", "calls"))

type Mark struct {
	ID   uint32
	On   bool
	Note string
}

type Peer interface {
	Sum(x, y uint64) uint64
	Quote(n uint64) (uint64, string, bool)
	Put(row Mark, list []Mark, key [4]byte) (Mark, []Mark)
	Note(string)
	Flip(bool) bool
	Deposit(memo string, first pay, coin uint64, second txn) uint64
	Lookup(who account, coin asset, other account, target application) (address, uint64, address, uint64)
	Hold(config acfg, freeze afrz, keys keyreg, call appl) uint64
	Silly(mode uint64) uint64
	Full(a, b, c, d, e, f, g, h, i, j, k, l, m, n uint64, o string) (string, uint64)
	Wide(a, b, c, d, e, f, g, h, i, j, k, l, m, n uint64, o string, p bool, q uint64) (string, bool, uint64)
}

type Counter interface {
	Create(start uint64) uint64
	Add(n uint64) uint64
	Update()
	Remove() uint64
}

//tealgo:bare create NoOp
func Create() {}

func mark(n uint64) uint64 {
	Log(Itob(n))
	return n
}

//tealgo:method
func AskSum(id, x, y uint64) uint64 {
	return Peer{ApplicationID: id, Fee: 0}.Sum(x, y) * Peer{Fee: itxn.DefaultFee(), ApplicationID: id}.Sum(y, 1)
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
func AskPut(id uint64, row Mark, list []Mark) (Mark, []Mark) {
	return Peer{ApplicationID: id, Fee: 0}.Put(row, list, [4]byte{1, 2, 3, 4})
}

//tealgo:method
func AskNote(id uint64, text string) {
	Peer{ApplicationID: id, Fee: 0, Note: "told", RejectVersion: 9}.Note(text)
}

// AskDeposit logs each operand before its step, transactions first.
//
//tealgo:method
func AskDeposit(id, coin, amount uint64, memo string) (uint64, uint64) {
	to, _ := AppParam(id, AppAddress)
	paid := Peer{Fee: mark(0), ApplicationID: id}.Deposit(memo, itxn.Payment{Receiver: to, Amount: amount + mark(1), Fee: 0}, coin,
		itxn.AssetTransfer{Asset: coin, Receiver: app.Address, Amount: 0, Fee: mark(0)})
	return paid, InnerField(0, Amount) + InnerField(2, NumAppArgs)
}

// AskLookup adds references of its own in front of those of the arguments.
//
//tealgo:method
func AskLookup(id uint64, who, other address, coin uint64) (address, uint64, address, uint64) {
	return Peer{ApplicationID: id, Accounts: []address{other, app.Address}, Assets: []uint64{coin}, Applications: []uint64{}, Fee: 0}.Lookup(who, coin, other, id)
}

// AskHold sends the transactions that a literal cannot make as explicit ones.
//
//tealgo:method
func AskHold(id, coin uint64, who address) uint64 {
	InnerBegin(acfg)
	InnerSet(ConfigAssetTotal, 5)
	InnerFee(0)
	InnerNext(afrz)
	InnerSet(FreezeAsset, coin)
	InnerSet(FreezeAssetAccount, who)
	InnerSet(FreezeAssetFrozen, false)
	InnerFee(0)
	InnerNext(keyreg)
	InnerFee(0)
	InnerNext(appl)
	InnerSet(ApplicationID, id)
	InnerFee(0)
	InnerNext(appl)
	InnerSet(ApplicationID, id)
	InnerAppend(ApplicationArgs, Selector(Peer.Hold))
	InnerFee(0)
	InnerSubmit()
	return DecodeLog[uint64](InnerField(4, LastLog))
}

// AskWide calls a method with 15 arguments and one with more, which share the last.
//
//tealgo:method
func AskWide(id, n uint64, text string, on bool) (string, uint64, string, bool, uint64) {
	a, b := Peer{ApplicationID: id, Fee: 0}.Full(n, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, text)
	c, d, e := Peer{ApplicationID: id, Fee: 0}.Wide(n, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, text, on, 17)
	return a, b, c, d, e
}

// AskSilly takes only an answer of the right form.
//
//tealgo:method
func AskSilly(id, mode uint64) uint64 { return Peer{ApplicationID: id, Fee: 0}.Silly(mode) }

// Life creates an application, uses, updates and deletes it.
//
//tealgo:method
func Life(start uint64) (uint64, uint64, uint64) {
	first := Counter{Program: counter, Fee: 0}.Create(start)
	id := InnerField(0, CreatedApplicationID)
	Assert(Counter{ApplicationID: id, Fee: 0}.Add(3) == start+6, "add")
	approval, _ := AppParam(id, AppApprovalProgram)
	exit, _ := AppParam(id, AppClearStateProgram)
	Assert(approval == counter.Approval() && exit == counter.Clear(), "programs")
	Counter{ApplicationID: id, OnCompletion: 4, Program: counter, ExtraProgramPages: 3, GlobalNumUint: 4, GlobalNumByteSlice: 2, Fee: 0}.Update()
	return id, first, Counter{ApplicationID: id, OnCompletion: 5, Fee: 0}.Remove()
}

//tealgo:readonly
func Digest() bool {
	approval, exit := counter.Approval(), counter.Clear()
	return len(approval) > 100 && len(exit) > 1 && Hash(sha256, approval) != Hash(sha256, exit)
}

//tealgo:clear
func Clear() bool { return true }
