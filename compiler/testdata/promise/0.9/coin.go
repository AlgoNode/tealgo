// Package coin is an ARC-200 token whose creator mints. It has the package
// arc200.
//
//tealgo:app global=0,1 extra=1
//tealgo:implements arc200
package coin

import "tealgo/arc200"

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Arc200_name() [32]byte { return Decode[[32]byte]("Coin" + ZeroBytes(28)) }

//tealgo:readonly
func Arc200_symbol() [8]byte { return Decode[[8]byte]("COI" + ZeroBytes(5)) }

//tealgo:readonly
func Arc200_decimals() uint8 { return 6 }

//tealgo:readonly
func Arc200_totalSupply() uint256 { return arc200.TotalSupply() }

//tealgo:readonly
func Arc200_balanceOf(owner address) uint256 { return arc200.BalanceOf(owner) }

//tealgo:method
func Arc200_transfer(to address, value uint256) bool { return arc200.Transfer(to, value) }

//tealgo:method
func Arc200_transferFrom(from, to address, value uint256) bool {
	return arc200.TransferFrom(from, to, value)
}

//tealgo:method
func Arc200_approve(spender address, value uint256) bool { return arc200.Approve(spender, value) }

//tealgo:readonly
func Arc200_allowance(owner, spender address) uint256 { return arc200.Allowance(owner, spender) }

//tealgo:method
func Mint(to address, value uint256) {
	Assert(txn.Sender == app.Creator, "only the creator")
	arc200.Mint(to, value)
}

//tealgo:method
func Burn(value uint256) { arc200.Burn(txn.Sender, value) }

//tealgo:method
func Take(from address, value uint256) {
	Assert(txn.Sender == app.Creator, "only the creator")
	arc200.Move(from, app.Address, value)
}

// PayOut sends tokens that this application holds in another token.
//
//tealgo:method
func PayOut(token uint64, to address, value uint256) {
	Assert(arc200.Token{ApplicationID: token, Fee: 0}.Arc200_transfer(to, value), "refused")
}

//tealgo:readonly
func Reasons() bool {
	Assert(true, arc200.ErrBalance)
	Assert(true, arc200.ErrAllowance)
	Assert(true, arc200.ErrSupply)
	return true
}

//tealgo:clear
func Clear() bool { return true }
