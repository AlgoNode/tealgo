// Package smartasa controls one Algorand asset by the rules of ARC-20. The
// asset is always frozen, so only this application moves it, by clawback.
// Units that are not issued are in the application account. The contract declares
// the methods and adds rules of its own, see docs/STDLIB.md.
//
//tealgo:package
package smartasa

// Config is what holders see. The fields of the asset itself never change.
type Config struct {
	Total         uint64
	Decimals      uint32
	DefaultFrozen bool
	UnitName      string
	Name          string
	URL           string
	MetadataHash  bytes
	Manager       address
	Reserve       address
	Freeze        address
	Clawback      address
}

type AssetTransferred struct {
	asset    uint64
	caller   address
	sender   address
	receiver address
	amount   uint64
}

type AssetConfigured struct {
	asset    uint64
	total    uint64
	manager  address
	reserve  address
	freeze   address
	clawback address
}

type AssetFrozen struct {
	asset  uint64
	frozen bool
}

type AccountFrozen struct {
	asset   uint64
	account address
	frozen  bool
}

var (
	ErrAsset   = errors.Logged("Asset", "not the asset of this application")
	ErrExists  = errors.Logged("Exists", "the application had an asset already")
	ErrConfig  = errors.Logged("Config", "a field is too long or out of range")
	ErrDefault = errors.Logged("Default", "default_frozen cannot change")
	ErrManager = errors.Logged("Manager", "only the manager")
	ErrFreezer = errors.Logged("Freezer", "only the freeze address")
	ErrReserve = errors.Logged("Reserve", "only the reserve issues and redeems")
	ErrSender  = errors.Logged("Sender", "only the sender or the clawback address")
	ErrFrozen  = errors.Logged("Frozen", "the asset or an account is frozen")
	ErrTotal   = errors.Logged("Total", "more units than the total")
	ErrRole    = errors.Logged("GivenUp", "a role that was given up stays empty")
	ErrIssued  = errors.Logged("Issued", "units are still issued")
)

var (
	assetID       = Global[uint64]("asset")
	total         = Global[uint64]("total")
	decimals      = Global[uint64]("decimals")
	defaultFrozen = Global[uint64]("default_frozen")
	frozen        = Global[uint64]("frozen")
	unitName      = Global[bytes]("unit_name")
	name          = Global[bytes]("name")
	url           = Global[bytes]("url")
	metadataHash  = Global[bytes]("metadata_hash")
	manager       = Global[address]("manager_addr")
	reserve       = Global[address]("reserve_addr")
	freezer       = Global[address]("freeze_addr")
	clawback      = Global[address]("clawback_addr")

	// Accounts whose state is not the default.
	marked = BoxMap[address, bool]("frozen")
)

func flag(on bool) uint64 {
	if on {
		return 1
	}
	return 0
}

// IsReserve tells whether who issues and redeems, for rules of the contract.
func IsReserve(who address) bool { return who == reserve.Must() }

// Only fails for any other asset than the one of this application.
func Only(id uint64) { Assert(id != 0 && id == assetID.GetOr(0), ErrAsset) }

// fits applies the limits of an Algorand asset.
func fits(c Config) {
	Assert(c.Decimals <= 19 && len(c.UnitName) <= 8 && len(c.Name) <= 32 && len(c.URL) <= 96, ErrConfig)
	Assert(len(c.MetadataHash) == 0 || len(c.MetadataHash) == 32, ErrConfig)
}

func write(c Config) {
	total.Set(c.Total)
	decimals.Set(uint64(c.Decimals))
	unitName.Set(StringBytes(c.UnitName))
	name.Set(StringBytes(c.Name))
	url.Set(StringBytes(c.URL))
	metadataHash.Set(c.MetadataHash)
	manager.Set(c.Manager)
	reserve.Set(c.Reserve)
	freezer.Set(c.Freeze)
	clawback.Set(c.Clawback)
	Emit(AssetConfigured{asset: assetID.Must(), total: c.Total, manager: c.Manager, reserve: c.Reserve, freeze: c.Freeze, clawback: c.Clawback})
}

// digits writes a number in decimal, at most 20 places.
func digits(n uint64) bytes {
	out := Itob(n%10 + 48)[7:]
	for range 19 {
		n /= 10
		if n == 0 {
			break
		}
		out = Itob(n%10 + 48)[7:] + out
	}
	return out
}

// Binding is the URL that names the controlling application, the form that the
// first implementation of ARC-20 uses.
func Binding() string { return AsString("smart-asa-app-id:" + digits(app.ID)) }

