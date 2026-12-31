# Guide by task

Build a savings contract, then use the [task index](#tasks) to work with storage, payments, application calls, authorization or tests. Each guide pairs a short example with a way to check it.

## A walk through the first contract

Open [savings.go](../starter/testdata/savings.go) alongside this guide. Anyone can deposit Algos into the application. Each account can withdraw only its own balance.

**Application declaration.** `//tealgo:app` makes the file an application. Clients display the preceding comment as its description.

**Method names.** Public entry points start with a capital letter. A client calls `Deposit` as `deposit`. Private functions start with a lowercase letter.

**Storage.** The application keeps `owner` and `paused` in global state. It stores each account’s balance in a separate box in the `balances` map. Each box increases the application’s minimum balance by `boxCost`.

**`Create`** runs once, when somebody creates the application. It writes every global value, because reading one that does not exist fails.

**`Deposit(payment pay)`** wants a payment directly before the call, in the same group. The network runs a group completely or not at all. Three tests make it safe: deposits are open, the payment comes from the caller, and **it goes to the contract**. Without the last one a caller could pay himself and still get the credit. The first deposit of an account also pays for its box. The very first one also pays the 100,000 microAlgos that the application account has to keep, unless somebody paid them before: `ledger.Spendable` is what the account has above its minimum balance. Without that line the last savers could not take out what is theirs.

**`Withdraw`** changes the state, then sends the money with an inner transaction. `Fee: 0` means that the caller pays the fee, so nobody can use up the contract by calling it often. The last withdrawal deletes the box and returns its cost.

**`Pause`** is for the owner. It stops deposits and not withdrawals, so nobody's money is locked.

**What is not there** matters too. No directive takes an update or a deletion, so both always fail.

The [test](../starter/savings_test.go) starts a node, creates the contract and calls it from two accounts. It also tests what must fail. Read it next, then change the contract, for example so that a deposit has a highest amount, and add the test for it.

## Test the savings contract

```sh
tealgo vet -avm 13 testdata/savings.go
```

This looks for the mistakes that cost contracts the most, such as a payment whose receiver nobody tests. The savings contract has none, so nothing is printed. Take the line with `payment.Receiver` out and run it again.

A **finding** is a mistake to repair. A **hint** is a question, for example whether really everybody may change a value. Answer it with a repair or, if it is meant so, with `//tealgo:allow RULE "reason"` above the function. The reason is for the next reader and cannot be empty. [Safety](../skills/tealgo/references/safety.md) has the rules and what the checks cannot see.

## Tasks

| Task | Page |
|---|---|
| **Language:** directives, types, functions, loops, errors, how it differs from Go | [The language in short](../skills/tealgo/references/language.md) |
| **Storage:** state, [boxes and what they cost](../skills/tealgo/references/storage.md#balance-of-boxes), [the price of a new box](../skills/tealgo/references/storage.md#price-of-a-new-box), [lists](../skills/tealgo/references/storage.md#lists) | [Storage](../skills/tealgo/references/storage.md) |
| **Payments and assets:** [receive](../skills/tealgo/references/payments.md#receive), [send](../skills/tealgo/references/payments.md#send), [fees](../skills/tealgo/references/payments.md#fees), [opt in and create an asset](../skills/tealgo/references/payments.md#assets-of-the-contract) | [Payments, assets and fees](../skills/tealgo/references/payments.md) |
| **Inner calls:** use another application, log [events](../skills/tealgo/references/calls.md#events), get a larger [budget](../skills/tealgo/references/calls.md#budget) | [Other applications](../skills/tealgo/references/calls.md) |
| **Signature programs:** an account that a program controls, [checks from the library](../skills/tealgo/references/signatures.md#checks-from-the-library) | [Signature programs](../skills/tealgo/references/signatures.md) |
| **Safety:** who may do what, [settings and owners](../skills/tealgo/references/safety.md#settings-and-a-new-owner), findings and hints | [Safety](../skills/tealgo/references/safety.md) |
| **Tests:** calls, groups, refusals, time, costs | [Tests](../skills/tealgo/references/testing.md) |
| **Clients and deployment** | [Clients and deployment](../skills/tealgo/references/deploy.md) |
| **Something fails** | [Errors and repairs](../skills/tealgo/references/errors.md) |

The pages are in the directory of the [skill](../skills/tealgo) for coding agents, because people and agents read the same ones.

## Coming from another language

| You know | In TealGo |
|---|---|
| Solidity `mapping` | `BoxMap[K, V]("prefix")`. A missing entry fails and is not zero |
| `msg.sender`, `msg.value` | `txn.Sender`, and a parameter of type `pay` for the money |
| `require(x, "text")` | `Assert(x, "text")` |
| `constructor` | `//tealgo:create` |
| `view` | `//tealgo:readonly` |
| `modifier onlyOwner` | A private function that you call first, or `tealgo/access` of the [library](STDLIB.md#owner-roles-and-pause) |
| Python `self.x = GlobalState(...)` | `var x = Global[uint64]("x")` |
| `itxn.Payment(...).submit()` | `itxn.Submit(itxn.Payment{...})` |

A contract in Algorand Python can also stay as it is and be [built with tealgo-py](PYTHON.md).

For one rule in full, search the [specification](TealGo.md) or the [index of built-ins](INTRINSICS.md#signatures).
