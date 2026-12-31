// An ARC-200 token whose creator mints. The nine methods are the standard. Who
// approves a new spender pays for the box, see Approve.
//
//tealgo:app global=0,1
//tealgo:implements arc73,arc200
package token

import "tealgo/arc200"
import "tealgo/guard"

//tealgo:bare create NoOp
func Create() {}

//tealgo:method call NoOp name=arc200_name readonly
func Name() [32]byte {
	return Decode[[32]byte]("Example\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
}

//tealgo:method call NoOp name=arc200_symbol readonly
func Symbol() [8]byte { return Decode[[8]byte]("EXA\x00\x00\x00\x00\x00") }

//tealgo:method call NoOp name=arc200_decimals readonly
func Decimals() uint8 { return 6 }

//tealgo:method call NoOp name=arc200_totalSupply readonly
func TotalSupply() uint256 { return arc200.TotalSupply() }

//tealgo:method call NoOp name=arc200_balanceOf readonly
func BalanceOf(owner address) uint256 { return arc200.BalanceOf(owner) }

//tealgo:method call NoOp name=arc200_transfer
func Transfer(to address, value uint256) bool { return arc200.Transfer(to, value) }

//tealgo:method call NoOp name=arc200_transferFrom
func TransferFrom(from, to address, value uint256) bool { return arc200.TransferFrom(from, to, value) }

// Approve wants a payment of the caller directly before the call if it makes a
// new box. Without it anybody, also without tokens, could lock the Algos of the
// application for the fee of a call.
//
//tealgo:method call NoOp name=arc200_approve
func Approve(spender address, value uint256) bool {
	before := MinBalance(app.Address)
	done := arc200.Approve(spender, value)
	paid(before)
	return done
}

// paid checks the payment for all boxes that were made since the minimum balance
// was before.
func paid(before uint64) {
	now := MinBalance(app.Address)
	if now > before {
		Assert(txn.GroupIndex > 0, "no payment for the new box")
		guard.Payment(Group(txn.GroupIndex-1), txn.Sender, app.Address, now-before)
	}
}

//tealgo:method call NoOp name=arc200_allowance readonly
func Allowance(owner, spender address) uint256 { return arc200.Allowance(owner, spender) }

//tealgo:readonly
func SupportsInterface(id [4]byte) bool {
	return id[:] == InterfaceID("arc73") || id[:] == InterfaceID("arc200")
}

//tealgo:method
func Mint(to address, value uint256) {
	Assert(txn.Sender == app.Creator, "only the creator")
	arc200.Mint(to, value)
}

//tealgo:method
func Burn(value uint256) { arc200.Burn(txn.Sender, value) }

// pay sends tokens that this application holds in another token.
//
//tealgo:method
func Pay_out(token uint64, to address, value uint256) {
	Assert(txn.Sender == app.Creator, "only the creator")
	Assert(arc200.Token{ApplicationID: token, Fee: 0}.Arc200_transfer(to, value), "refused")
}

//tealgo:clear
func Clear() bool { return true }
