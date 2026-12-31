---
name: tealgo
description: Write, change, test or review Algorand smart contracts and signature programs in TealGo, the typed language with Go syntax that the command tealgo builds. Use it for sources with //tealgo: directives, and when someone wants an Algorand contract in Go or TealGo. Not for PyTeal, Algorand Python, TEALScript or ordinary Go.
license: MIT
---

# TealGo

`REPO` below is the root of this plugin, two directories above the one with this file. It is a copy of the TealGo repository with the compiler, the documents and the package for contract tests. An update of the plugin can move it, so a project that stays needs a clone of the repository as its `REPO`.

## Compile your first contract

Build [Counter](../../examples/golden/testdata/beginner/counter.go) from the checkout root. No node or account is required.

```sh
work=$(mktemp -d "$HOME/tealgo-check.XXXXXX")
go run ./cmd/tealgo build -avm 14 -o "$work/counter" examples/golden/testdata/beginner/counter.go
head "$work/counter/approval.teal"
```

Read static bounds in `manifest.json`. The [signed scenario](../../examples/golden/README.md#first-run) measured 49 of 700 units for `increment`. Measure again after edits.

## Choose the right reference

- Start an application with `//tealgo:app`. Use the [language reference](../../docs/TealGo.md) for entry points, storage and types.
- Use `tealgo/` imports for the [21 standard packages](../../docs/STDLIB.md#package-index). Golden examples need no others.
- [CryptoLab](https://github.com/AlgoNode/tealgo-cryptolab) is an unaudited experiment. Use `tealgo get`. Keep proof preparation and wallet code off chain.
- [Algorand Python](../../docs/PYTHON.md).
- See [build output](../../docs/BUILD.md) and [diagnostics](../../docs/INTRINSICS.md#diagnostics) for compiler errors.

## Common errors

| What failed | What to check |
|---|---|
| An entry point reports `E_NAME` | Capitalize the function, for example `Increment`. The client still calls `increment`. |
| A transaction field reports `E_NAME` | Write `txn.Sender` without parentheses. |
| A call reports `E_TYPE` | Compare the expected type with the argument. Use `Itob(x)` for the eight-byte encoding of a uint64. |
| A build refuses its destination | Choose a new output directory. Keep the existing build for comparison. |

More: [errors and repairs](references/errors.md).


Use Go syntax. Each contract file is one application or signature program.

## Set up

```sh
REPO="$PWD"
work=$(mktemp -d "$HOME/tealgo-savings.XXXXXX")
go build -C "$REPO" -o "$work/tealgo" ./cmd/tealgo
export PATH="$work:$PATH"
eval "$("$REPO/tealtest/node.sh")"                         # gets a node for tests, sets TEALGO_ALGOD
cp -r "$REPO/starter" "$work/savings"
cd "$work/savings"
go mod edit -replace github.com/AlgoNode/tealgo="$REPO" -replace github.com/AlgoNode/tealgo/tealtest="$REPO/tealtest"
```

The first build and run of `node.sh` need the network. Later the tests find the node by themselves. A project with editor settings and CI: [`tealgokit init`](../../docs/KIT.md#new-project). Contracts stay below `testdata/`, where Go does not compile them.

## The loop

```sh
build=$(mktemp -d "$PWD/build.XXXXXX")
tealgo build --strict -avm 13 -o "$build/out" testdata/savings.go
go test ./...
jq -r '.routes[] | [.signature, .resources.cost, .uncheckedCaller] | @json' "$build/out/manifest.json"
```

1. **Build.** Check [repairs](references/errors.md) for a diagnostic. Use `-avm 13` for consensus v43. The AVM 14 examples use a private node with the Future protocol. Check your target before deployment.
2. **Vet.** `--strict` runs the checks of `tealgo vet` too and writes nothing if there is a finding. A *finding* is a mistake: repair it. A *hint* asks whether something is meant. Answer each with a repair or, if it is meant, with `//tealgo:allow RULE "reason"` above the function. The reason says why nobody loses anything. It is never empty, and never there only to silence the hint: [safety](references/safety.md).
3. **Test** each method on the node, and each refusal: [tests](references/testing.md).
4. **Read the manifest.** The last command shows static cost bounds and unchecked callers. Measure actual costs with a signed ledger test.
5. Go through the [security list](#before-you-finish).

## A complete contract

`starter/testdata/savings.go` has storage, a box for each account, a payment in, an inner transaction, an event and an access check:

```go
// Package savings keeps Algos for anyone, the amount of each account in a box
// of its own.
//
//tealgo:app
package savings

import "tealgo/ledger"

// boxCost is the minimum balance that one box adds to the application account:
// 2,500 and 400 for each byte of its name (1 + 32) and of its value (8).
const boxCost uint64 = 2_500 + 400*(1+32+8)

var (
	owner    = Global[address]("owner")
	paused   = Global[uint64]("paused") // until this time nobody can deposit
	balances = BoxMap[address, uint64]("b")
)

// Paid is logged when Algos leave the contract.
type Paid struct {
	To     address
	Amount uint64
}

//tealgo:create
func Create() {
	owner = txn.Sender
	paused = 0
}

// Deposit takes the payment directly before the call. The first one of an
// account also pays for its box, the very first one also for the application.
//
//tealgo:method
func Deposit(payment pay) uint64 {
	Assert(global.LatestTimestamp >= paused, "deposits are paused")
	Assert(payment.Sender == txn.Sender, "payment from another account")
	Assert(payment.Receiver == app.Address, "payment to another account")
	amount := payment.Amount
	held, known := balances[payment.Sender]
	if !known {
		amount = min(amount, ledger.Spendable(app.Address)) // the minimum stays
		Assert(amount > boxCost, "too little for a new account")
		amount -= boxCost
	}
	held += amount
	balances[payment.Sender] = held
	return held
}

// Withdraw pays the caller. The last withdrawal gives the cost of the box back.
//
//tealgo:method
func Withdraw(amount uint64) uint64 {
	who := txn.Sender
	held := balances[who] // fails without a box
	Assert(amount > 0 && amount <= held, "amount")
	held -= amount
	if held == 0 {
		delete(balances, who)
		amount += boxCost
	} else {
		balances[who] = held
	}
	itxn.Submit(itxn.Payment{Receiver: who, Amount: amount, Fee: 0}) // the caller pays the fee
	Emit(Paid{To: who, Amount: amount})
	return held
}

// Pause stops deposits until a time. Withdrawals always work.
//
//tealgo:method
func Pause(until uint64) {
	Assert(txn.Sender == owner, "only the owner")
	paused = until
}

//tealgo:readonly
func Balance(who address) uint64 { return balances.GetOr(who, 0) }

//tealgo:clear
func Clear() bool { return true }
```

The core of its test, `starter/savings_test.go`:

```go
	node := tealtest.StartAVM(t, 13) // consensus v43 on the pinned node
	contract := tealtest.BuildWith(t, "testdata/savings.go", compiler.Options{AVM: 13, Vet: true})
	for _, f := range contract.Vet { // what tealgo vet says, also the hints
		t.Error(f)
	}
	owner, ann := node.Account(t, 10_000_000), node.Account(t, 10_000_000)
	app, err := node.Create(contract, owner, "create")
	if err != nil {
		t.Fatal(err)
	}

	// Do names the boxes. Its number is that of minimum fees: one for the call
	// and one for each inner transaction.
	pay := func(amount uint64) any { return node.Payment(t, ann, app.Address(), amount) }
	if held, err := app.Do(ann, 1, "deposit", pay(1_118_900)); err != nil || held != uint64(1_000_000) {
		t.Fatal(held, err)
	}
	// ...
	refused := func(want string, err error) {
		t.Helper()
		var f *tealtest.Failure
		if !errors.As(err, &f) || f.Message != want {
			t.Errorf("want %q, got %v", want, err)
		}
	}
	_, err = app.Do(ann, 2, "withdraw", 600_001)
	refused("amount", err)
```

## Not as in Go

- **Fields** have no parentheses: `txn.Sender`, `global.LatestTimestamp`, `app.Address`.
- **Numbers** are `uint64` unless you say otherwise. Overflow, a result below zero and division by zero fail the call, for every width. Use `MulDiv(a, b, c)` for `a*b/c`. No conversion cuts off: `Narrow[uint8](../../x)` fails if x does not fit.
- **Failures** undo the whole group. There are no error values: `Assert(ok, "text")` or `panic("text")`.
- **Storage** is declared outside of functions: `Global`, `Local`, `Box`, `BoxMap`, `GlobalMap`, `LocalMap`. Reading what does not exist **fails**. Use `v, ok := m[k]` or `m.GetOr(k, 0)`. `m[k] += x` needs an entry.
- **A map in storage** has no `len` and no `range`. `rows[k].Field = x` is an error: copy the record, change it, write it back, or use `rows.Part(k).Field = x` for a box.
- **Names** cannot be used twice in nested scopes, except in `else if`.
- **Text** in quotes is `bytes`, and a `string` where one is expected, as in `name == "x"`. `bytes(s)` or `[]byte(s)` converts it. `range` goes over bytes, not over a string.
- **Types with a name**, such as `type Role string`, do not mix with the type behind them: `Role(s)`, `string(r)`. Clients see that type. `type ID = uint64` is only another name.
- **Loops** count up. There is no recursion, closure, goroutine, pointer value or package of Go. Imports are `tealgo/...` ([library](../../docs/STDLIB.md)) packages of your own module or of [`tealgo get`](../../docs/BUILD.md#packages-of-other-repositories).
- **Records and arrays** are values. `xs = append(xs, v)` copies.
- **Inner transactions** are literals and always name a `Fee`. `Fee: 0` lets the caller pay.
- **Methods**: `//tealgo:method`, `//tealgo:readonly`, `//tealgo:create`, and one `//tealgo:clear`. Their functions have a capital letter, and all others a small one. Clients call `Deposit` as `deposit`. Actions such as opt-in, update and delete always fail unless a [directive](references/language.md#entry-points) takes them.

## Which page for what

Read only what the task needs.

| Task | Page |
|---|---|
| Directives, types, functions, records, loops, errors, shared packages | [language.md](references/language.md) |
| State, boxes, maps, lists, the balance they need | [storage.md](references/storage.md) |
| Receive and send Algos and assets, fees, opt-in, closing | [payments.md](references/payments.md) |
| Call or create other applications, events, more budget | [calls.md](references/calls.md) |
| A signature program (LogicSig), `tealgo/lsig` | [signatures.md](references/signatures.md) |
| Who may do what, owners, settings, the rules of `tealgo vet` | [safety.md](references/safety.md) |
| Tests, groups, time, refusals | [testing.md](references/testing.md) |
| A message of the compiler or the node | [errors.md](references/errors.md) |
| Clients and deployment | [deploy.md](references/deploy.md) |
| Tokens, owners, roles, pause, wide math | [STDLIB.md](../../docs/STDLIB.md) |
| Larger examples: a market, deposits with rewards | [exchange.go](../../examples/testdata/exchange.go), [pledges.go](../../examples/testdata/pledges.go) |

The [specification](../../docs/TealGo.md) is long. Search it for a name instead of reading it: `rg -n 'EnsureBudget' "$REPO/docs"`.

## Before you finish

`tealgo vet` prints nothing, and you can defend the reason of each `//tealgo:allow`. It does not see everything, so ask yourself:

- Who may call each method? Test `txn.Sender` where not everybody may.
- A payment or transfer argument: is the **receiver** `app.Address`, the **asset** the expected one, the **amount** what you count, and the **sender** the one who gets the credit?
- Is a balance or a value of another application read again after an inner transaction that can change it?
- Does each inner transaction have `Fee: 0`, so that nobody can empty the contract through fees?
- Who pays for each new box, and does the one who deletes it get that back?
- Are lists and loops bounded with an `Assert`?
- Division rounds down. Is that in favour of the contract?
- Can funds get stuck? Is there a way out for each deposit, also while paused?
- Update, delete, `CloseRemainderTo` and `RekeyTo`: only if the task asks for it, and only for the owner.
- One test for each `Assert`, and one for each limit: zero, the highest value, twice in a row, another account.

Say in your answer what you did not test. Nobody has audited the compiler or your contract.
