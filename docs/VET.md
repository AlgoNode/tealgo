# Static checks: tealgo vet

`tealgo vet contract.go` looks for the mistakes that cost Algorand contracts the most. It reads the
typed form of the compiler with its source positions. There is no second parser, and nothing looks at
TEAL. The rules follow a list of public incidents and detectors.

## Design

**One analysis.** `explore` in `compiler/front/influence.go` already follows every path of a signature
program with symbolic values, through helpers, library packages and loops, and answers one question:
can the program accept although no test on the way depends on a field? `vet` asks the same question for
each entry of an application. A *place* is an instruction that relies on something, such as the read of
an amount. A place is reported if some path goes through it to an approval and no test on that path
depends on what the rule names. A test counts only if one of its ways cannot approve in the same manner.
A test for equality counts only if the way for unequal values is the refused one.

**Two levels.** A *finding* is sure enough to act on. A *hint* asks a question. `tealgo vet` prints both
and exits with 1 on findings. `tealgo build` prints findings on standard error, does not fail and writes
the same files. The language server shows both. [Hints on style](#style) are a group of their own. One function computes the list before a build writes
anything, so `tealgo build --strict` refuses on findings, with the same exceptions, and prints the hints too. It also refuses a program that
[fell back to the direct translation](BUILD.md#if-the-optimizer-is-wrong), which has no exception.

**Exceptions.** `//tealgo:allow RULE "reason"` above a function or a statement accepts what the rule says
about it. A missing reason is an error of the source. An exception that accepts nothing is reported like
a finding.

**Silence when unsure.** Where the analysis cannot follow, it reports nothing and says so if it gave up on
a whole method.

## Rules

| Rule | Level | Reported if a path to an approval | A path is fine if on it |
|---|---|---|---|
| `group-receiver` | finding | uses the amount of a group member in a test, a write or an inner transaction | `Receiver` or `AssetReceiver` of the member is tested, stored or used |
| `group-asset` | finding | does the same with `AssetAmount` | `XferAsset` of the member is tested, stored or used |
| `group-place` | finding | does the same with the amount of a member whose place comes from an argument | the place is compared for equality, or `GroupSize`, or the `GroupIndex` or `TxID` of the member is tested |
| `open-update`, `open-delete` | finding | updates or deletes the application | the caller is tested |
| `payout-address` | finding | pays more than zero to an address from an argument, or to the account of an application from one | the caller, the address or a payment to the contract is tested |
| `open-payout` | finding | pays the caller an amount from an argument, or what an account has | the caller, the exact amount or a payment to the contract is tested |
| `close-address` | finding | closes or rekeys an account to the caller or to an address from an argument | the caller or the address is tested |
| `local-account` | finding | changes the local state of an account from an argument | the caller or the account is tested |
| `fee-choice` | finding | sets the fee of an inner transaction from an argument | the caller is tested |
| `caller-constant` | finding | compares `txn.Sender` with the zero address | another test of the caller stands there |
| `unused-allow` | finding | an [exception](#exceptions) in the contract accepts nothing | |
| `inner-fee` | hint | leaves the fee of an inner transaction to the application | the caller is tested |
| `open-write` | hint | stores an argument as it is under a fixed key, so one caller decides for all | the caller or a payment to the contract is tested |
| `open-change` | hint | makes another [change that is rarely for everybody](#open-changes) | the caller or a payment to the contract is tested |
| `divide-first` | hint | multiplies the result of a division, other than by a power of two | the factor is the divisor, as in `a / b * b` |
| `cleared-local` | hint | passes a test of the caller's local state only because there is none | the test accepts both ways |
| `same-asset` | hint | pays two assets that the caller names | the two are compared, or one of them with a known asset |
| `stale-read` | hint | uses a balance, holding or value of another application that it read before an inner call | the value is subtracted from a new one |
| `any-signature` | hint | checks a signature of a message made only from arguments and constants | an argument is a key in state or boxes, such as a used number |
| `any-asset` | hint | opts the application in to an asset from an argument | the caller, the asset or a payment to the contract is tested |
| `open-box-delete` | hint | deletes a box under a key from an argument | the caller, the key or a payment to the contract is tested |
| `small-id` | hint | reads an asset or application by a number from an argument, or from state that takes one, and [keeps that number](#a-place-in-the-group-or-in-a-list) | the caller or the number is tested, or an inner transaction takes it |
| `zero-setting` | hint | stores a number from an argument that another method divides by | the number is tested |
| `stored-loop` | hint | loops as often as state says, and anybody can raise that | |
| `open-repeat` | hint | of a [signature program](#signature-programs) lets the account pay a fee, and anybody can take it again and again | the network, the rounds, a lease, another member of the group or no fee is asked for, or the account is closed |
| `constant-type` | hint | nothing of paths: every use of a constant of type bytes, mostly a [template](TealGo.md#template-variables), [takes it as a number or an address](#the-type-of-a-constant) | another use needs bytes |
| `too-large` | hint | an entry has too many paths to follow | |

**What counts as a test.** The caller is tested if a refusal depends on `txn.Sender` or on what storage
has under it. So `balances[txn.Sender] -= amount` is one, because it fails for everybody without a
balance. So are `access.OnlyOwner`, `guard.Payment` and `guard.AssetTransfer` of the
[library](STDLIB.md), without any special case: the analysis goes through them. A comparison by size, such
as `o.Amount < 100`, says nothing about an address next to it in the same argument.

### A place in the group or in a list

**`group-place`.** One transaction can hold many calls of one application. If each caller says which member is his
payment, several calls can name the same one, and each counts it. This also holds for `guard.Payment(Group(i), ...)` and
`guard.AssetTransfer(Group(i), ...)` with such an `i`. The repair is a parameter of type `pay` or `axfer`, or a fixed distance such as
`Group(txn.GroupIndex - 1)`. A test by size, such as `i < txn.GroupIndex`, leaves the choice and does not count. A record of
the used payments does: `Assert(!used.Exists(Group(i).TxID))`.

**`small-id`.** The AVM reads a [small number](TealGo.md#ledger-reads) in `AssetParam`, `Holding`, `AppParam` and the reads of
other applications as a place in the lists of the call. So `AssetParam(id, AssetTotal)` with 0 can answer for another asset.
That does no harm to a method that only returns the answer. The hint speaks if the same number is also stored or is a part
of a key, or if a method stores it in global state from where another one reads by it. `Assert(id > 255)` settles it, and so
does a parameter of type `asset` or `application`.

### The type of a constant

`constant-type` speaks about a constant such as `const receiver = Template[bytes]("RECEIVER")` if each use compares it with
`AddressBytes(...)` or makes an address of it with `AsAddress`. The same holds for a constant of 8 bytes that is only compared
with `Itob(...)`. The repair names the line to write, here `const receiver = Template[address]("RECEIVER")`. Then the build
refuses a value that is no address, and the number of an asset can be given as a number. One use that needs the bytes, such as a
hash or a joined text, keeps the hint silent, and so does a value of another length. On 31 December 2026 it had five places in
three of the 363 contracts here, all of them true and in old test programs. Three more places need the values of templates.

### Signature programs

`open-repeat` is about signature programs only. [The build](TealGo.md#decisions-about-the-account) refuses the worse mistakes,
and rules such as `group-receiver` and `any-signature` hold there too. `open-repeat` speaks if an approval depends on none of these: `global.GenesisHash`, `txn.LastValid`, `txn.FirstValid`,
`txn.Lease`, the ID of the transaction or the group, the sender or the amount of another member, `txn.Fee == 0`, or a close that
the program demands. Then everybody who has the program can send the same payment again, or one of 0, until the fees have used
up the account. A program that an account signed on TestNet also counts on MainNet. One of these tests is enough for silence, so
silence does not mean that the program limits all. `allow=fee` in the directive accepts the risk.

A program without a fee, such as [depositaddress.go](../examples/testdata/depositaddress.go), is silent, because the rule cannot
know whether its payments may repeat. It cannot know either whether an account signs the program or the program has an account of
its own, so it is a hint and no error.

### Open changes

`open-change` is about methods such as pause, open, accept and sweep, which often take no value at all. It speaks if
nothing on the way tests who calls and the method does one of these:

- sets a value in state or a box, under a fixed key, to a constant, to the caller or to another setting. A record
  counts as a constant only if all its fields are
- deletes a fixed key, or a key of the global state from an argument
- stores an argument under a key from an argument, also as a part of a record, or adds one there, such as the price
  of an asset
- creates, changes, destroys or freezes an asset
- closes an account, or pays out what it has to a known address
- pays the caller, or pays a known address an amount from an argument

It reports the first such place of a method, and none if another rule already says that nobody tests the caller
there. A calculated value is no such change, because a public refresh stores one. Neither is a counter that starts
again or a lock that opens again.

**Rules that are not there.** The kind of a group member needs no rule: the AVM reads zero for a field of
another kind, so a tested receiver or asset implies the kind. A deposit of another sender is no mistake
as such, because that sender has signed the group.

**Questions left out.** Two items of the list fit no rule that says something useful:

- **A missing key that reads as zero.** The language already asks: a plain read of a missing key fails, and
  `GetOr` names the value for it. The first form of the rule, a read whose flag nobody looks at, spoke at 160
  places in 61 of 174 contracts. We read twelve of them. In each the missing value meant zero on purpose, or
  failed at the next step because it has another kind or length.
- **A setter without limits.** Which limits are right depends on the contract. Any setter whose number has
  no test would be 66 places in 43 contracts. Left is the one case that is clear without knowing the
  contract, `zero-setting`.

A loop over an argument is no mistake either, because only the caller pays for it.

### What it cannot see

- **Intent.** A test of the caller counts whatever it compares with. `Assert(txn.Sender != blocked)` counts.
- **Equality of another part.** `Assert(o.Amount == 5)` counts for the whole argument, also for `o.To`.
- **Tests in other places.** What a called application or another call in the group checks is unknown. The one
  exception: a caller who is handed to an inner call as an argument counts as tested there.
- **Other changes by everybody.** A method without a test of the caller is silent if it only stores a calculated
  value, stores a constant under a key from an argument, or calls another application. The
  manifest lists such methods under [`uncheckedCaller`](BUILD.md#methods-open-to-everybody), except in a router
  written by hand.
- **Other senders.** `Group(i).Sender` counts as the caller, because that account has signed too. A test that
  compares it with an account of the application passes as a test of the caller.
- **A fixed place in the group.** `Group(0).Amount` is silent, although two calls of one group can count that payment too.
  Many contracts take the first member and test the size of the group in another method. Prefer the distance to the own place.
- **Numbers in boxes.** `small-id` follows a number through global state only, and none that the caller of a tested method stores.
- **Large entries.** With more than 4,096 states an entry is followed again with one state for each place.
  All that comes of it is a hint. Above 16,384 states it gives up and says `too-large`.

No report is no proof. The checks replace neither tests nor a review.

## Style

These hints look at the form of the source and not at safety. Each one names the line to write. It does the
same as the old one, and a test applies every hint to the sources of this repository and compares the
programs: none got dearer or larger, but for one that took two bytes more because the optimizer put another block
first.

| Rule | Instead of | Write |
|---|---|---|
| `named-number` | `txn.TypeEnum == 1`, `txn.OnCompletion == 0`, or a constant of your own for the number | `txn.TypeEnum == tx.KindPayment`, `txn.OnCompletion == tx.ActionNoOp`, with the import of [`tealgo/tx`](STDLIB.md) |
| `lsig-check` | `Assert(txn.RekeyTo == Zero())` in a signature program | `lsig.NoRekey()`, with the import of [`tealgo/lsig`](STDLIB.md) |
| | the same with `txn.Fee == 0` and `txn.GroupIndex > 0`, all three directly after each other in any order | `lsig.SponsoredNoRekey()` |
| | `Assert(txn.CloseRemainderTo == Zero())`, or `… \|\| txn.CloseRemainderTo == to` | `lsig.NoClose()`, `lsig.CloseOnlyTo(to)` |
| | the same for `txn.AssetCloseTo` | `lsig.NoAssetClose()`, `lsig.AssetCloseOnlyTo(to)` |
| `short-loop` | `for i := range 2 { pay([2]uint64{a, b}[i]) }` | `pay(a)` and `pay(b)` |
| `shorter-form` | `a = a + b`, `a = a + 1` | `a += b`, `a++` |
| | `Len(x)` | `len(x)` |
| | `Group(txn.GroupIndex).Fee` | `txn.Fee` |
| | `_, ok := m[k]` | `ok := m.Exists(k)` |
| | `for i := 0; i < 5; i++` | `for i := range 5` |

The functions of `tealgo/lsig` have failure texts of their own, such as "rekeys the account". Where a shorter form can be
larger, there is no hint: a loop with a long statement, with a text or with storage in it, a count to a variable, or
`x = x + y` if `y` calls a function that can change `x`. No hint moves a check, a read or a call past another statement
or past an expression that could change the result. The library and copies of packages from other modules get none.

`tealgo vet` prints these hints last. They never change the exit code, no build prints them, also not with `--strict`, and in
`-json` they have `"group": "style"`. In Go code, `compiler.Artifact` has them in `Style` and not in `Vet`, so a test that wants no
finding passes. The [exceptions](#exceptions) are the same as for the other rules.

On 31 December 2026 71 places are left in the 370 contracts here, all in test programs of the compiler and of `tealgokit`
that show each form. The others are repaired.

## Output

```text
shop.go:21:15: finding: payout-address: the caller names the receiver, and nothing on the way checks the
caller or the address, so anybody can take the payout. Repair: pay txn.Sender or an address from state,
or check the caller before
```

Each result is one line. `tealgo vet` takes the options of `tealgo build` but `-o`, in any order.
`-debug` and `--strict` change nothing here. The exit
code is 0 without findings, 1 with findings and 2 if the source does not build. `-json`
prints one list instead. Each entry has `file`, `line`, `column`, `rule`, `level`, `message`,
`repair` and, where they are known, the `methods` that lead there. A hint on style has a `group` as well.

## Exceptions

```go
//tealgo:allow payout-address "a tap for tests, it holds nothing of value"
//tealgo:method
func Drip(to address) { itxn.Submit(itxn.Payment{Receiver: to, Amount: 1000, Fee: 0}) }
```

The line holds for the function, the statement or the constant that follows, with all that is inside. It accepts one
rule and needs a reason in quotes. Without a reason, or with an unknown rule, the source does not build.
One that accepts nothing is reported as `unused-allow`, so an exception does not outlive its cause. In a
package it is not, because another contract can need it. An exception changes no program.

## What it finds here

We ran the checks on every contract that we have, 187 on 2026-12-28. Our own examples and test programs are among
them, and ports of contracts that others wrote. Not all of them are published. Every report was read next to its source. "Meant" says that the report is right about the code and the author
wanted it so, such as a test program that pays anybody. "Open" depends on what another application or the
deployment does, so reading the contract does not settle it.

| Rule | Places | Contracts | Meant | False | Open |
|---|---|---|---|---|---|
| `payout-address` | 23 | 7 | 23 | 0 | 0 |
| `local-account` | 11 | 3 | 11 | 0 | 0 |
| `fee-choice` | 8 | 6 | 8 | 0 | 0 |
| `open-delete` | 1 | 1 | 1 | 0 | 0 |
| `open-payout` | 1 | 1 | 1 | 0 | 0 |
| `open-change` | 71 | 33 | 60 | 0 | 11 |
| `open-write` | 31 | 14 | 24 | 0 | 7 |
| `inner-fee` | 14 | 6 | 14 | 0 | 0 |
| `any-signature` | 7 | 4 | 7 | 0 | 0 |
| `divide-first` | 5 | 5 | 5 | 0 | 0 |
| `any-asset` | 5 | 5 | 5 | 0 | 0 |
| `open-box-delete` | 4 | 4 | 4 | 0 | 0 |
| `cleared-local` | 2 | 2 | 2 | 0 | 0 |
| `stored-loop` | 2 | 2 | 0 | 0 | 2 |

`group-place` and `small-id` came after this count. On 2026-12-30 they had two places each in 323 contracts. The two findings are
in a test program that hands its argument to the library, and meant. The two hints are open: a number from the caller becomes a
part of a key. Before the test of the caller settled it, `small-id` had 44 places in 28 contracts, nearly all
of them the owner who sets an asset once.

43 of the 44 findings are in programs that test the language or the library, one is in a port. False reports
that came up on the way were removed by narrowing the rules, so this table describes the contracts that the rules were
made with. Expect some on others. The rest of the rules report nothing here: `group-receiver`, `group-asset`,
`open-update`, `close-address`, `caller-constant`, `same-asset`, `stale-read`, `zero-setting` and
`too-large`. Their evidence is the [wrong contracts of the tests](../compiler/vet_test.go).

**Our own examples.** The contracts below `examples` have no finding. Two have a hint, both for the same line of
our [lottery](https://github.com/AlgoNode/tealgo-cryptolab/blob/main/docs/LOTTERY.md): a player who clears the local state can register again.

**Time.** The slowest contract, a port with many paths, took 3 to 4 seconds on a busy server with three cores for the
checks. Most take a fraction of a second. A build that writes files runs the checks too.

**What it misses.** For this we take the assertions about a receiver, an asset or the
caller out of each contract, one at a time, and look for a new report. This covers only assertions that name the
field themselves. A test in a helper counts once, and calls such as `access.OnlyOwner()` are not taken out.

| Assertion about | Taken out | New finding | New hint | Silent |
|---|---|---|---|---|
| a receiver | 62 | 59 | 1 | 2 |
| an asset | 20 | 18 | 0 | 2 |
| the caller | 120 | 16 | 62 | 42 |

Of the four silent ones about a receiver or an asset, three rely on nothing, since the amount is only returned, and in one
the next line tests the asset again. The 42 about the caller are:

- 22 where another test of the caller remains, such as the one of the owner next to "not the owner himself"
- 11 where a tested payment to the contract remains
- 1 in a method that changes nothing
- **8 that a user should have been told about.** Two methods call another application. Two store a calculated value.
  Two store a constant under a key from an argument, one of them the denylist of our bridge example. One hands the
  caller to an inner call, and one compares the sender of another transaction with an account of the application.
  Both of the last count as a test of the caller.

Two wider forms of `open-change` were measured and left out. With constants under a key from an argument it has 86 places
in 40 contracts instead of 71 in 33, and sees one of the eight. Many of the added ones are steps that anybody may take,
such as a signed message that arrives or the execution of an approved proposal. With every call of another application
it has 174 places in 62 contracts.

**Next to another analyser.** [tealql](https://github.com/Argimirodelpozo/codeql-TEAL) 0.1.0 reads TEAL and has 32 detectors.
We ran all of them on the programs for AVM 13 of the 142 applications that have one, and brought the reports back to
the source with the source maps. It is a tool for this comparison. The compiler does not use it, and no code comes from it.

- **Findings.** For 31 of our 44 findings it has a report in the same function. It has none for the other 13.
- **Updates and deletions.** 55 reports. One is right, and we have it. In the others the caller is tested in a helper or
  against something other than the creator, or the action is refused.
- **Fees.** 13 reports on 12 lines. We have the 6 lines without a test of the caller. The others have one, or are in a
  library function that several methods call.
- **Payments.** We read its reports of high severity in 16 functions. They pay on a deposit that was checked,
  pay an account from state, or test the caller in a helper, apart from those that we report too at another line.
- **State.** It reported deletions of global state under a key from an argument, which we missed. `open-change` has them now.
- **Divisions.** 74 reports, most of them about a product divided once, a power of two, or `a / b * b`. Some are a
  gap of ours: `a * b / c * d` also drops a remainder, and `divide-first` leaves it out because three factors need one
  division in between.
- **Close and rekey.** 74 reports, because it advises against these fields altogether.
- **Not asked by us.** Text from a caller in a log, 802 reports. A selector that is not known, 331, which the router of
  the language refuses. A called application from an argument, 243. A deletion that does not look at the balance, 58.

