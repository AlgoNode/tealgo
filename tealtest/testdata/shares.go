// Package shares is a vault with private functions and every kind of storage,
// for the tests of BuildPrivate and Prepare.
//
//tealgo:app global=3,4 local=2,1
package shares

// Row is a value in a box.
type Row struct {
	Amount uint64
	Open   bool
	Note   string
}

type Rate uint64

const scale uint64 = 1_000

var (
	Owner  = Global[address]("owner")
	total  = Global[uint64]("total")
	label  = Global[bytes]("label")
	flags  = GlobalMap[uint64, bool]("f")
	votes  = GlobalMap[uint64, uint64]("v")
	credit = Local[uint64]("credit")
	marks  = LocalMap[uint64, uint128]("m")
	seen   = Local[uint64]("seen")
	rows   = BoxMap[address, Row]("r")
	list   = Box[[]uint64]("list")
	large  = Box[[4096]uint64]("large")
	names  = BoxMap[string, address]("n")
)

//tealgo:create
func Create() {
	Owner = txn.Sender
	total = 0
}

//tealgo:method
func Label(text bytes) { label = text }

//tealgo:method
func Flag(id uint64, on bool, n uint64) {
	flags[id] = on
	votes[id] = n
}

//tealgo:method call OptIn
func Join() { credit = 5 }

//tealgo:method
func Mark(id uint64, n uint128) { marks[txn.Sender][id] = n }

//tealgo:method
func Deposit(amount uint64, note string) uint64 {
	part := share(amount, 25)
	rows[txn.Sender] = Row{Amount: amount - part, Open: true, Note: note}
	total += amount
	return part
}

//tealgo:method
func Fill(xs []uint64) { list = xs }

//tealgo:method
func Grow(last uint64) {
	_ = large.Create() // 32,768 bytes, the most that the ledger takes
	large.Part()[237] = ^uint64(0)
	large.Part()[4095] = last
}

//tealgo:method
func Name(text string, who address) { names[text] = who }

//tealgo:method
func Hold(id uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0})
}

//tealgo:method
func Withdraw(who address) uint64 {
	row := rows[who]
	_ = row.take(row.Amount)
	rows[who] = row
	return row.Amount
}

//tealgo:clear
func Clear() bool { return txn.NumAppArgs == 0 }

// share is a part of an amount in thousandths, at least 1.
func share(amount, thousandths uint64) uint64 {
	Assert(thousandths <= scale, "more than the whole")
	return max(1, MulDiv(amount, thousandths, scale))
}

// split has two results and one argument that it does not need.
func split(amount uint64, _ bytes) (half uint64, odd bool) {
	return amount / 2, amount%2 == 1
}

func wide(a biguint, b uint64) biguint { return a * Big(b) }

func count() { total += 1 }

func (r *Row) take(amount uint64) uint64 {
	r.Amount -= amount
	return r.Amount
}

func (r Rate) of(amount uint64) uint64 { return MulDiv(amount, uint64(r), scale) }

func larger[T uint64 | uint128](a, b T) T { return max(a, b) }

func unused(a uint64) uint64 { return larger(a, 7) }
