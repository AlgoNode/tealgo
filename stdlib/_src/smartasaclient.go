// Package smartasaclient lets a contract hold and send a Smart ASA (ARC-20)
// that another application controls. It keeps no state. See docs/STDLIB.md.
//
//tealgo:package
package smartasaclient

// ReportedConfig is what the controlling application says about the asset. The
// package smartasa has the same fields as Config.
type ReportedConfig struct {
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

// Controller has the methods of ARC-20 for everyone who is not an issuer.
type Controller interface {
	Asset_transfer(xfer_asset asset, asset_amount uint64, asset_sender, asset_receiver account)
	Get_asset_config(asset asset) ReportedConfig
	Get_asset_is_frozen(freeze_asset asset) bool
	Get_account_is_frozen(freeze_asset asset, freeze_account account) bool
	Get_circulating_supply(asset asset) uint64
}

var (
	ErrController = errors.Logged("Controller", "the application does not control the asset")
	ErrBypass     = errors.Logged("Bypass", "another account can bypass the application")
)

// Verify fails unless the application controls the asset as ARC-20 demands: the
// asset is frozen by default, the clawback address is the application, and
// nobody else can unfreeze it or replace an address. The application must also
// have created the asset, because a holder can always close a holding to the
// creator. It says nothing about the program of the application.
func Verify(id, controller uint64) {
	self, exists := AppParam(controller, AppAddress)
	clawback, found := AssetParam(id, AssetClawback)
	frozen, _ := AssetParam(id, AssetDefaultFrozen)
	Assert(exists && found && frozen && clawback == self, ErrController)
	freeze, _ := AssetParam(id, AssetFreeze)
	manager, _ := AssetParam(id, AssetManager)
	Assert(freeze == self || freeze == Zero(), ErrBypass)
	Assert(manager == self || manager == Zero(), ErrBypass)
	creator, _ := AssetParam(id, AssetCreator)
	Assert(creator == self, ErrBypass)
}

// OptIn lets this application hold the asset.
func OptIn(id uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})
}

// Held is the balance of this application, zero without an opt-in.
func Held(id uint64) uint64 {
	amount, _ := Holding(app.Address, id, AssetBalance)
	return amount
}

// Send moves units of this application through the controlling application. That
// one can refuse. The contract must check who calls.
func Send(id, controller, amount uint64, to address) {
	Controller{ApplicationID: controller, Fee: 0}.Asset_transfer(id, amount, app.Address, to)
}
