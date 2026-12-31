// Package smart is a Smart ASA by the package smartasa: an asset whose every
// transfer goes through this contract. The methods are those of ARC-20.
//
//tealgo:app global=6,8 extra=2
//tealgo:implements arc20,arc62
package smart

import "tealgo/smartasa"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Asset_create(total uint64, decimals uint32, default_frozen bool, unit_name, name, url string, metadata_hash bytes,
	manager_addr, reserve_addr, freeze_addr, clawback_addr address) uint64 {
	EnsureBudget(1_500, GroupCredit)
	return smartasa.Create(smartasa.Config{Total: total, Decimals: decimals, DefaultFrozen: default_frozen,
		UnitName: unit_name, Name: name, URL: url, MetadataHash: metadata_hash,
		Manager: manager_addr, Reserve: reserve_addr, Freeze: freeze_addr, Clawback: clawback_addr}, AsString("bound"))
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
	smartasa.Transfer(AssetID(xfer_asset), asset_amount, Account(asset_sender), Account(asset_receiver))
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
	Assert(txn.Sender == app.Creator, "only the creator")
	smartasa.Destroy(AssetID(destroy_asset))
}

//tealgo:readonly
func Get_circulating_supply(id asset) uint64 {
	smartasa.Only(AssetID(id))
	return smartasa.Issued()
}

//tealgo:readonly
func Arc62_get_circulating_supply(asset_id uint64) uint64 { return smartasa.Issued() }

// Binding is the text by which wallets find this contract, and whether an
// account is the reserve.
//
//tealgo:readonly
func Binding(who address) (bool, bool) {
	text := bytes(smartasa.Binding())
	id := uint64(0)
	for i := 17; i < len(text); i++ {
		id = id*10 + uint64(text[i]-'0')
	}
	return HasPrefix(text, "smart-asa-app-id:") && id == app.ID, smartasa.IsReserve(who)
}

//tealgo:clear
func Clear() bool { return true }
