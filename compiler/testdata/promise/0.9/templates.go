// Package templates gets values when somebody builds it.
//
//tealgo:app extra=1
package templates

const (
	fee           = Template[uint64]("FEE")
	open          = Template[bool]("OPEN")
	key           = Template[bytes]("KEY")
	owner address = Address(ownerBytes)
	salt          = Template[bytes]("SALT")
	twice         = fee * 2
)

type Partner address

const (
	payee   = Template[address]("PAYEE")
	partner = avm.Template[Partner]("PARTNER")
)

const ownerBytes = Template[bytes]("OWNER")

//tealgo:bare create NoOp
func Create() { Assert(open, "closed") }

//tealgo:readonly
func Values() (uint64, uint64, bytes, address, bool, bytes) {
	return fee, twice, key, owner, open, salt
}

//tealgo:readonly
func Known(who address) (address, bool, Partner) {
	switch who {
	case payee:
		return who, true, partner
	}
	return payee, who == address(partner), partner
}

//tealgo:method
func Pay(payment pay) uint64 {
	Assert(payment.Amount >= fee, "fee")
	return payment.Amount - fee
}

//tealgo:clear
func Clear() bool { return !open }
