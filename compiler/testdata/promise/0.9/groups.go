// Package groups builds inner groups field by field and reads their results. It
// raises its budget by inner calls too.
//
//tealgo:app extra=3
package groups

const small bytes = "\x0a\x81\x01"

//tealgo:bare create NoOp
//tealgo:bare call NoOp
func Idle() {}

func mark(n uint64) uint64 {
	Log(Itob(n))
	return n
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

//tealgo:method
func Freeze(id uint64, who address, on bool) {
	InnerBegin(afrz)
	InnerSet(FreezeAsset, id)
	InnerSet(FreezeAssetAccount, who)
	InnerSet(FreezeAssetFrozen, on)
	InnerFee(0)
	InnerSubmit()
}

// Take moves units of others, for which the application is the clawback address.
//
//tealgo:method
func Take(id uint64, from, to address, n uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, AssetSender: from, Receiver: to, Amount: mark(n), Fee: 0, Note: "taken"})
}

//tealgo:method
func Close(id uint64, to address) {
	itxn.Submit(
		itxn.AssetTransfer{Asset: id, Receiver: to, Amount: 0, AssetCloseTo: to, Fee: 0},
		itxn.Payment{Receiver: to, Amount: 1, Fee: 0},
	)
}

// Deploy creates an application from pages and reads its logs.
//
//tealgo:method
func Deploy(approval, exit bytes, arg uint64) (uint64, uint64) {
	InnerBegin(appl)
	InnerSet(OnCompletion, 1)
	InnerAppend(ApprovalProgramPages, approval[:2])
	InnerAppend(ApprovalProgramPages, approval[2:])
	InnerAppend(ClearStateProgramPages, exit)
	InnerSet(GlobalNumUint, 2)
	InnerSet(GlobalNumByteSlice, 1)
	InnerSet(LocalNumUint, 3)
	InnerSet(LocalNumByteSlice, 1)
	InnerSet(ExtraProgramPages, 1)
	InnerAppend(ApplicationArgs, Itob(arg))
	InnerFee(0)
	InnerSubmit()
	return InnerField(0, CreatedApplicationID), InnerField(0, NumLogs)
}

// Call passes references on and reads each log of the other application.
//
//tealgo:method
func Call(id uint64, args []bytes, who address, coin uint64) (bytes, bytes, uint64) {
	InnerBegin(appl)
	InnerSet(ApplicationID, id)
	InnerSet(RejectVersion, 5)
	InnerAppend(Accounts, who)
	InnerAppend(Applications, id)
	InnerAppend(Assets, coin)
	for i := 0; i < 8; i++ {
		if i < len(args) {
			InnerAppend(ApplicationArgs, args[i])
		}
	}
	InnerFee(0)
	InnerSubmit()
	Assert(InnerElement(0, Accounts, InnerField(0, NumAccounts)) == who, "computed index")
	return InnerElement(0, Logs, 0), InnerField(0, LastLog), InnerField(0, NumLogs)
}

// Spread pays every amount that is not zero in one group behind a fixed member.
//
//tealgo:method
func Spread(who address, amounts [4]uint64, stop uint64) (uint64, uint64) {
	InnerBegin(pay)
	InnerSet(Receiver, who)
	InnerSet(Amount, 1)
	InnerDefaultFee()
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
		InnerSet(Note, Itob(i))
		InnerFee(0)
	}
	InnerSubmit()
	first := InnerField(0, Amount) + InnerField(0, Fee)
	for i := range 2 {
		InnerBegin(pay)
		InnerSet(Receiver, who)
		InnerSet(Amount, i+7)
		InnerFee(0)
		InnerSubmit()
	}
	return first, InnerField(0, Amount)
}

//tealgo:method
func Online(vote, selection [32]byte, proof [64]byte, last uint64) bytes {
	InnerBegin(keyreg)
	InnerSet(VotePK, vote[:])
	InnerSet(SelectionPK, selection[:])
	InnerSet(StateProofPK, proof[:])
	InnerSet(VoteFirst, 1)
	InnerSet(VoteLast, last)
	InnerSet(VoteKeyDilution, 100)
	InnerFee(0)
	InnerNext(keyreg)
	InnerSet(Nonparticipation, false)
	InnerFee(0)
	InnerSubmit()
	return InnerField(1, Type)
}

// Give hands the whole account over to another key.
//
//tealgo:method
func Give(to address) {
	itxn.Submit(itxn.Payment{Sender: app.Address, Receiver: app.Address, Amount: 0, RekeyTo: to, Fee: 0})
}

//tealgo:method
//tealgo:allow payout-address "a tap for tests"
func Empty(to address) {
	itxn.Submit(itxn.Payment{Receiver: to, Amount: 0, CloseRemainderTo: to, Fee: itxn.DefaultFee()})
}

// Work needs more budget than one call has.
//
//tealgo:method
func Work(rounds uint64, own bool) bytes {
	Assert(rounds <= 200, "rounds")
	if own {
		EnsureBudget(rounds*160+500, AppAccount)
	} else {
		EnsureBudget(rounds*160+500, GroupCredit)
	}
	Assert(global.OpcodeBudget >= rounds*160+500, "budget")
	x := ZeroBytes(32)
	for i := range 200 {
		if i == rounds {
			break
		}
		x = Hash(keccak256, x)
	}
	return x
}

//tealgo:method
func Quit(on bool) {
	InnerBegin(pay)
	InnerFee(0)
	if on {
		Reject()
	}
	InnerSubmit()
}

//tealgo:method
func Program() bytes { return small }

//tealgo:clear
func Clear() bool { return true }
