// A Smart ASA with a rule of its own: a holder sends at most a limit in one
// transfer. The reserve has no limit. The ten methods are those of ARC-20.
//
//tealgo:app global=6,8 extra=1
//tealgo:implements arc20,arc62
package regulated

import "tealgo/smartasa"

var limit = Global[uint64]("limit")

var (
	errCreator = errors.Logged("Creator", "only the creator")
	errLimit   = errors.Logged("Limit", "above the limit of one transfer")
)

func creator() { Assert(txn.Sender == app.Creator, errCreator) }

//tealgo:method create NoOp
func Create(most uint64) { limit.Set(most) }

//tealgo:method
func Asset_create(total uint64, decimals uint32, default_frozen bool, unit_name, name, url string, metadata_hash bytes,
	manager_addr, reserve_addr, freeze_addr, clawback_addr address) uint64 {
	creator()
	EnsureBudget(1_100, GroupCredit) // for application IDs of any length
	return smartasa.Create(smartasa.Config{Total: total, Decimals: decimals, DefaultFrozen: default_frozen,
		UnitName: unit_name, Name: name, URL: url, MetadataHash: metadata_hash,
		Manager: manager_addr, Reserve: reserve_addr, Freeze: freeze_addr, Clawback: clawback_addr}, smartasa.Binding())
}

//tealgo:method
func Asset_config(config_asset asset, total uint64, decimals uint32, default_frozen bool, unit_name, name, url string, metadata_hash bytes,
	manager_addr, reserve_addr, freeze_addr, clawback_addr address) {
	smartasa.Configure(AssetID(config_asset), smartasa.Config{Total: total, Decimals: decimals, DefaultFrozen: default_frozen,
		UnitName: unit_name, Name: name, URL: url, MetadataHash: metadata_hash,
		Manager: manager_addr, Reserve: reserve_addr, Freeze: freeze_addr, Clawback: clawback_addr})
}

//tealgo:readonly
func Get_asset_config(id asset) smartasa.Config { return smartasa.Current(AssetID(id)) }

//tealgo:method
func Asset_transfer(xfer_asset asset, asset_amount uint64, asset_sender, asset_receiver account) {
	from, to := Account(asset_sender), Account(asset_receiver)
	if txn.Sender == from && !smartasa.IsReserve(from) {
		Assert(asset_amount <= limit.Must(), errLimit)
	}
	smartasa.Transfer(AssetID(xfer_asset), asset_amount, from, to)
}

//tealgo:method
func Asset_freeze(freeze_asset asset, asset_frozen bool) {
	smartasa.SetFrozen(AssetID(freeze_asset), asset_frozen)
}

//tealgo:method
func Account_freeze(freeze_asset asset, freeze_account account, asset_frozen bool) {
	smartasa.SetAccountFrozen(AssetID(freeze_asset), Account(freeze_account), asset_frozen)
}

//tealgo:readonly
func Get_asset_is_frozen(freeze_asset asset) bool { return smartasa.IsFrozen(AssetID(freeze_asset)) }

//tealgo:readonly
func Get_account_is_frozen(freeze_asset asset, freeze_account account) bool {
	return smartasa.IsAccountFrozen(AssetID(freeze_asset), Account(freeze_account))
}

//tealgo:method
func Asset_destroy(destroy_asset asset) {
	creator()
	smartasa.Destroy(AssetID(destroy_asset))
}

//tealgo:readonly
func Get_circulating_supply(id asset) uint64 {
	smartasa.Only(AssetID(id))
	return smartasa.Issued()
}

//tealgo:readonly
func Arc62_get_circulating_supply(asset_id uint64) uint64 {
	smartasa.Only(asset_id)
	return smartasa.Issued()
}

//tealgo:clear
func Clear() bool { return true }
