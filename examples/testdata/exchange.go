// Package exchange is a market between two assets. The product of its two
// reserves never falls. Providers own shares, which are entries in boxes.
//
//tealgo:app global=6,1 extra=1
package exchange

import (
	"tealgo/asa"
	"tealgo/math"
	"tealgo/send"
)

const (
	whole  uint64 = 10_000
	locked uint64 = 1_000 // shares that nobody owns, so the first provider cannot distort the price
)

var (
	ErrAsset    = errors.New("wrong asset")
	ErrReceiver = errors.New("deposit goes elsewhere")
	ErrEmpty    = errors.New("market has no reserves")
	ErrLeast    = errors.New("less than the caller accepts")
)

// Traded is one exchange of the assets.
type Traded struct {
	Who  address
	Sold uint64
	In   uint64
	Out  uint64
}

type Pair struct {
	First  uint64
	Second uint64
}

var creator = Global[address]("creator")
var firstID = Global[uint64]("first")
var secondID = Global[uint64]("second")
var held = Global[uint64]("held")     // of the first asset
var against = Global[uint64]("held2") // of the second asset
var issued = Global[uint64]("issued")
var rate = Global[uint64]("rate")
var shares = BoxMap[address, uint64]("s")

//tealgo:create
func Create(fee uint64) {
	Assert(fee < whole/10, "fee is too high")
	creator = txn.Sender
	rate = fee
}

// Open opts in to both assets. The call pays the fees and the balance.
//
//tealgo:method
func Open(first, second uint64) {
	Assert(txn.Sender == creator, "only the creator")
	Assert(!firstID.Exists(), "market is open")
	Assert(first < second, "order of the assets")
	firstID, secondID = first, second
	held, against, issued = 0, 0, 0
	asa.OptIn(first)
	asa.OptIn(second)
}

// check looks at one deposit: what it is, where it goes and how much it is.
func check(id uint64, to address, amount, want uint64) {
	Assert(id == want, ErrAsset)
	Assert(to == app.Address, ErrReceiver)
	Assert(amount > 0, "deposit is empty")
}

// Join adds to both reserves and returns the new shares of the sender.
//
//tealgo:method
func Join(first, second axfer, least uint64) (made uint64) {
	a, b := first.AssetAmount, second.AssetAmount
	check(first.XferAsset, first.AssetReceiver, a, firstID)
	check(second.XferAsset, second.AssetReceiver, b, secondID)
	who := txn.Sender
	if issued == 0 {
		root := Narrow[uint64](BigSqrt(Big(a) * Big(b)))
		Assert(root > locked, "first deposit is too small")
		made = root - locked
		issued = root
	} else {
		made = min(MulDiv(a, issued, held), MulDiv(b, issued, against))
		issued += made
	}
	Assert(made >= least && made > 0, ErrLeast)
	held += a
	against += b
	shares[who] = shares.GetOr(who, 0) + made
	return
}

// Leave pays out the part of both reserves that belongs to the shares.
//
//tealgo:method
func Leave(amount uint64, least Pair) (paid Pair) {
	who := txn.Sender
	Assert(amount > 0, "no shares")
	left := shares[who]
	Assert(left >= amount, "not enough shares")
	paid.First = MulDiv(held, amount, issued)
	paid.Second = MulDiv(against, amount, issued)
	Assert(paid.First >= least.First && paid.Second >= least.Second, ErrLeast)
	if left == amount {
		delete(shares, who)
	} else {
		shares[who] = left - amount
	}
	issued -= amount
	held -= paid.First
	against -= paid.Second
	send.Asset(firstID, who, paid.First, 0)
	send.Asset(secondID, who, paid.Second, 0)
	return
}

// answer is what the market pays for an amount. The fee stays in the reserves.
func answer(in, from, to uint64) uint64 {
	net := in - math.MulDivCeil(in, rate, whole)
	return Narrow[uint64](Big(net) * Big(to) / (Big(from) + Big(net)))
}

//tealgo:method
func Swap(deposit axfer, least uint64) (out uint64) {
	Assert(issued.GetOr(0) > 0, ErrEmpty)
	sold, in := deposit.XferAsset, deposit.AssetAmount
	if sold == firstID {
		check(sold, deposit.AssetReceiver, in, firstID)
		out = answer(in, held, against)
		held += in
		against -= out
		send.Asset(secondID, txn.Sender, out, 0)
	} else {
		check(sold, deposit.AssetReceiver, in, secondID)
		out = answer(in, against, held)
		against += in
		held -= out
		send.Asset(firstID, txn.Sender, out, 0)
	}
	Assert(out >= least && out > 0, ErrLeast)
	Emit(Traded{Who: txn.Sender, Sold: sold, In: in, Out: out})
	return
}

// Give hands shares to another account.
//
//tealgo:method
func Give(to address, amount uint64) {
	from := txn.Sender
	Assert(to != from && to != Zero(), "receiver")
	left := shares[from] - amount
	if left == 0 {
		delete(shares, from)
	} else {
		shares[from] = left
	}
	shares[to] = shares.GetOr(to, 0) + amount
}

// Quote tells the price for an amount of one asset.
//
//tealgo:readonly
func Quote(id, in uint64) uint64 {
	switch id {
	case firstID:
		return answer(in, held, against)
	case secondID:
		return answer(in, against, held)
	}
	panic(ErrAsset)
}

//tealgo:readonly
func Reserves() (Pair, uint64) {
	return Pair{First: held, Second: against}, issued
}

//tealgo:readonly
func Of(who address) uint64 { return shares.GetOr(who, 0) }

//tealgo:clear
func Clear() bool { return true }
