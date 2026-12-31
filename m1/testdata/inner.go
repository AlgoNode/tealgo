// Package inner builds inner groups of every kind and reads their results.
//
//tealgo:app extra=1
package inner

var kids = Global[uint64]("kids")
var note = Global[bytes]("note")

const prefix bytes = "\x15\x1f\x7c\x75"

//tealgo:bare create NoOp
//tealgo:bare call OptIn,NoOp
func Start() {}

func mark(n uint64) uint64 {
	Log(Itob(n))
	return n
}

// strict decodes the result that a called method must have logged last.
func strict(log bytes) uint64 {
	Assert(Extract(log, 0, 4) == prefix, "no result")
	return Decode[uint64](Extract(log, 4, len(log)-4))
}

func payAndTransfer(who address, amount, id uint64) {
	itxn.Submit(
		itxn.Payment{Receiver: who, Amount: amount, Fee: 0},
		itxn.AssetTransfer{Asset: id, Receiver: who, Amount: 1, Fee: 0},
	)
}

//tealgo:method
func Both(who address, amount, id uint64) { payAndTransfer(who, amount, id) }

//tealgo:method
func Join(id uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: itxn.DefaultFee()})
}

//tealgo:method
func Mint(name string, total uint64) uint64 {
	InnerBegin(acfg)
	InnerSet(ConfigAssetTotal, total)
	InnerSet(ConfigAssetName, StringBytes(name))
	InnerSet(ConfigAssetManager, app.Address)
	InnerSet(ConfigAssetFreeze, app.Address)
	InnerSet(ConfigAssetClawback, app.Address)
	InnerFee(0)
	InnerSubmit()
	return InnerField(0, CreatedAssetID)
}

// Manage gives the asset another manager, or destroys it.
//
//tealgo:method
func Manage(id uint64, next address, destroy bool) {
	InnerBegin(acfg)
	InnerSet(ConfigAsset, id)
	InnerFee(0)
	if destroy {
		InnerNext(pay)
		InnerFee(0)
	} else {
		InnerSet(ConfigAssetManager, next)
	}
	InnerSubmit()
}

//tealgo:method
func Freeze(id uint64, who address, on bool) {
	InnerBegin(afrz)
	InnerSet(FreezeAsset, id)
	InnerSet(FreezeAssetAccount, who)
	InnerSet(FreezeAssetFrozen, on)
	InnerFee(0)
	InnerSubmit()
}

// Deploy creates an application whose approval code is followed by filler, as
// a program beyond one byte string. Every page is one append.
//
//tealgo:method
func Deploy(approval, exit bytes, filler, arg uint64) uint64 {
	InnerBegin(appl)
	InnerSet(ApprovalProgram, approval)
	InnerSet(ClearStateProgram, exit)
	InnerSet(GlobalNumUint, 2)
	InnerSet(ExtraProgramPages, 3)
	InnerAppend(ApplicationArgs, Itob(arg))
	for i := range 3 {
		if i < filler {
			InnerAppend(ApprovalProgramPages, ZeroBytes(2000))
		}
	}
	InnerFee(0)
	InnerSubmit()
	child := InnerField(0, CreatedApplicationID)
	kids = kids.GetOr(0) + 1
	Assert(InnerField(0, NumLogs) == InnerField(0, NumAppArgs), "one log")
	note = InnerElement(0, Logs, 0) + InnerField(0, LastLog)
	return child
}

// Update calls the child with an action and maybe a new program.
//
//tealgo:method
func Update(id, action uint64, approval, exit bytes) {
	InnerBegin(appl)
	InnerSet(ApplicationID, id)
	InnerSet(OnCompletion, action)
	InnerFee(0)
	if action == 4 {
		InnerSet(ApprovalProgram, approval)
		InnerSet(ClearStateProgram, exit)
	}
	InnerSubmit()
}

// Call passes arguments and references on and decodes a strict result.
//
//tealgo:method
func Call(id uint64, args []bytes, who address) uint64 {
	InnerBegin(appl)
	InnerSet(ApplicationID, id)
	InnerAppend(Accounts, who)
	InnerAppend(Applications, id)
	for i := 0; i < 16; i++ {
		if i < len(args) {
			InnerAppend(ApplicationArgs, args[i])
		}
	}
	InnerFee(0)
	InnerSubmit()
	Assert(InnerElement(0, Accounts, 1) == who, "constant index")
	Assert(InnerElement(0, Accounts, InnerField(0, NumAccounts)) == who, "computed index")
	return strict(InnerField(0, LastLog))
}

