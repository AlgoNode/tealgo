//tealgo:app
package tariff

const (
	fee    = Template[uint64]("FEE")
	rounds = Template[uint64]("ROUNDS")
	open   = Template[bool]("OPEN")
	key    = Template[bytes]("KEY")
	cap    = Template[uint128]("CAP")
	tier   = Template[uint8]("TIER")
)

var paid = Global[uint64](key)

//tealgo:bare create NoOp
func Create() { paid = fee }

//tealgo:readonly
func Total() uint64 {
	sum := 0
	for i := range rounds {
		sum = sum + fee + i
	}
	return sum
}

//tealgo:readonly
func Kind(x uint64) uint64 {
	switch x {
	case fee:
		return 1
	case 7:
		return 2
	default:
		return 3
	}
}

//tealgo:readonly
func Limits() (uint128, uint8) { return cap, tier }

//tealgo:method
func Settle(amount uint64) {
	Assert(open, "closed")
	Assert(amount >= fee, "fee")
	paid = amount
}

//tealgo:clear
func Clear() bool { return open }
