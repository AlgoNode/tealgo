// A contract that touches every kind of resource, to test access lists.
//
//tealgo:app global=1,0 local=1,0
package refs

var seen = Global[uint64]("seen")
var mark = Local[uint64]("mark")
var notes = BoxMap[address, uint64]("n")

//tealgo:bare create NoOp
func Create() { seen.Set(7) }

//tealgo:bare call OptIn
func Join() { mark.Set(txn.Sender, 5) }

// A bare call that needs a box.
//
//tealgo:bare call NoOp
func Touch() { notes.Set(txn.Sender, 1) }

//tealgo:method
func Nothing() uint64 { return 3 }

//tealgo:method
func Total(who []address) uint64 {
	sum := 0
	for i := range len(who) {
		sum += Balance(who[i])
	}
	return sum
}

// Its own account, another application and its account, an asset, a holding of
// another account and one of the caller, a local state, boxes and a payment.
//
//tealgo:method
func Mixed(other, coin uint64, holder address) uint64 {
	everywhere, _ := OtherGlobal[uint64](other, "seen")
	local, _ := OtherLocal[uint64](other, holder, "mark")
	sum := everywhere + local + mark.GetOr(holder, 0)
	theirs, known := AppParam(other, AppAddress)
	Assert(known, "no application")
	itxn.Submit(itxn.Payment{Receiver: theirs, Amount: 1, Fee: 0})
	held, _ := Holding(holder, coin, AssetBalance)
	mine, _ := Holding(txn.Sender, coin, AssetBalance)
	notes.Set(holder, held)
	notes.Set(txn.Sender, mine)
	return sum + held + mine + min(Balance(app.Address), 1)
}

// A box of up to 8,192 bytes counts for several references.
//
//tealgo:method
func Fill(n uint64) {
	Assert(BoxCreate("big", n), "it exists")
}

//tealgo:method
func Size() uint64 {
	n, _ := BoxLen("big")
	return n
}

//tealgo:method
func Refuse(who address) { Assert(Balance(who) == 1, "always") }

//tealgo:method
func Old(who account) uint64 { return Balance(Account(who)) }

type Refs interface {
	Old(who account) uint64
}

// An inner transaction has the separate lists, whatever the outer one has.
//
//tealgo:method
func Forward(target uint64, who address) uint64 {
	return Refs{ApplicationID: target, Fee: 0}.Old(who)
}

//tealgo:method
func Paid(deposit pay, who address) uint64 { return deposit.Amount + min(Balance(who), 1) }

//tealgo:clear
func Clear() bool { return true }