// Dive goes down a chain of copies and counts them on the way back.
//
//tealgo:method
func Dive(ids [9]uint64, at, end uint64) uint64 {
	if at == end {
		return 0
	}
	InnerBegin(appl)
	InnerSet(ApplicationID, ids[at])
	InnerAppend(ApplicationArgs, Selector("dive(uint64[9],uint64,uint64)uint64"))
	InnerAppend(ApplicationArgs, Encode(ids))
	InnerAppend(ApplicationArgs, Itob(at+1))
	InnerAppend(ApplicationArgs, Itob(end))
	InnerFee(0)
	InnerSubmit()
	return strict(InnerField(0, LastLog)) + 1
}

// Fees sends two payments. The first one has a chosen or a default fee.
//
//tealgo:method
func Fees(who address, chosen bool, fee uint64) (uint64, uint64) {
	InnerBegin(pay)
	InnerSet(Receiver, who)
	if chosen {
		InnerFee(fee)
	} else {
		InnerDefaultFee()
	}
	InnerNext(pay)
	InnerDefaultFee()
	InnerSet(Receiver, who)
	InnerSubmit()
	return InnerField(0, Fee), InnerField(1, Fee)
}

// Spread pays every nonzero amount in one group behind a fixed member. It
// needs at least that member to be complete before the loop.
//
//tealgo:method
func Spread(who address, amounts [4]uint64, stop uint64) (uint64, uint64) {
	InnerBegin(pay)
	InnerSet(Receiver, who)
	InnerSet(Amount, 1)
	InnerFee(0)
	for i, amount := range amounts {
		if i == stop {
			break
		}
		if amount == 0 {
			continue
		}
		InnerNext(pay)
		InnerSet(Receiver, who)
		InnerSet(Amount, amount)
		InnerFee(0)
	}
	InnerSubmit()
	first := InnerField(0, Amount)
	for i := range 2 {
		InnerBegin(pay)
		InnerSet(Receiver, who)
		InnerSet(Amount, i+7)
		InnerFee(0)
		InnerSubmit()
	}
	return first, InnerField(0, Amount)
}

// Crowd adds n members to the first one. A group holds 16.
//
//tealgo:method
func Crowd(n uint64) {
	InnerBegin(pay)
	InnerFee(0)
	for i := range 20 {
		if i < n {
			InnerNext(pay)
			InnerFee(0)
		}
	}
	InnerSubmit()
}

// Fixed knows without a check that the last member exists.
//
//tealgo:method
func Fixed(who address) uint64 {
	InnerBegin(pay)
	InnerFee(0)
	for i := range 3 {
		for j := range 2 {
			InnerNext(pay)
			InnerSet(Receiver, who)
			InnerSet(Amount, i*10+j)
			InnerFee(0)
		}
	}
	InnerSubmit()
	return InnerField(6, Amount)
}

// Either picks the kind of the first member and then adds one more.
//
//tealgo:method
func Either(kind, id uint64, who address) bytes {
	switch kind {
	case 1:
		InnerBegin(pay)
		InnerSet(Receiver, who)
		InnerFee(0)
	case 4:
		InnerBegin(axfer)
		InnerSet(XferAsset, id)
		InnerSet(AssetReceiver, who)
		InnerSet(AssetAmount, 2)
		InnerFee(0)
	default:
		Reject()
	}
	if kind == id {
		InnerNext(pay)
		InnerFee(0)
		Trap()
	}
	InnerNext(keyreg)
	InnerFee(0)
	InnerSubmit()
	return InnerField(0, Type) + InnerField(1, Type)
}

// Order logs each operand before its step can fail.
//
//tealgo:method
func Order(who address, late bool) {
	if late {
		itxn.Submit(itxn.Payment{Fee: mark(0), Amount: mark(1), Receiver: who, Note: Itob(mark(2))})
		return
	}
	InnerBegin(axfer)
	InnerSet(AssetAmount, mark(3))
	InnerSet(XferAsset, mark(4))
	InnerSet(AssetReceiver, who)
	InnerFee(mark(5))
	InnerSubmit()
}

// Chain sends good payments and then one that nobody can afford.
//
//tealgo:method
func Chain(who address, last uint64) {
	kids = 99
	itxn.Submit(itxn.Payment{Receiver: who, Amount: 5, Fee: 0})
	itxn.Submit(itxn.Payment{Receiver: who, Amount: 6, Fee: 0}, itxn.Payment{Receiver: who, Amount: last, Fee: 0})
}

// Quit drops an open group by rejecting the call.
//
//tealgo:method
func Quit(on bool) {
	InnerBegin(pay)
	InnerFee(0)
	if on {
		Reject()
	}
	InnerSubmit()
}

//tealgo:clear
func Clear() bool { return true }
