# Other applications, events and budget

## Call a method

Declare what you need of the other application as an interface. The method after the literal takes the arguments and returns the decoded result.

```go
import "tealgo/ledger"

const oracle uint64 = 1234 // the application that this contract trusts

type Prices interface {
	Price(id uint64) (uint64, uint64)
	Report(payment pay, value uint64)
}

//tealgo:method
func Worth(id, amount uint64) uint64 {
	value, updated := Prices{ApplicationID: oracle, Fee: 0}.Price(id)
	Assert(global.Round-updated < 100, "old price")
	return MulDiv(value, amount, 1_000_000)
}

//tealgo:method
func Pass(value uint64) {
	Prices{ApplicationID: oracle, Fee: 0}.Report(itxn.Payment{Receiver: ledger.AccountOf(oracle), Amount: 1000, Fee: 0}, value)
}
```

- The methods have a capital letter: `Price` calls `price`. For another name put a line such as `//tealgo:method name=get_price` in front of it.
- **Fix the ID**, as a constant or in state that only the owner can set. If the caller names the application, it can answer anything.
- `tealgo interface app.arc56.json` writes the declaration from the file that describes the other application.
- `Fee: 0` as for [payments](payments.md#fees): the caller pays one more minimum fee for each inner transaction, also for those that the other application makes.
- The AVM refuses a call back into an application that is still running. Values that you read before an inner call can still be old after it. Read a balance again.
- Each inner call adds 700 units of budget.

To be called only by a certain application, test `app.CallerID`.

## Raw calls, creation

`itxn.ApplicationCall` sends arguments as bytes, for a method that is not known at the build. A contract can carry the program of another one and create it: [programs of other contracts](../../../docs/TealGo.md#programs-of-other-contracts).

## Events

An event is a record. `Emit` logs it in the form of ARC-28, and its comment and fields are in `contract.arc56.json`.

```go
// Sold is logged for every sale.
type Sold struct {
	Buyer address
	Price uint64
}

//tealgo:method
func Buy(price uint64) { Emit(Sold{Buyer: txn.Sender, Price: price}) }
```

A method and a record cannot have one name in the source. A token has both `Transfer` and `transfer`, so its method gets another name there, and `name=` keeps the one for clients:

```go
type Transfer struct {
	From, To address
	Amount   uint64
}

//tealgo:method name=transfer
func DoTransfer(to address, amount uint64) {
	Emit(Transfer{From: txn.Sender, To: to, Amount: amount})
}
```

One call has room for 32 logs and 1,024 bytes, with the result of the method. A contract cannot read events. Keep in storage what it needs itself.

## Budget

One application call has 700 units. All calls of a group share the sum. `resources.cost` in `out/manifest.json` is the highest cost of each method, and `calls` how many calls supply that.

**The AVM versions have different prices.** A `sha256` of 64 bytes costs 35 units on AVM 13, which MainNet runs today, and 9 on AVM 14. Boxes cost more on AVM 14. So build with `-avm 13` and with `-avm 14`, and compare the cost of each method in both manifests with 700. If a method needs more:

```go
//tealgo:method
func Many(list []uint64) (sum uint64) {
	Assert(len(list) <= 100, "at most 100")
	EnsureBudget(700+60*len(list), GroupCredit) // the caller pays for the calls that this makes, not in a readonly method
	for _, v := range list {
		sum += v
	}
	return
}
```

Before that, look for the reason. A loop over storage is dear, a sum that is kept up to date is cheap. Work that grows with the number of users belongs into one call for each user. A test shows what a call used, see [costs](testing.md#costs).
