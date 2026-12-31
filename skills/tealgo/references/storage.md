# Storage

To store a value in a box, use `Box[T]` for one key or `BoxMap[K, V]` for many. Check the [minimum balance](#balance-of-boxes) before creating a box. For a small value shared by all callers, consider global state instead.

The names in quotes below are the keys on the chain.

| Declaration | One value for | Limit | Who pays the minimum balance |
|---|---|---|---|
| `Global[T]("k")` | The application | 64 entries in all | The creator, at the creation |
| `Local[T]("k")` | Each account that opted in | 16 entries | The account |
| `GlobalMap[K, V]("p")`, `LocalMap[K, V]("p")` | Each key | The same entries | The same |
| `Box[T]("k")` | The application | 32,768 bytes | The application account |
| `BoxMap[K, V]("p")` | Each key | No limit on the number | The application account |

- **Data of users belongs into a `BoxMap`.** An account can always clear its local state, so never keep a debt there.
- `Global` and `Local` hold `uint64`, `bytes`, `address` and number types, but no `bool`: use a `uint64` with 0 and 1, or a box. Key and value together have at most 128 bytes. For a record use a box, or `Encode` it into `bytes`.
- The build counts `Global` and `Local`. The two state maps need a reservation: `//tealgo:app global=10,2` reserves ten numbers and two byte values in all, the plain `Global` values included. It cannot grow after the creation.

## Read and write

```go
type Order struct {
	Owner  address
	Amount uint64
	Open   bool
}

var (
	total  = Global[uint64]("total")
	best   = Global[address]("best")
	points = BoxMap[address, uint64]("p")
	orders = BoxMap[uint64, Order]("o")
)

//tealgo:create
func Create() {
	total = 0 // write every Global here, because reading a missing one fails
	best = Zero()
}

//tealgo:method
func Add(id uint64, amount uint64) uint64 {
	who := txn.Sender
	points[who] = points.GetOr(who, 0) + amount // the entry may be new
	total += amount                             // must exist

	o, known := orders[id]
	if !known {
		o = Order{Owner: who, Open: true} // other fields are zero
	}
	Assert(o.Owner == who && o.Open, "not your order")
	o.Amount += amount // orders[id].Amount += amount does not build
	orders[id] = o
	return o.Amount
}

//tealgo:method
func Finish(id uint64) {
	Assert(orders[id].Owner == txn.Sender, "not your order") // fails without an entry
	orders.Part(id).Open = false                             // writes this field only
}

//tealgo:method
func Remove(id uint64) {
	Assert(orders[id].Owner == txn.Sender, "not your order")
	delete(orders, id)
}

//tealgo:readonly
func PointsOf(who address) uint64 { return points.GetOr(who, 0) }
```

| Want | Write |
|---|---|
| A value that must exist | `m[k]`, `total` |
| A value that may be missing | `v, ok := m[k]`, `m.GetOr(k, 0)`, `m.Exists(k)`, `total.GetOr(0)` |
| Remove | `delete(m, k)`, `total.Delete()`, for a single box `_ = list.Delete()` |
| Local state of the sender, of another account | `credits`, `credits[who]` |
| A key of two parts | A record: `BoxMap[Pair, uint64]("x")` |
| A key that is too long, such as two addresses: prefix and key have at most 64 bytes | Its hash: `BoxMap[[32]byte, uint64]("x")` with the key `Decode[[32]byte](Hash(sha512_256, AddressBytes(a)+AddressBytes(b)))`. Keep the prefix |

## Balance of boxes

A box adds **2,500 + 400 × (bytes of the name + bytes of the value)** microAlgos to the minimum balance of the application account, and gives them back when it is deleted. The name is the prefix and the encoded key: `"p"` and an address are 33 bytes. The account itself needs 100,000 before its first box or transfer.

Decide who pays. As a rule the call that creates the box brings a payment for it, and the call that deletes it returns the amount. The [starter contract](../../../starter/testdata/savings.go) does that.

`SizeOf[Order]()` is the size of a value, so the cost can be a constant:

```go
type Entry struct {
	Owner  address
	Amount uint64
}

const entryCost = 2_500 + 400*(1+8+SizeOf[Entry]()) // prefix of one byte, uint64 as key

var entries = BoxMap[uint64, Entry]("e")
```

### Price of a new box

If the size of the box is not known before, read the minimum balance before and after it is written. The difference is the price:

```go
import "tealgo/guard"

type Note struct {
	Paid uint64 // what Remove gives back
	Text bytes
}

var notes = BoxMap[address, Note]("n")

//tealgo:method
func Save(payment pay, text bytes) {
	guard.Payment(payment, txn.Sender, app.Address, payment.Amount)
	Assert(!notes.Exists(txn.Sender), "one note for each account")
	before := MinBalance(app.Address)
	notes[txn.Sender] = Note{Paid: payment.Amount, Text: text}
	Assert(payment.Amount >= MinBalance(app.Address)-before, "does not pay for the box")
}

//tealgo:method
func Remove() {
	paid := notes[txn.Sender].Paid
	delete(notes, txn.Sender)
	itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: paid, Fee: 0})
}
```

If a standard fixes the parameters, as `arc200_approve` of ARC-200, the payment cannot be one of them. Then check the transaction directly before the call with `guard.Payment(Group(txn.GroupIndex-1), …)`: [who pays for the boxes of a token](../../../docs/STDLIB.md#arc-200-tokens).

Everything between the two reads counts, also an asset or application that is created there. If storage shrinks between them, the subtraction fails.

**Do not measure a refund.** The network can change the price of storage, and a second measurement uses the new one. If the price doubles, a deposit of 18,900 comes back as 37,800, and the difference is the money of others. If it falls, the user loses. So store what was paid, as here, or take a constant for both ways.

## Lists

A map in storage cannot be listed or counted. Keep a counter and use it as the key:

```go
var (
	count = Global[uint64]("count")
	names = BoxMap[uint64, address]("n")
)

func push(who address) uint64 {
	id := count.GetOr(0)
	names[id] = who
	count = id + 1
	return id
}
```

A short list fits into one box. An assignment gives the box the size of the new value, and with it another minimum balance. `members.Set(list)` fails if the size differs:

```go
var members = Box[[]address]("members")

func join(who address) {
	list, _ := members.Get() // empty without the box
	Assert(len(list) < 30, "full")
	for _, m := range list {
		Assert(m != who, "member already")
	}
	members = append(list, who)
}
```

**A yes or no for each number** is one bit in `Box[[N]bool]`. With `var used = Box[[2048]bool]("used")` and a box from `used.Create()`, `used.Part()[i] = true` sets one. Write no code for bits.

A table with a fixed number of rows can fill a box of up to 32,768 bytes. It is created once and then used [in parts](../../../docs/TealGo.md#large-boxes-and-parts):

```go
type Seat struct {
	Holder address
	Price  uint64
}

var seats = Box[[500]Seat]("seats")

//tealgo:method
func Open() { Assert(seats.Create(), "open already") } // all zero

//tealgo:method
func Take(i uint64) {
	Assert(seats.Part()[i].Holder == Zero(), "taken")
	seats.Part()[i].Holder = txn.Sender
}
```

A call must name each box that it uses, and each reference allows 2,048 bytes of boxes to be read and written. A box of 20,000 bytes needs ten references. A call has room for 8, or for 16 with an [access list](../../../docs/ACCESS-LISTS.md). `app.Do` in the [tests](testing.md) finds what a call needs and uses such a list.
