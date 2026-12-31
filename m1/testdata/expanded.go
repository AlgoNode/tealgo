//tealgo:app global=2,2
package oracle

// The price oracle of docs/examples with explicit state operations and one
// renamed descriptor. Both units must assemble to the same bytes.

var when = Global[uint64]("round")

//tealgo:create
func Create(initial uint64) {
	Assert(initial >= 10)
	GPut("admin", txn.Sender)
	GPut("price", initial)
	when = global.Round
}

func requireAdmin() {
	Assert(txn.Sender == GMust[address]("admin"), "admin required")
}

func distance(a, b uint64) uint64 {
	if a >= b {
		return a - b
	}
	return b - a
}

//tealgo:method
func Publish(next uint64) {
	requireAdmin()
	last := GMust[uint64]("price")
	now := global.Round
	Assert(now > when)
	Assert(next >= 10)
	Assert(distance(next, last) <= last/10)
	GPut("price", next)
	when = now
}

//tealgo:readonly
func Quote(maxAge uint64) (uint64, uint64) {
	last := when
	Assert(global.Round-last <= maxAge, "stale price")
	return GMust[uint64]("price"), last
}

//tealgo:method
func Nominate(next address) {
	requireAdmin()
	Assert(next != Zero())
	Assert(next != txn.Sender)
	GPut("pending", next)
}

//tealgo:method
func Cancel() {
	requireAdmin()
	avm.GDelete("pending")
}

//tealgo:method
func Accept() {
	nominee := GMust[address]("pending")
	Assert(txn.Sender == nominee)
	GPut("admin", nominee)
	avm.GDelete("pending")
}

//tealgo:clear
func Clear() bool {
	return true
}
