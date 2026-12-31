// Package facts reads what the ledger knows about accounts, assets,
// applications, the network and its blocks. What nobody can foretell is only
// compared.
//
//tealgo:app global=2,1 local=1,1 extra=3
package facts

//tealgo:bare create NoOp
func Create() {}

//tealgo:bare call OptIn
func Join() {}

//tealgo:readonly
func Asset(id uint64) (uint64, uint64, bool, bytes, bytes, bytes, bytes) {
	total, found := AssetParam(id, AssetTotal)
	Assert(found, "no asset")
	decimals, _ := AssetParam(id, AssetDecimals)
	frozen, _ := AssetParam(id, AssetDefaultFrozen)
	unit, _ := AssetParam(id, AssetUnitName)
	name, _ := AssetParam(id, AssetName)
	url, _ := AssetParam(id, AssetURL)
	hash, _ := AssetParam(id, AssetMetadataHash)
	return total, decimals, frozen, unit, name, url, hash
}

//tealgo:readonly
func Roles(id uint64) (address, address, address, address, address) {
	manager, _ := AssetParam(id, AssetManager)
	reserve, _ := AssetParam(id, AssetReserve)
	freeze, _ := AssetParam(id, AssetFreeze)
	clawback, _ := AssetParam(id, AssetClawback)
	creator, _ := AssetParam(id, AssetCreator)
	return manager, reserve, freeze, clawback, creator
}

//tealgo:readonly
func Holds(who address, id uint64) (uint64, bool, bool) {
	n, found := Holding(who, id, AssetBalance)
	frozen, _ := Holding(who, id, AssetFrozen)
	return n, frozen, found
}

// Cells has the same reads without a type.
//
//tealgo:readonly
func Cells(who address, id, other uint64) (uint64, bytes, bytes, [4]bool) {
	held, owns := HoldingRaw(who, id, AssetBalance)
	name, made := AssetParamRaw(id, AssetName)
	of, known := AppParamRaw(other, AppAddress)
	_, found := AccountParamRaw(who, AcctBalance)
	return CellUint(held), CellBytes(name), CellBytes(of), [4]bool{owns, made, known, found}
}

//tealgo:readonly
func App(id uint64) (address, address, uint64, uint64, uint64, uint64, uint64, uint64) {
	of, found := AppParam(id, AppAddress)
	Assert(found, "no application")
	creator, _ := AppParam(id, AppCreator)
	numbers, _ := AppParam(id, AppGlobalNumUint)
	texts, _ := AppParam(id, AppGlobalNumByteSlice)
	own, _ := AppParam(id, AppLocalNumUint)
	words, _ := AppParam(id, AppLocalNumByteSlice)
	pages, _ := AppParam(id, AppExtraProgramPages)
	version, _ := AppParam(id, AppVersion)
	return of, creator, numbers, texts, own, words, pages, version
}

//tealgo:readonly
func Programs(id uint64) (bool, bool, address, bool) {
	approval, _ := AppParam(id, AppApprovalProgram)
	exit, _ := AppParam(id, AppClearStateProgram)
	sponsor, _ := AppParam(id, AppSizeSponsor)
	_, found := AppParam(999_999_999, AppCreator)
	return len(approval) > 200, len(exit) > 3, sponsor, found
}

//tealgo:readonly
func Account(who address) ([11]uint64, address, bool, uint64, uint64) {
	funds, found := AccountParam(who, AcctBalance)
	Assert(found && funds == Balance(who), "empty")
	least, _ := AccountParam(who, AcctMinBalance)
	Assert(least == MinBalance(who), "least")
	numbers, _ := AccountParam(who, AcctTotalNumUint)
	texts, _ := AccountParam(who, AcctTotalNumByteSlice)
	pages, _ := AccountParam(who, AcctTotalExtraAppPages)
	made, _ := AccountParam(who, AcctTotalAppsCreated)
	joined, _ := AccountParam(who, AcctTotalAppsOptedIn)
	coins, _ := AccountParam(who, AcctTotalAssetsCreated)
	held, _ := AccountParam(who, AcctTotalAssets)
	boxes, _ := AccountParam(who, AcctTotalBoxes)
	size, _ := AccountParam(who, AcctTotalBoxBytes)
	signer, _ := AccountParam(who, AcctAuthAddr)
	eligible, _ := AccountParam(who, AcctIncentiveEligible)
	proposed, _ := AccountParam(who, AcctLastProposed)
	beat, _ := AccountParam(who, AcctLastHeartbeat)
	return [11]uint64{least, numbers, texts, pages, made, joined, coins, held, boxes, size, 0}, signer, eligible, proposed, beat
}

//tealgo:readonly
func Empty(who address) (uint64, bool) {
	funds, found := AccountParam(who, AcctBalance)
	return funds, found
}

// Votes asks for the account's part in the consensus long ago.
//
//tealgo:readonly
func Votes(who address) (uint64, bool, bool, bool) {
	online, found := VoterParam(who, VoterBalance)
	eligible, _ := VoterParam(who, VoterIncentiveEligible)
	return online, eligible, found, OnlineStake() > 0
}

//tealgo:readonly
func Network() ([13]uint64, address, bool) {
	Assert(len(global.GenesisHash) == 32 && global.Round > 0 && global.LatestTimestamp > 1_600_000_000, "network")
	Assert(global.OpcodeBudget > 100 && global.LogicSigVersion >= 13, "budget")
	return [13]uint64{global.MinTxnFee, global.MinBalance, global.MaxTxnLife, global.GroupSize, global.AssetCreateMinBalance,
		global.AssetOptInMinBalance, global.PayoutsGoOnlineFee, global.PayoutsPercent, global.PayoutsMinBalance,
		global.PayoutsMaxBalance, app.CallerID, uint64(len(global.GroupID)), txn.GroupIndex}, app.CallerAddress, global.PayoutsEnabled
}

//tealgo:readonly
func Self() (bool, address, address) { return app.ID > 0, app.Address, app.Creator }

// Last reads the block before the one that this transaction can first be in.
//
//tealgo:readonly
func Last() (uint64, uint64, bool, uint64, address) {
	at := txn.FirstValid - 1
	Assert(len(Block(at, BlkSeed)) == 32 && len(Block(at, BlkBranch)) == 32 && len(Block(at, BlkBranch512)) == 64, "chain")
	Assert(len(Block(at, BlkSha256TxnCommitment)) == 32 && len(Block(at, BlkSha512TxnCommitment)) == 64, "commitment")
	Assert(len(Block(at, BlkSha512_256TxnCommitment)) == 32 && Block(at, BlkTimestamp) <= global.LatestTimestamp, "time")
	protocol := Block(at, BlkProtocol)
	Assert(protocol == "future" || len(protocol) == 89 && HasPrefix(protocol, "https://github.com/"), "protocol")
	made := Block(at, BlkTxnCounter)
	Assert(txn.FirstValidTime == Block(at, BlkTimestamp), "first")
	return Block(at, BlkBonus), Block(at, BlkProposerPayout), made > app.ID && made < app.ID+1000, Block(at, BlkFeesCollected) % 1000, Block(at, BlkFeeSink)
}

//tealgo:readonly
func Proposer(back uint64) bool { return Block(txn.FirstValid-back, BlkProposer) == Zero() }

//tealgo:clear
func Clear() bool { return Balance(txn.Sender) > 0 }
