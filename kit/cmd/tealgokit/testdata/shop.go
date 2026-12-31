// Package shop has a method for each thing that a caller can need.
//
//tealgo:app local=1,0
package shop

var (
	items  = BoxMap[uint64, Item]("i")
	visits = Local[uint64]("v")
)

var (
	errPrice  = errors.New("the price is zero")
	errClosed = errors.Logged("Closed", "the shop is closed")
)

type Item struct {
	Name  string
	Price uint64
	Owner address
	Code  [2]byte
}

type Offer struct {
	Item  Item
	Sizes []uint64
	Open  bool
}

// Put stores an item.
type Stored struct {
	ID   uint64
	Item Item
}

//tealgo:create
func Create() {}

//tealgo:bare call NoOp
func Ping() { Log("ping") }

//tealgo:bare call OptIn
func Enter() { visits = 1 }

//tealgo:method call OptIn
func Join(times uint64) uint64 { visits = times; return visits }

//tealgo:method call CloseOut
func Leave() uint64 { return visits }

//tealgo:method
func Put(id uint64, offer Offer) Item {
	Assert(offer.Item.Price > 0, errPrice)
	Assert(offer.Open, errClosed)
	items[id] = offer.Item
	Log("put")
	Emit(Stored{ID: id, Item: offer.Item})
	return offer.Item
}

//tealgo:readonly
func Get(id uint64) Item { return items[id] }

//tealgo:method
func Buy(payment pay, coins axfer, note string) (uint64, uint64) {
	Assert(payment.Receiver == app.Address && coins.AssetReceiver == app.Address, "receiver")
	Assert(note != "", "note")
	return payment.Amount, coins.AssetAmount
}

//tealgo:method
func Tip(payment pay) uint64 { return payment.Amount }

//tealgo:method
func Hold(coin uint64) {
	itxn.Submit(itxn.AssetTransfer{Asset: coin, Receiver: app.Address, Amount: 0, Fee: 0})
}

// Share sends each account the same and reads what it holds of an asset.
//
//tealgo:method
func Share(to []address, amount uint64, coin uint64) uint64 {
	held := 0
	for _, who := range to {
		itxn.Submit(itxn.Payment{Receiver: who, Amount: amount, Fee: 0})
		n, _ := Holding(who, coin, AssetBalance)
		held += n
	}
	return held
}

// Wide counts the items that are there and the visits of accounts, and works.
//
//tealgo:method
func Wide(ids []uint64, who []address, rounds uint64) (uint64, uint64) {
	n, sum := 0, 0
	for _, id := range ids {
		if items.Exists(id) {
			n++
		}
	}
	for _, one := range who {
		sum += visits[one]
	}
	_ = work(rounds)
	return n, sum
}

//tealgo:method
func Refs(who account, coin asset, other application) (address, uint64) {
	total, _ := AssetParam(AssetID(coin), AssetTotal)
	for i := range 7 {
		if items.Exists(i + 2) {
			total++
		}
	}
	return Account(who), total + ApplicationID(other)
}

// Ask calls Shut of another application.
//
//tealgo:method
func Ask(other uint64) {
	itxn.Submit(itxn.ApplicationCall{ApplicationID: other, ApplicationArgs: []bytes{Selector("shut()void")}, Fee: 0})
}

//tealgo:method
func Shut() { panic(errClosed) }

// Work costs about 200 for each round.
//
//tealgo:method
func Work(rounds uint64) uint64 { return work(rounds) }

// Slow may cost more than a group can have, since nobody sends it.
//
//tealgo:readonly
func Slow(rounds uint64) uint64 { return work(rounds) }

func work(rounds uint64) uint64 {
	sum := bytes("")
	for i := 0; i < rounds; i++ {
		sum = Hash(sha512_256, sum)
	}
	return Len(sum)
}

//tealgo:method
func Fill(size uint64) {
	_ = BoxCreate("w", size)
	BoxReplace("w", 0, "full")
}

//tealgo:readonly
func Texts(all []string, flag bool, small uint8, data bytes, key [4]byte) (string, bytes, [4]byte) {
	Assert(flag && small == 7, "flag")
	return all[0], data, key
}

//tealgo:clear
func Clear() bool { return true }
