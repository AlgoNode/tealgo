//tealgo:app
package oracle

var admin = Global[address]("admin")
var pending = Global[address]("pending")
var price = Global[uint64]("price")
var updated = Global[uint64]("round")

//tealgo:create
func Create(initial uint64) {
	Assert(initial >= 10)
	admin = txn.Sender
	price = initial
	updated = global.Round
}

func requireAdmin() {
	Assert(txn.Sender == admin, "admin required")
}

func distance(a, b uint64) uint64 { // math.AbsDiff has this too, but the bytes of this program are published
	if a >= b {
		return a - b
	}
	return b - a
}

//tealgo:method
func Publish(next uint64) {
	requireAdmin()
	last := price
	now := global.Round
	Assert(now > updated)
	Assert(next >= 10)
	Assert(distance(next, last) <= last/10)
	price = next
	updated = now
}

//tealgo:readonly
func Quote(maxAge uint64) (uint64, uint64) {
	last := updated
	Assert(global.Round-last <= maxAge, "stale price")
	return price, last
}

//tealgo:method
func Nominate(next address) {
	requireAdmin()
	Assert(next != Zero())
	Assert(next != txn.Sender)
	pending = next
}

//tealgo:method
func Cancel() {
	requireAdmin()
	pending.Delete()
}

//tealgo:method
func Accept() {
	nominee := pending
	Assert(txn.Sender == nominee)
	admin = nominee
	pending.Delete()
}

//tealgo:clear
func Clear() bool {
	return true
}
