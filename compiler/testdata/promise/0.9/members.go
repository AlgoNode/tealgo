// Package members reads the fields of the other transactions of a group and
// what they left behind.
//
//tealgo:app global=2,1 extra=3
package members

var n = Global[uint64]("n")

//tealgo:bare create NoOp
func Create() { n = 3 }

//tealgo:readonly
func Header(i uint64) (address, uint64, bytes, bytes, address, uint64, bytes, uint64, bool) {
	t := Group(i)
	Assert(t.LastValid > t.FirstValid && len(t.TxID) == 32 && t.FirstValidTime > 0, "life")
	return t.Sender, t.Fee, t.Note, t.Lease, t.RekeyTo, t.TypeEnum, t.Type, t.GroupIndex, t.LastValid-t.FirstValid == 1000
}

//tealgo:readonly
func Payment(i uint64) (address, uint64, address) {
	return Group(i).Receiver, Group(i).Amount, Group(i).CloseRemainderTo
}

//tealgo:readonly
func Keys(t keyreg) (bytes, bytes, bytes, uint64, uint64, uint64, bool) {
	return t.VotePK, t.SelectionPK, t.StateProofPK, t.VoteFirst, t.VoteLast, t.VoteKeyDilution, t.Nonparticipation
}

//tealgo:readonly
func Transfer(t axfer) (uint64, uint64, address, address, address) {
	return t.XferAsset, t.AssetAmount, t.AssetSender, t.AssetReceiver, t.AssetCloseTo
}

//tealgo:readonly
func Freeze(t afrz) (uint64, address, bool) {
	return t.FreezeAsset, t.FreezeAssetAccount, t.FreezeAssetFrozen
}

//tealgo:readonly
func Config(t acfg) (uint64, uint64, uint64, bool, bytes, bytes, bytes, bytes, uint64) {
	return t.ConfigAsset, t.ConfigAssetTotal, t.ConfigAssetDecimals, t.ConfigAssetDefaultFrozen, t.ConfigAssetUnitName,
		t.ConfigAssetName, t.ConfigAssetURL, t.ConfigAssetMetadataHash, t.CreatedAssetID
}

//tealgo:readonly
func Roles(t acfg) (address, address, address, address, uint64) {
	Assert(CreatedID(t.GroupIndex) == t.CreatedAssetID, "created")
	return t.ConfigAssetManager, t.ConfigAssetReserve, t.ConfigAssetFreeze, t.ConfigAssetClawback, CreatedID(t.GroupIndex)
}

// Call reads the arguments of an earlier call and its last log.
//
//tealgo:readonly
func Call(t appl) (uint64, uint64, [4]uint64, bytes, uint64, uint64, bytes, bytes) {
	i := t.GroupIndex
	return t.ApplicationID, t.OnCompletion, [4]uint64{t.NumAppArgs, t.NumAccounts, t.NumAssets, t.NumApplications},
		Group(i).ApplicationArgs[1], t.NumLogs, t.RejectVersion, t.LastLog, t.Logs[0]
}

//tealgo:readonly
func Lists(t appl, at uint64) (address, uint64, uint64) {
	return t.Accounts[at], t.Assets[at-1], t.Applications[at]
}

// Born reads a creation in the same group, also the state that it made.
//
//tealgo:readonly
func Born(t appl) ([5]uint64, bool, [2]uint64, uint64, uint64) {
	id := t.CreatedApplicationID
	seen, found := OtherGlobal[uint64](id, "n")
	Assert(found && id == CreatedID(t.GroupIndex), "created")
	same := len(t.ApprovalProgram) > 200 && t.ApprovalProgramPages[0] == t.ApprovalProgram && t.ClearStateProgramPages[0] == t.ClearStateProgram
	return [5]uint64{t.GlobalNumUint, t.GlobalNumByteSlice, t.LocalNumUint, t.LocalNumByteSlice, t.ExtraProgramPages}, same,
		[2]uint64{t.NumApprovalProgramPages, t.NumClearStateProgramPages}, seen, id
}

// Leave keeps values for the calls behind it.
//
//tealgo:method
func Leave(x uint64, data bytes) uint64 {
	ScratchPut(0, x)
	ScratchPut(1, data)
	c := ScratchRaw(1)
	Assert(CellBytes(c) == data && ScratchGet[uint64](0) == x, "kept")
	return len(ScratchGet[bytes](1))
}

//tealgo:readonly
func Find(i uint64) (uint64, bytes, uint64) {
	return GroupScratch[uint64](i, 0), GroupScratch[bytes](i, 1), CellUint(GroupScratchRaw(i, 200))
}

// Wrong reads a number where the other call left text.
//
//tealgo:readonly
func Wrong(i uint64) uint64 { return GroupScratch[uint64](i, 1) }

//tealgo:clear
func Clear() bool { return Group(0).GroupIndex == 0 }
