# Safety

Most losses on Algorand come from a few mistakes. `tealgo vet` looks for them. Write the contract so that it has nothing to say.

```sh
tealgo vet -avm 13 testdata/savings.go
```

- **A finding** is sure enough to act on. Repair it. The exit code is 1.
- **A hint** is a question: is this meant? Answer each one, with a repair or with an [exception](#exceptions).
- **A hint on style** comes last and names a shorter line that does the same, such as `lsig.NoRekey()` or `tx.KindPayment`. Take it: `named-number`, `lsig-check`, `short-loop`, `shorter-form`. [What they look for](../../../docs/VET.md#style).
- No output and exit code 0 mean that no rule applies. It is no proof. Exit code 2 means that the source does not build.

## Write it right from the start

| If a method | then | Rules |
|---|---|---|
| takes a payment or a transfer as argument | test its `Receiver`, or `AssetReceiver`, against `app.Address`, and `XferAsset` against the asset that you expect. [`guard`](payments.md#receive) does it in one line | `group-receiver`, `group-asset` |
| pays an address from an argument, or an amount from an argument | test the caller, or pay `txn.Sender` what storage says that he has | `payout-address`, `open-payout` |
| sends an inner transaction | write `Fee: 0`. Never take a fee from an argument | `inner-fee`, `fee-choice` |
| updates or deletes the application, closes or rekeys an account | test the caller | `open-update`, `open-delete`, `close-address` |
| changes a setting, pauses, opens, accepts or sweeps, also **without any argument** | test the caller | `open-change`, `open-write` |
| sets the first owner | do it in `//tealgo:create`, not in a method that anybody can call first | `open-change` |
| counts the amount of `Group(i)` with `i` from an argument | take a parameter of type `pay` or `axfer`, or read `Group(txn.GroupIndex - 1)`, because two calls can name one payment | `group-place` |
| stores the ID of an asset or application from a `uint64` argument | `Assert(id > 255)`, or a parameter of type `asset` or `application`. A smaller number is a place in a list | `small-id` |
| opts in to an asset | test the caller, or take a payment for the balance that it locks | `any-asset` |
| deletes a box, or changes the local state of an account from an argument | test the caller, or use `txn.Sender` as the key | `open-box-delete`, `local-account` |
| stores a number that another method divides by | refuse zero where you store it | `zero-setting` |
| calculates a share | multiply first, or use `MulDiv(a, b, c)` | `divide-first` |
| loops over a list | limit the length where the list grows | `stored-loop` |
| takes two assets | test that they differ | `same-asset` |
| sends money and then uses a balance | read the balance after the inner transaction | `stale-read` |
| checks a signature | put a number into the message, and store that it is used | `any-signature` |
| keeps a debt or a ban | use a box. Everybody can clear his local state | `cleared-local` |

A test of the caller is one that depends on `txn.Sender`: a comparison with an address in storage, an entry such as `balances[txn.Sender]` that must exist, or `access.OnlyOwner()` of the [library](../../../docs/STDLIB.md#owner-roles-and-pause).

## Settings and a new owner

```go
var (
	owner = Global[address]("owner")
	next  = Global[address]("next")
	price = Global[uint64]("price")
)

//tealgo:create
func Create() {
	owner = txn.Sender
	next = Zero()
	price = 1_000_000
}

func onlyOwner() { Assert(txn.Sender == owner, "only the owner") }

//tealgo:method
func SetPrice(value uint64) {
	onlyOwner()
	Assert(value > 0, "price")
	price = value
}

// Offer names the next owner, who has to accept. So a wrong address does no harm.
//
//tealgo:method
func Offer(to address) {
	onlyOwner()
	next = to
}

//tealgo:method
func Accept() {
	Assert(txn.Sender == next, "not offered to you")
	owner = next
	next = Zero()
}
```

## Exceptions

Some methods are meant for everybody. Say why, above the function or the statement:

```go
var board = Global[bytes]("board")

//tealgo:allow open-write "anybody may write on the board, and only the last text counts"
//tealgo:method
func Write(text bytes) {
	Assert(len(text) <= 64, "length")
	board = text
}
```

The reason is for the person who reviews the contract. It says why nobody loses anything. "Checked" or "false positive" is no reason. If you cannot name one, repair the code. An empty reason does not build, and an exception that accepts nothing is a finding.

## What it cannot see

- **Whether a test is the right one.** Any test of the caller counts, also a wrong one.
- **What another application does**, and what other calls in the group test.
- **Some changes by everybody**: a method that stores a calculated value or calls another application. `uncheckedCaller` in the manifest lists all methods that change something without a test of the caller. Look at each.

So the [list before you finish](../../../AGENTS.md#before-you-finish) and the [tests of refusals](testing.md#refusals) stay necessary. All rules: [static checks](../../../docs/VET.md).
