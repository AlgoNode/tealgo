// Package fixed is a price list with integers of unusual width and exact
// decimal prices.
//
//tealgo:app
package fixed

// The lowest price in dollars per token.
const floor ufixed64x6 = 0.01

// Offer packs its numbers into 19 bytes, a flag and a text.
type Offer struct {
	Amount uint40
	Price  ufixed64x6
	Until  uint48
	Open   bool
	Note   string
}

// Priced is logged for every new price.
type Priced struct {
	ID    uint24
	Price ufixed64x6
}

// Market is another copy of this contract.
type Market interface {
	Quote(id uint24) (ufixed64x6, uint40)
	Add(rates [3]ufixed72x9, rate ufixed72x9, at uint64) [3]ufixed72x9
}

var offers = BoxMap[uint24, Offer]("o")

//tealgo:bare create NoOp
func Start() {}

//tealgo:method
func List(id uint24, amount uint40, price ufixed64x6, until uint48, note string) {
	Assert(0 < id && amount != 0, "empty")
	Assert(price >= floor && 1_000.0 > price, "price")
	save(id, Offer{Amount: amount, Price: price, Until: until, Open: price != 999.999999, Note: note})
}

func save(id uint24, offer Offer) {
	offers[id] = offer
	Emit(Priced{ID: id, Price: offer.Price})
}

//tealgo:readonly
func Quote(id uint24) (ufixed64x6, uint40) {
	offer := offers[id]
	Assert(offer.Open, "closed")
	return offer.Price, offer.Amount
}

// Cost of some tokens in millionths of a dollar. It is exact.
//
//tealgo:readonly
func Cost(id uint24, tokens uint40) uint64 {
	return Narrow[uint64](tokens) * Scaled(offers[id].Price)
}

// Lift a price by some millionths of a dollar.
//
//tealgo:method
func Lift(id uint24, millionths uint64) ufixed64x6 {
	offer := offers[id]
	offer.Price = FromScaled[ufixed64x6](Scaled(offer.Price) + millionths)
	offer.Amount = Narrow[uint40](Narrow[uint64](offer.Amount) + 1)
	save(id, offer)
	return offer.Price
}

// Replace the rate at a position and halve the last one, rounded down.
//
//tealgo:readonly
func Add(rates [3]ufixed72x9, rate ufixed72x9, at uint64) [3]ufixed72x9 {
	rates[at] = rate
	rates[2] = FromScaled[ufixed72x9](Narrow[uint72](Big(Scaled(rates[2])) / Big(2)))
	return rates
}

//tealgo:method
func Ask(market uint64, id uint24) (ufixed64x6, uint40) {
	price, amount := Market{ApplicationID: market, Fee: 0}.Quote(id)
	return price, amount
}

//tealgo:method
func Relay(market uint64, rate ufixed72x9, at uint64) [3]ufixed72x9 {
	return Market{ApplicationID: market, Fee: 0}.Add([3]ufixed72x9{1.5, rate, 4_722_366_482_869.645213695}, 0.000000001, at)
}

//tealgo:clear
func Clear() bool { return true }
