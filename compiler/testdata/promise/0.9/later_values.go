// A payment that waits for its buyer. All that differs between two of them is
// filled in after the build.
//
//tealgo:lsig
package later_values

type Plan uint8

var (
	buyer   = Later[address]("BUYER")
	price   = Later[uint64]("PRICE")
	share   = Later[ufixed64x2]("SHARE")
	plan    = Later[Plan]("PLAN")
	most    = Later[uint128]("MOST")
	open    = Later[bool]("OPEN")
	lock    = Later[[32]byte]("LOCK")
	invoice = Later[[4]byte]("INVOICE") // makes the address another one, nothing reads it
)

//tealgo:sign pay
func Approve(secret bytes) bool {
	Assert(txn.RekeyTo == Zero() && txn.CloseRemainderTo == Zero() && txn.Fee <= 2000, "account")
	Assert(txn.Amount == price || Narrow[uint128](txn.Amount) == most, "price")
	if plan == 2 && share > 0.5 {
		Assert(open, "closed")
	}
	return txn.Receiver == buyer && Hash(sha256, secret) == Encode(lock)
}