// Create makes the asset, once in the life of the application. The contract must
// check who calls. The URL of the asset itself is binding and has to lead to this
// application, for example Binding() or an ARC-3 file with the property arc-20.
func Create(c Config, binding string) uint64 {
	Assert(!assetID.Exists(), ErrExists)
	fits(c)
	self := app.Address
	itxn.Submit(itxn.AssetConfig{Total: 1<<64 - 1, Decimals: uint64(c.Decimals), DefaultFrozen: true,
		UnitName: StringBytes(c.UnitName), Name: StringBytes(c.Name), URL: StringBytes(binding),
		Manager: self, Reserve: self, Freeze: self, Clawback: self, Fee: 0})
	id := InnerField(0, CreatedAssetID)
	assetID.Set(id)
	defaultFrozen.Set(flag(c.DefaultFrozen))
	frozen.Set(0)
	write(c)
	return id
}

func keeps(before, after address) { Assert(before != Zero() || after == Zero(), ErrRole) }

// Configure replaces the configuration for the manager. A role that is the zero
// address stays so.
func Configure(id uint64, c Config) {
	Only(id)
	Assert(txn.Sender == manager.Must(), ErrManager)
	Assert(flag(c.DefaultFrozen) == defaultFrozen.Must(), ErrDefault)
	Assert(c.Total >= Issued(), ErrTotal)
	fits(c)
	keeps(reserve.Must(), c.Reserve)
	keeps(freezer.Must(), c.Freeze)
	keeps(clawback.Must(), c.Clawback)
	write(c)
}

func Current(id uint64) Config {
	Only(id)
	return Config{Total: total.Must(), Decimals: Narrow[uint32](decimals.Must()), DefaultFrozen: defaultFrozen.Must() == 1,
		UnitName: AsString(unitName.Must()), Name: AsString(name.Must()), URL: AsString(url.Must()), MetadataHash: metadataHash.Must(),
		Manager: manager.Must(), Reserve: reserve.Must(), Freeze: freezer.Must(), Clawback: clawback.Must()}
}

// Issued is what the application account does not hold. A holder who closes the
// asset to its creator, this application, redeems without a call.
func Issued() uint64 {
	held, _ := Holding(app.Address, assetID.Must(), AssetBalance)
	return 1<<64 - 1 - held
}

func IsFrozen(id uint64) bool {
	Only(id)
	return frozen.Must() == 1
}

func IsAccountFrozen(id uint64, who address) bool {
	Only(id)
	return marked.GetOr(who, defaultFrozen.Must() == 1)
}

func SetFrozen(id uint64, on bool) {
	Only(id)
	Assert(txn.Sender == freezer.Must(), ErrFreezer)
	frozen.Set(flag(on))
	Emit(AssetFrozen{asset: id, frozen: on})
}

// SetAccountFrozen keeps a box only for a state that is not the default.
func SetAccountFrozen(id uint64, who address, on bool) {
	Only(id)
	Assert(txn.Sender == freezer.Must(), ErrFreezer)
	if flag(on) == defaultFrozen.Must() {
		_ = marked.Delete(who)
	} else {
		marked.Set(who, on)
	}
	Emit(AccountFrozen{asset: id, account: who, frozen: on})
}

func moves(who address) { Assert(!marked.GetOr(who, defaultFrozen.Must() == 1), ErrFrozen) }

// Transfer is the rule of ARC-20 for the sender of the call:
//
//   - The reserve issues, from the application account to anyone, and redeems its
//     own units, to the application account. Nobody else moves units there. A
//     frozen reserve does neither.
//   - The clawback address moves units between all others, also frozen ones.
//   - Everyone else moves their own units, if nothing is frozen.
func Transfer(id, amount uint64, from, to address) {
	Only(id)
	self, caller := app.Address, txn.Sender
	if from == self {
		Assert(caller == reserve.Must() && to != self, ErrReserve)
		Assert(amount <= total.Must()-Issued(), ErrTotal)
		Assert(frozen.Must() == 0, ErrFrozen)
		moves(caller)
		moves(to)
	} else if to == self {
		Assert(caller == reserve.Must() && from == caller, ErrReserve)
		Assert(frozen.Must() == 0, ErrFrozen)
		moves(from)
	} else if caller != clawback.Must() {
		Assert(from == caller, ErrSender)
		Assert(frozen.Must() == 0, ErrFrozen)
		moves(from)
		moves(to)
	} else {
		Assert(from != Zero(), ErrSender) // for the asset that is this application
	}
	itxn.Submit(itxn.AssetTransfer{Asset: id, Amount: amount, AssetSender: from, Receiver: to, Fee: 0})
	Emit(AssetTransferred{asset: id, caller: caller, sender: from, receiver: to, amount: amount})
}

// Destroy removes the asset when no unit is issued. The contract must check who
// calls.
func Destroy(id uint64) {
	Only(id)
	Assert(Issued() == 0, ErrIssued)
	itxn.Submit(itxn.AssetConfig{Asset: id, Fee: 0})
	assetID.Set(0)
}
