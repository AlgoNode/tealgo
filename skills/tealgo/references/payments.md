# Payments, assets and fees

Amounts are in microAlgos, or in the smallest unit of the asset.

## Receive

### Check a payment

A method takes a payment or transfer as a parameter. It is the transaction directly before the call in the same group. [guard](../../../docs/STDLIB.md#guard) checks the sender, the receiver, the asset, the exact amount, and that it closes and rekeys nothing:

```go
import "tealgo/guard"

var (
	token    = Global[uint64]("token") // the asset that this contract accepts
	paid     = BoxMap[address, uint64]("p")
	deposits = BoxMap[address, uint64]("d")
)

//tealgo:method
func Buy(payment pay) {
	guard.Payment(payment, txn.Sender, app.Address, 5_000_000)
	paid[txn.Sender] = paid.GetOr(txn.Sender, 0) + 5_000_000
}

//tealgo:method
func Deposit(transfer axfer) {
	amount := transfer.AssetAmount // any amount, so it is compared with itself
	Assert(amount > 0, "nothing")
	guard.AssetTransfer(transfer, txn.Sender, app.Address, token, amount)
	deposits[txn.Sender] = deposits.GetOr(txn.Sender, 0) + amount
}
```

- **Without `guard` test the receiver always, and the asset too for a transfer.** Otherwise a payment to oneself counts. Credit the `Sender` of the payment, or test that it is `txn.Sender`.
- **A payment with `CloseRemainderTo: app.Address` brings all that the payer has.** `Amount` does not show the rest, so nobody gets credit for it. A transfer has `AssetCloseTo` for that. `guard` refuses both.
- The compiler makes sure that each transaction serves one parameter. Do not read the group with a fixed index.
- Money that arrives without a call is not seen. The balance of the account is no record of deposits.

## Send

To send an asset from the application account, use [send.Asset](../../../docs/STDLIB.md#send). Check who can initiate the transfer and how the group covers the inner fee.

```go
//tealgo:method
func Refund(id uint64, amount uint64) {
	who := txn.Sender
	Assert(who == app.Creator, "only the creator")
	itxn.Submit(itxn.Payment{Receiver: who, Amount: amount, Fee: 0})
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: who, Amount: amount, Fee: 0})
}
```

Several literals in one `itxn.Submit(a, b)` are one inner group.

### Pay somebody who does not call

Such a payment can fail, and the whole call with it:

- The receiver of an asset has not opted in, or has left the asset.
- The receiver of Algos would have less than its minimum balance. An empty account cannot get less than 100,000 microAlgos.

**The receiver can bring this about on purpose**, by closing the account or leaving the asset. So a refund to the last bidder inside of the next bid can block the auction for everybody. Write down what you owe, and let each one collect it:

```go
var owed = BoxMap[address, uint64]("o") // a new box needs 18,900 microAlgos, take them from the caller

func owe(who address, amount uint64) { owed[who] = owed.GetOr(who, 0) + amount }

//tealgo:method
func Collect() uint64 {
	amount := owed[txn.Sender] // fails if nothing is owed
	delete(owed, txn.Sender)
	itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: amount, Fee: 0})
	return amount
}
```

The package `tealgo.dev/x/claims` of [tealgo-x](https://github.com/AlgoNode/tealgo-x) does this for Algos and assets. If the task wants the refund in the same call, say in the comment of the contract how the others get out when it fails.

## Fees

Every inner transaction names its `Fee`.

- **`Fee: 0`**: the caller pays. The call must then carry the minimum fee for itself and for each inner transaction, now 1,000 microAlgos each: 2,000 for `withdraw` in the starter. In a test this is the number behind the account: `app.Do(ann, 2, "withdraw", 5)`.
- `Fee: itxn.DefaultFee()` takes from the contract what the group has not paid. Anybody who can call the method can then drain it.

## Assets of the contract

An application account must opt in before it can receive an asset. That raises its minimum balance by 100,000 microAlgos.

```go
import "tealgo/guard"

var gold = Global[uint64]("gold")

//tealgo:method
func Accept(id uint64, payment pay) {
	Assert(txn.Sender == app.Creator, "only the creator")
	guard.Payment(payment, txn.Sender, app.Address, 100_000) // balance for the asset
	itxn.Submit(itxn.AssetTransfer{Asset: id, Receiver: app.Address, Amount: 0, Fee: 0}) // opt-in
}

//tealgo:method
func Mint() uint64 {
	Assert(txn.Sender == app.Creator && !gold.Exists(), "once, by the creator")
	itxn.Submit(itxn.AssetConfig{Total: 1_000_000, Decimals: 2, Name: "Gold", UnitName: "GLD", Manager: app.Address, Fee: 0})
	gold = InnerField(0, CreatedAssetID)
	return gold
}
```

A later `AssetConfig` with `Asset` must name all four addresses, because one that is left out is removed for ever. Without any address it destroys the asset. An ID of zero fails the call.

**Whoever has the clawback or freeze role of an asset can empty or block any account that holds it**, also that of your application. Look at `AssetParam(id, AssetClawback)` and `AssetFreeze` before you accept an asset, or say so in the contract.

What does the contract hold? `units, ok := Holding(app.Address, id, AssetBalance)`. Is an account opted in? The `ok` of the same call.

## Close

`CloseRemainderTo` in a payment and `AssetCloseTo` in a transfer send **everything** that is left. Use them only when the contract ends, after all that belongs to users is paid out:

```go
var users = Global[uint64]("users")

//tealgo:bare call DeleteApplication
func Destroy() {
	Assert(txn.Sender == app.Creator, "only the creator")
	Assert(users == 0, "still in use")
	itxn.Submit(itxn.Payment{Receiver: app.Creator, Amount: 0, CloseRemainderTo: app.Creator, Fee: 0})
}
```

[closing](../../../docs/STDLIB.md#closing) of the library does the same in one call, `closing.Asset(id, to, 0)` and `closing.Account(to, 0)`, and fails if `to` is the zero address. The ledger reads that one as "do not close", so with the literal the call succeeds and nothing leaves.

Delete the boxes first. The balance of a box that remains in a deleted application is lost.

Tokens that live in a contract (ARC-200), Smart ASAs and safe transfers are in the [library](../../../docs/STDLIB.md#arc-200-tokens). The token of the example lets the caller pay for the box of an approval. Keep that, or anybody can lock the Algos of the application. Transfers and mints to the zero address fail with `ERR:Receiver`. To destroy tokens, call `arc200.Burn`.
