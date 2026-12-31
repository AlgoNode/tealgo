//tealgo:lsig
package swap

const seller = Address("MFRWG33VNZ2CA5DIMF2CA4TFMNSWS5TFOMQHI2DFEBWW63TFPEQ4R3P44Q")

// An account signs this program to sell its coins. The buyer pays three units
// for each coin in the member before the transfer. Large lots need a lease.
//
//tealgo:sign axfer
func Approve(lot uint64) bool {
	paid := Group(txn.GroupIndex - 1)
	Assert(paid.TypeEnum == 1 && paid.Receiver == seller, "payment")
	Assert(paid.Amount == lot*3 && lot > 0, "price")
	Assert(txn.AssetAmount == lot && txn.RekeyTo == Zero() && txn.AssetCloseTo == Zero(), "delivery")
	return txn.Fee <= 1000 && (lot < 100 || txn.Lease != ZeroBytes(32))
}
