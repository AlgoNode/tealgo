// Package last calls the functions of tealgo/closing.
//
//tealgo:app
package last

import "tealgo/closing"

//tealgo:create
func Create() {}

//tealgo:method
func Hold(id uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})
}

//tealgo:method
func Leave(id uint64, to address, fee uint64) { closing.Asset(id, to, fee) }

//tealgo:method
func Empty(to address, fee uint64) { closing.Account(to, fee) }

//tealgo:clear
func Clear() bool { return true }
