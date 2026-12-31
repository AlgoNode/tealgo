// Package custody holds units of a Smart ASA that another application controls,
// smart.go here, by the package smartasaclient.
//
//tealgo:app
package custody

import "tealgo/smartasaclient"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method
func Open(id, controller uint64) {
	smartasaclient.Verify(id, controller)
	smartasaclient.OptIn(id)
}

//tealgo:readonly
func Held(id uint64) uint64 { return smartasaclient.Held(id) }

//tealgo:method
func PayOut(id, controller, amount uint64, to address) {
	smartasaclient.Send(id, controller, amount, to)
}

//tealgo:method
func Ask(id, controller uint64) (string, uint64, bool, bool) {
	var c smartasaclient.ReportedConfig = smartasaclient.Controller{ApplicationID: controller, Fee: 0}.Get_asset_config(id)
	return c.Name, smartasaclient.Controller{ApplicationID: controller, Fee: 0}.Get_circulating_supply(id),
		smartasaclient.Controller{ApplicationID: controller, Fee: 0}.Get_asset_is_frozen(id),
		smartasaclient.Controller{ApplicationID: controller, Fee: 0}.Get_account_is_frozen(id, app.Address)
}

//tealgo:clear
func Clear() bool { return true }
